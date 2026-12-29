package internal

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/jhalter/mobius-hotline-client/internal/style"

	"charm.land/bubbles/v2/progress"
	tea "charm.land/bubbletea/v2"
	"github.com/google/uuid"
	"github.com/jhalter/hotline"
)

var errTransferSessionDisconnected = errors.New("server session disconnected before the transfer started")

func (m *Model) failTransferTask(task *Task, err error) {
	if task == nil || task.Status == TaskCancelled {
		return
	}
	task.Status = TaskFailed
	task.Error = err
	task.EndTime = time.Now()
	delete(m.taskProgress, task.ID)
}

func (m *Model) failPendingTransfersForSession(session *ServerSession) {
	if session == nil {
		return
	}
	for txID, taskID := range session.pendingDownloads {
		m.failTransferTask(m.taskManager.Get(taskID), errTransferSessionDisconnected)
		delete(session.pendingDownloads, txID)
	}
	for txID, taskID := range session.pendingUploads {
		m.failTransferTask(m.taskManager.Get(taskID), errTransferSessionDisconnected)
		delete(session.pendingUploads, txID)
	}
	for refNum, taskID := range session.queuedDownloads {
		m.failTransferTask(m.taskManager.Get(taskID), errTransferSessionDisconnected)
		delete(session.queuedDownloads, refNum)
	}
}

// reserveTransferTransaction gives a transfer request its ID and records
// which task waits on its reply.
func reserveTransferTransaction(session *ServerSession, transaction hotline.Transaction, taskID string, upload bool) hotline.Transaction {
	transaction.ID = session.newRequestID()
	if upload {
		if session.pendingUploads == nil {
			session.pendingUploads = make(map[uint32]string)
		}
		session.pendingUploads[transaction.ID] = taskID
	} else {
		if session.pendingDownloads == nil {
			session.pendingDownloads = make(map[uint32]string)
		}
		session.pendingDownloads[transaction.ID] = taskID
	}
	return transaction
}

func transferServerAddress(session *ServerSession) (string, error) {
	if session == nil || session.hlClient == nil {
		return "", errors.New("file transfer session has no Hotline client")
	}
	remoteAddr := session.hlClient.RemoteAddr()
	if remoteAddr == nil {
		return "", errors.New("file transfer session connection has no remote address")
	}
	serverAddr := remoteAddr.String()
	if _, err := fileTransferAddress(serverAddr); err != nil {
		return "", fmt.Errorf("file transfer session has an invalid server address: %w", err)
	}
	return serverAddr, nil
}

// resumeTransferOption is the file transfer options value that asks the server
// to go on with an unfinished upload. Its reply says how much it has, or
// nothing if it has none of the file. The original servers take no other value.
var resumeTransferOption = []byte{0x00, 0x01}

const (
	// speedSampleInterval is the shortest span a transfer's speed is
	// measured over.
	speedSampleInterval = 500 * time.Millisecond
	// speedSmoothing is how much each new measurement moves the speed shown.
	speedSmoothing = 0.3
)

func (m *Model) handleTaskProgressMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	taskProgressMessage := msg.(taskProgressMsg)
	task := m.taskManager.Get(taskProgressMessage.taskID)
	if task != nil {
		now := time.Now()

		// Measure the speed over spans of at least speedSampleInterval and
		// smooth it: a folder download reports each file it starts with no
		// new bytes, and a reading taken across that would jump to zero.
		switch {
		case task.LastUpdate.IsZero():
			task.LastBytes, task.LastUpdate = taskProgressMessage.bytes, now
		case now.Sub(task.LastUpdate) >= speedSampleInterval:
			sample := float64(taskProgressMessage.bytes-task.LastBytes) / now.Sub(task.LastUpdate).Seconds()
			if task.Speed == 0 {
				task.Speed = sample
			} else {
				task.Speed += speedSmoothing * (sample - task.Speed)
			}
			task.LastBytes, task.LastUpdate = taskProgressMessage.bytes, now
		}

		task.TransferredBytes = taskProgressMessage.bytes
		task.CompletedItems = taskProgressMessage.items

		// Update or create progress model for active tasks
		if task.Status == TaskActive {
			prog, exists := m.taskProgress[taskProgressMessage.taskID]
			if !exists {
				prog = newTaskProgress(20)
				m.taskProgress[taskProgressMessage.taskID] = prog
			}

			percent := 0.0
			if task.TotalBytes > 0 {
				percent = float64(task.TransferredBytes) / float64(task.TotalBytes)
			}
			cmd := prog.SetPercent(percent)
			m.taskProgress[taskProgressMessage.taskID] = prog
			return m, cmd // Return progress animation command
		}
	}
	return m, nil
}

