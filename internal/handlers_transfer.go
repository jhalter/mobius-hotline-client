package internal

import (
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/jhalter/mobius-hotline-client/internal/style"
	"math"
	"strings"
	"time"

	"charm.land/bubbles/v2/progress"
	tea "charm.land/bubbletea/v2"
	"github.com/google/uuid"
	"github.com/jhalter/mobius/hotline"
)

const maxTransferTransactionIDProbes = 16

var errTransferSessionDisconnected = errors.New("server session disconnected before the transfer started")

func (m *Model) failTransferTask(task *Task, err error) {
	if task == nil {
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
	m.closeQuickview(session)
	clear(session.pendingQuickviews)
}

// transferTransactionPending reports whether a transfer request with this
// transaction ID is waiting for the server's reply.
func transferTransactionPending(session *ServerSession, id [4]byte) bool {
	_, download := session.pendingDownloads[id]
	_, upload := session.pendingUploads[id]
	_, quickview := session.pendingQuickviews[id]
	return download || upload || quickview
}

func reserveTransferTransaction(session *ServerSession, transaction hotline.Transaction, taskID string, upload bool) (hotline.Transaction, error) {
	if session.pendingDownloads == nil {
		session.pendingDownloads = make(map[[4]byte]string)
	}
	if session.pendingUploads == nil {
		session.pendingUploads = make(map[[4]byte]string)
	}

	candidate := binary.BigEndian.Uint32(transaction.ID[:])
	for range maxTransferTransactionIDProbes {
		if transaction.ID != ([4]byte{}) && !transferTransactionPending(session, transaction.ID) {
			if upload {
				session.pendingUploads[transaction.ID] = taskID
			} else {
				session.pendingDownloads[transaction.ID] = taskID
			}
			return transaction, nil
		}

		candidate++
		if candidate == 0 {
			candidate++
		}
		binary.BigEndian.PutUint32(transaction.ID[:], candidate)
	}

	return hotline.Transaction{}, fmt.Errorf("unable to reserve a transfer transaction ID after %d attempts", maxTransferTransactionIDProbes)
}

func transferServerAddress(session *ServerSession) (string, error) {
	if session == nil || session.hlClient == nil {
		return "", errors.New("file transfer session has no Hotline client")
	}
	if session.hlClient.Connection == nil {
		return "", errors.New("file transfer session has no server connection")
	}
	remoteAddr := session.hlClient.Connection.RemoteAddr()
	if remoteAddr == nil {
		return "", errors.New("file transfer session connection has no remote address")
	}
	serverAddr := remoteAddr.String()
	if _, err := fileTransferAddress(serverAddr); err != nil {
		return "", fmt.Errorf("file transfer session has an invalid server address: %w", err)
	}
	return serverAddr, nil
}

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
				return m, m.pushToast(toastSuccess, "Transfer complete: "+task.DisplayName())
			}
			return m, m.pushToast(toastError, "Transfer failed: "+task.DisplayName())
		}
	}
	return m, nil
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

	task := &Task{
		ID:         uuid.New().String(),
		FileName:   prepared.fileName,
		FilePath:   append([]string(nil), prepared.filePath...),
		Status:     TaskPending,
		TotalBytes: prepared.fileSize,
		StartTime:  time.Now(),
		LocalPath:  prepared.localPath,
	}
	// The size field is 32 bits; a larger folder total is only advisory, so
	// it saturates instead of wrapping.
	sizeBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(sizeBytes, uint32(min(prepared.fileSize, math.MaxUint32)))
	fields := []hotline.Field{
		hotline.NewField(hotline.FieldFileName, []byte(prepared.fileName)),
		hotline.NewField(hotline.FieldTransferSize, sizeBytes),
	}
	tranType := hotline.TranUploadFile
	if prepared.isFolder {
		tranType = hotline.TranUploadFldr
		task.IsFolder = true
		task.TotalItems = len(prepared.items)
		task.uploadItems = prepared.items
		itemCount := binary.BigEndian.AppendUint16(nil, uint16(len(prepared.items)))
		fields = append(fields, hotline.NewField(hotline.FieldFolderItemCount, itemCount))
	}
	if len(prepared.filePath) > 0 {
		pathBytes := hotline.EncodeFilePath(strings.Join(prepared.filePath, "/"))
		fields = append(fields, hotline.NewField(hotline.FieldFilePath, pathBytes))
	}
	t := hotline.NewTransaction(tranType, [2]byte{}, fields...)
	var err error
	t, err = reserveTransferTransaction(session, t, task.ID, true)
	if err != nil {
		return m, func() tea.Msg { return errorMsg{text: err.Error()} }
	}
	m.taskManager.Add(task)

	sessionID := session.ID
	taskID := task.ID
	return m, m.queueSend(session, outboundTransaction{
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
	})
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
	serverAddr, err := transferServerAddress(session)
	if err != nil {
		delete(session.pendingDownloads, downloadReply.txID)
		m.failTransferTask(task, err)
		return m, nil
	}

	delete(session.pendingDownloads, downloadReply.txID)
	task.TotalBytes = int64(downloadReply.transferSize)
	task.Status = TaskActive

	downloadDir := m.downloadDir
	taskID = task.ID
	fileName := task.FileName
	dialContext := m.transferDialContext(session)
	return m, func() tea.Msg {
		return m.performFileTransferWithEffects(serverAddr, downloadDir, taskID, fileName, downloadReply.refNum, downloadReply.transferSize, openDownloadOutput, dialContext)
	}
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
	serverAddr, err := transferServerAddress(session)
	if err != nil {
		m.failTransferTask(task, err)
		return m, nil
	}

	task.TotalBytes = int64(reply.transferSize)
	task.TotalItems = int(reply.itemCount)
	task.Status = TaskActive

	downloadDir := m.downloadDir
	folderName := task.FileName
	itemCount := int(reply.itemCount)
	dialContext := m.transferDialContext(session)
	return m, func() tea.Msg {
		return m.performFolderDownloadWithEffects(serverAddr, downloadDir, taskID, folderName, reply.refNum, itemCount, openDownloadOutput, dialContext)
	}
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
	serverAddr, err := transferServerAddress(session)
	if err != nil {
		delete(session.pendingUploads, uploadReply.txID)
		m.failTransferTask(task, err)
		return m, nil
	}

	delete(session.pendingUploads, uploadReply.txID)
	task.Status = TaskActive

	localPath := task.LocalPath
	dialContext := m.transferDialContext(session)
	if task.IsFolder {
		items := task.uploadItems
		task.uploadItems = nil
		return m, func() tea.Msg {
			return m.performFolderUploadWithDial(serverAddr, taskID, localPath, items, uploadReply.refNum, dialContext)
		}
	}
	return m, func() tea.Msg {
		return m.performFileUploadWithDial(serverAddr, taskID, localPath, uploadReply.refNum, dialContext)
	}
}