func (m *Model) handleTaskStatusMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	taskStatusMessage := msg.(taskStatusMsg)
	task := m.taskManager.Get(taskStatusMessage.taskID)
	if task != nil {
		// Cancelling a transfer makes it fail. One that finished first is
		// shown as finished.
		if task.Status == TaskCancelled && taskStatusMessage.status != TaskCompleted {
			return m, m.refreshFilesAfterUpload(task)
		}
		task.Status = taskStatusMessage.status
		task.Error = taskStatusMessage.err
		if taskStatusMessage.path != "" {
			task.LocalPath = taskStatusMessage.path
		}
		if taskStatusMessage.status == TaskCompleted || taskStatusMessage.status == TaskFailed {
			task.EndTime = time.Now()
			// Remove progress model when task completes
			delete(m.taskProgress, taskStatusMessage.taskID)
			if taskStatusMessage.status == TaskCompleted && m.soundPlayer != nil {
				m.soundPlayer.PlayAsync(SoundTransferComplete)
			}
			if taskStatusMessage.status == TaskCompleted {
				if task.Upload {
					return m, tea.Batch(m.pushToast(toastSuccess, "Uploaded "+task.DisplayName()),
						m.refreshFilesAfterUpload(task))
				}
				text := "Downloaded " + task.DisplayName()
				if dir := task.savedIn(); dir != "" {
					text += " to " + dir
				}
				return m, m.pushToast(toastSuccess, text)
			}
			text := task.DisplayName() + " failed"
			if task.Error != nil {
				text += ": " + task.Error.Error()
			}
			return m, tea.Batch(m.pushToast(toastError, text), m.refreshFilesAfterUpload(task))
		}
	}
	return m, nil
}

// refreshFilesAfterUpload shows an uploaded file, or the part of it that got
// there, in the files, if they are still open on the folder it went to.
func (m *Model) refreshFilesAfterUpload(task *Task) tea.Cmd {
	session := m.getSessionByID(task.SessionID)
	if !task.Upload || session == nil || session.offline || session.filesScreen == nil || lastScreen(session.screenHistory, ScreenFiles) < 0 ||
		!slices.Equal(session.filesScreen.GetFilePath(), task.FilePath) {
		return nil
	}
	return m.requestFileList(session, task.FilePath)
}

// handleProgressFrameMsg advances every transfer progress bar's animation,
// whichever screen is in front.
func (m *Model) handleProgressFrameMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	for taskID, prog := range m.taskProgress {
		updated, cmd := prog.Update(msg)
		m.taskProgress[taskID] = updated
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

// newTaskProgress creates a transfer progress bar in the theme's gradient.
func newTaskProgress(width int) progress.Model {
	theme := style.CurrentTheme
	return progress.New(
		progress.WithColors(theme.GradientStart, theme.Accent, theme.Highlight),
		progress.WithWidth(width),
		progress.WithoutPercentage(),
	)
}

func (m *Model) handleTransferRequestResultMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	result := msg.(transferRequestResultMsg)
	if result.err == nil {
		return m, nil
	}

	if session := m.getSessionByID(result.sessionID); session != nil {
		if result.upload {
			delete(session.pendingUploads, result.txID)
		} else {
			delete(session.pendingDownloads, result.txID)
		}
	}
	m.failTransferTask(m.taskManager.Get(result.taskID), result.err)
	if session := m.getSessionByID(result.sessionID); session != nil && session.offline {
		return m, nil // the disconnect says enough
	}

	return m, func() tea.Msg { return errorMsg{text: result.err.Error()} }
}

// reduceTransferRejected fails the task whose request the server refused and
// surfaces the server's explanation like any other session error.
func (m *Model) reduceTransferRejected(session *ServerSession, rejected transferRejectedMsg) tea.Cmd {
	if m.reduceQuickviewRejected(session, rejected) {
		return nil
	}
	taskID, ok := session.pendingDownloads[rejected.txID]
	if ok {
		delete(session.pendingDownloads, rejected.txID)
	} else if taskID, ok = session.pendingUploads[rejected.txID]; ok {
		delete(session.pendingUploads, rejected.txID)
	}
	if ok {
		if task := m.taskManager.Get(taskID); task != nil && task.Status == TaskCancelled {
			return nil // nothing left to refuse
		}
		text := rejected.text
		if text == "" {
			text = "the server refused the transfer"
		}
		m.failTransferTask(m.taskManager.Get(taskID), errors.New(text))
	}
	return m.reduceSessionError(session, errorMsg{text: rejected.text})
}

func (m *Model) handleFileUploadPreparedMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	prepared := msg.(fileUploadPreparedMsg)
	if prepared.err != nil {
		return m, func() tea.Msg { return errorMsg{text: prepared.err.Error()} }
	}

	session := m.getSessionByID(prepared.sessionID)
	if session == nil {
		return m, func() tea.Msg { return errorMsg{text: "Upload session is no longer connected"} }
	}
	if session.offline {
		return m, m.notConnected(session)
	}

	task := &Task{
		ID:         uuid.New().String(),
		FileName:   prepared.fileName,
		FilePath:   append([]string(nil), prepared.filePath...),
		Status:     TaskPending,
		TotalBytes: prepared.fileSize,
		StartTime:  time.Now(),
		LocalPath:  prepared.localPath,
		Upload:     true,
		SessionID:  session.ID,
	}
	large := largeFiles(session.hlClient)
	if !large && (len(prepared.items) > math.MaxUint16 || (!prepared.isFolder && prepared.fileSize > math.MaxUint32)) {
		return m, func() tea.Msg { return errorMsg{text: "This server does not support large uploads"} }
	}
	size := prepared.fileSize
	if large && !prepared.isFolder && prepared.wireSize > 0 {
		size = prepared.wireSize
	}
	sizeBytes := binary.BigEndian.AppendUint32(nil, uint32(min(size, math.MaxUint32)))
	fileName := session.encoding.encode(prepared.fileName)
	if prepared.resume {
		fileName = []byte(prepared.listedName)
	}
	fields := []hotline.Field{hotline.NewField(hotline.FieldFileName, fileName)}
	if prepared.resume {
		// The size is of a whole file only.
		fields = append(fields, hotline.NewField(hotline.FieldFileTransferOptions, resumeTransferOption))
	} else {
		fields = append(fields, hotline.NewField(hotline.FieldTransferSize, sizeBytes))
		if large {
			fields = append(fields, hotline.NewSizeField(hotline.FieldTransferSize64, uint64(size)))
		}
	}
	tranType := hotline.TranUploadFile
	if prepared.isFolder {
		tranType = hotline.TranUploadFldr
		task.IsFolder = true
		task.TotalItems = len(prepared.items)
		task.uploadItems = prepared.items
		itemCount := binary.BigEndian.AppendUint16(nil, uint16(min(len(prepared.items), math.MaxUint16)))
		fields = append(fields, hotline.NewField(hotline.FieldFolderItemCount, itemCount))
		if large {
			fields = append(fields, hotline.NewSizeField(hotline.FieldFolderItemCount64, uint64(len(prepared.items))))
		}
	}
	if len(prepared.filePath) > 0 {
		field, err := filePathField(prepared.filePath)
		if err != nil {
			return m, func() tea.Msg { return errorMsg{text: err.Error()} }
		}
		fields = append(fields, field)
	}
	t := reserveTransferTransaction(session, hotline.NewTransaction(tranType, fields...), task.ID, true)
	m.taskManager.Add(task)

	sessionID := session.ID
	taskID := task.ID
	return m, tea.Batch(m.pushToast(toastInfo, "Uploading "+task.DisplayName()), m.queueSend(session, outboundTransaction{
		tran:   t,
		action: "request upload",
		result: func(err error) tea.Msg {
			if err != nil {
				err = fmt.Errorf("failed to initiate upload: %w", err)
			}
			return transferRequestResultMsg{
				sessionID: sessionID,
				taskID:    taskID,
				txID:      t.ID,
				upload:    true,
				err:       err,
			}
		},
	}))
}

func (m *Model) handleDownloadReplyMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	return m.handleDownloadReplyForSession(session, msg.(downloadReplyMsg))
}

func (m *Model) handleDownloadReplyForSession(session *ServerSession, downloadReply downloadReplyMsg) (tea.Model, tea.Cmd) {
	if cmd, ok := m.reduceQuickviewReply(session, downloadReply); ok {
		return m, cmd
	}
	taskID, ok := session.pendingDownloads[downloadReply.txID]
	if !ok {
		return m, nil
	}

	task := m.taskManager.Get(taskID)
	if task == nil {
		delete(session.pendingDownloads, downloadReply.txID)
		return m, nil
	}
	delete(session.pendingDownloads, downloadReply.txID)
	task.refNum, task.hasRefNum = downloadReply.refNum, true
	if task.Status == TaskCancelled {
		return m, m.sendCancelDownload(session, task)
	}
	serverAddr, err := transferServerAddress(session)
	if err != nil {
		m.failTransferTask(task, err)
		return m, nil
	}

	task.TotalBytes = downloadReply.transferSize
	format := downloadFormat{size: downloadReply.transferSize, large: downloadReply.largeFiles}
	if downloadReply.exactSize {
		format.contentSize = &downloadReply.fileSize
		task.TotalBytes = downloadReply.fileSize
	}

	downloadDir := m.downloadDir
	taskID = task.ID
	fileName := task.FileName
	return m, m.startDownload(session, task, downloadReply.waitingCount, func(dialContext dialContextFunc) tea.Msg {
		return m.performFileTransferWithEffects(serverAddr, downloadDir, taskID, fileName, downloadReply.refNum, format, openDownloadOutput, dialContext)
	})
}

func (m *Model) handleFolderDownloadReplyForSession(session *ServerSession, reply folderDownloadReplyMsg) (tea.Model, tea.Cmd) {
	taskID, ok := session.pendingDownloads[reply.txID]
	if !ok {
		return m, nil
	}
	delete(session.pendingDownloads, reply.txID)

	task := m.taskManager.Get(taskID)
	if task == nil {
		return m, nil
	}
	task.refNum, task.hasRefNum = reply.refNum, true
	if task.Status == TaskCancelled {
		return m, m.sendCancelDownload(session, task)
	}
	serverAddr, err := transferServerAddress(session)
	if err != nil {
		m.failTransferTask(task, err)
		return m, nil
	}

	task.TotalBytes = reply.transferSize
	task.TotalItems = reply.itemCount

	downloadDir := m.downloadDir
	folderName := task.FileName
	itemCount := reply.itemCount
	return m, m.startDownload(session, task, reply.waitingCount, func(dialContext dialContextFunc) tea.Msg {
		return m.performFolderDownloadWithEffects(serverAddr, downloadDir, taskID, folderName, reply.refNum, itemCount, downloadFormat{size: reply.transferSize, large: reply.largeFiles}, openDownloadOutput, dialContext)
	})
}

func (m *Model) handleUploadReplyMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	return m.handleUploadReplyForSession(session, msg.(uploadReplyMsg))
}

func (m *Model) handleUploadReplyForSession(session *ServerSession, uploadReply uploadReplyMsg) (tea.Model, tea.Cmd) {
	taskID, ok := session.pendingUploads[uploadReply.txID]
	if !ok {
		return m, nil
	}
	task := m.taskManager.Get(taskID)
	if task == nil {
		delete(session.pendingUploads, uploadReply.txID)
		return m, nil
	}
	delete(session.pendingUploads, uploadReply.txID)
	if task.Status == TaskCancelled {
		return m, nil // the server drops the unused reference number
	}
	serverAddr, err := transferServerAddress(session)
	if err != nil {
		m.failTransferTask(task, err)
		return m, nil
	}

	localPath := task.LocalPath
	encoding := session.encoding
	if task.IsFolder {
		if uploadReply.emptyFolder {
			if task.TotalItems != 0 {
				m.failTransferTask(task, errors.New("missing folder upload reference"))
				return m, nil
			}
			return m.handleTaskStatusMsg(taskStatusMsg{taskID: task.ID, status: TaskCompleted, path: localPath})
		}
		total := task.TotalBytes
		items := task.uploadItems
		task.uploadItems = nil
		return m, m.startTransfer(session, task, func(dialContext dialContextFunc) tea.Msg {
			return m.performFolderUploadWithDial(serverAddr, taskID, localPath, items, uploadReply.refNum, encoding, dialContext, uploadReply.large, total)
		})
	}
	return m, m.startTransfer(session, task, func(dialContext dialContextFunc) tea.Msg {
		return m.performFileUploadWithDial(serverAddr, taskID, localPath, uploadReply, encoding, dialContext)
	})
}
