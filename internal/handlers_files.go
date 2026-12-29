package internal

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/google/uuid"
	"github.com/jhalter/hotline"
)

func (m *Model) handleFilesMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	m.reduceFilesMessage(session, msg.(filesMsg))
	return m, nil
}

func (m *Model) reduceFilesMessage(session *ServerSession, filesMessage filesMsg) {
	if session == nil {
		return
	}

	// The list belongs to the folder its request asked for.
	request, ok := m.panelAnswered(session, filesMessage.txID)
	if !ok {
		return
	}
	session.filesScreen.SetFilePath(request.path)
	session.filesScreen.setFiles(filesMessage.files, filesMessage.sizes)
}

// routeSessionResponseScreen makes a transaction result available in its
// owner's history without allowing a background session (or a global modal)
// to redirect the root model.
func (m *Model) routeSessionResponseScreen(session *ServerSession, screen Screen) {
	if session == nil {
		return
	}
	if session == m.activeSession() && isServerScreen(m.CurrentScreen()) {
		if session.CurrentScreen() != screen {
			m.PushScreen(screen)
		}
		return
	}
	if session.CurrentScreen() != screen {
		session.PushScreen(screen)
	}
	if session != m.activeSession() {
		session.hasUnreadActivity = true
	}
}

func (m *Model) handleFileInfoMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	notice := fileInfoModal(msg.(fileInfoMsg))
	return m, m.showOrDeferGlobalNotice(notice)
}

// reduceFileInfoMessage prepares a file-information notice for the originating
// session without presenting a global modal. Session-aware routing can use the
// returned descriptor to defer the notice until its owner is active.
func (m *Model) reduceFileInfoMessage(session *ServerSession, msg fileInfoMsg) deferredGlobalModal {
	if session != nil && session != m.activeSession() {
		session.hasUnreadActivity = true
	}
	return fileInfoModal(msg)
}

// fileInfoModal is deliberately pure so transaction routing can describe a file
// response without mutating whichever session happens to be active. The dialog
// lays the information out itself, to fit its width.
func fileInfoModal(msg fileInfoMsg) deferredGlobalModal {
	return deferredGlobalModal{
		modalType: ModalTypeGeneric,
		title:     "File Information",
		buttons:   []string{"Close"},
		file:      &msg,
	}
}

func (m *Model) handleServerOpenFilesMsg() tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	session.filesScreen = NewFilesScreen(m)
	session.filesScreen.bindSearch(session)
	m.PushScreen(ScreenFiles)
	return m.requestFileList(session, nil)
}

// requestFileList asks for the list of a folder. The top folder is asked for
// without a path: some servers refuse a path with an empty name.
func (m *Model) requestFileList(session *ServerSession, path []string) tea.Cmd {
	t := hotline.NewTransaction(hotline.TranGetFileNameList)
	if len(path) > 0 {
		field, err := filePathField(path)
		if err != nil {
			return func() tea.Msg { return errorMsg{text: err.Error()} }
		}
		t.Fields = append(t.Fields, field)
	}
	return m.requestPanel(session, ScreenFiles, t, path, "request file list")
}

// FilesScreen message handlers

func (m *Model) handleFilesDownloadMsg(msg FilesDownloadMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	filePath := append([]string(nil), msg.FilePath...)
	task := &Task{
		ID:        uuid.New().String(),
		FileName:  msg.FileName,
		FilePath:  filePath,
		Status:    TaskPending,
		StartTime: time.Now(),
		IsFolder:  msg.IsFolder,
		SessionID: session.ID,
	}
	tranType := hotline.TranDownloadFile
	if msg.IsFolder {
		tranType = hotline.TranDownloadFldr
	}
	t := hotline.NewTransaction(tranType,
		hotline.NewField(hotline.FieldFileName, []byte(msg.FileName)),
	)
	if len(filePath) > 0 {
		field, err := filePathField(filePath)
		if err != nil {
			return func() tea.Msg { return errorMsg{text: err.Error()} }
		}
		t.Fields = append(t.Fields, field)
	}

	t = reserveTransferTransaction(session, t, task.ID, false)
	m.taskManager.Add(task)
	sessionID := session.ID
	taskID := task.ID
	return tea.Batch(m.pushToast(toastInfo, "Downloading "+task.DisplayName()), m.queueSend(session, outboundTransaction{
		tran:   t,
		action: "request download",
		result: func(err error) tea.Msg {
			if err != nil {
				err = fmt.Errorf("failed to initiate download: %w", err)
			}
			return transferRequestResultMsg{
				sessionID: sessionID,
				taskID:    taskID,
				txID:      t.ID,
				err:       err,
			}
		},
	}))
}

func (m *Model) handleFilesGetInfoMsg(msg FilesGetInfoMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Create transaction with file name
	t := hotline.NewTransaction(hotline.TranGetFileInfo,
		hotline.NewField(hotline.FieldFileName, []byte(msg.FileName)),
	)

	// Add file path if in subdirectory
	if len(msg.FilePath) > 0 {
		field, err := filePathField(msg.FilePath)
		if err != nil {
			return func() tea.Msg { return errorMsg{text: err.Error()} }
		}
		t.Fields = append(t.Fields, field)
	}

	return m.sendRequest(session, "request file info", t)
}

func (m *Model) handleFilesUploadMsg() tea.Cmd {
	// Create file picker screen
	session := m.activeSession()
	if session == nil {
		return nil
	}
	m.filePickerScreen = NewFilePickerScreen(m.lastPickerLocation, m)
	m.filePickerSession = session.ID
	m.PushScreen(ScreenFilePicker)
	return m.filePickerScreen.Init()
}

func (m *Model) handleFilesNavigateMsg(msg FilesNavigateMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	return m.requestFileList(session, msg.Path)
}

// FilePickerScreen message handlers

func (m *Model) handleFilePickerFileSelectedMsg(msg FilePickerFileSelectedMsg) tea.Cmd {
	// Another tab may be showing by now.
	session := m.getSessionByID(m.filePickerSession)
	if session == nil {
		m.PopScreen()
		return func() tea.Msg { return errorMsg{text: "No active server connection"} }
	}

	// Remember location for next time
	if m.filePickerScreen != nil {
		m.lastPickerLocation = m.filePickerScreen.GetLastLocation()
	}
	var filePath []string
	if session.filesScreen != nil {
		filePath = append([]string(nil), session.filesScreen.GetFilePath()...)
	}
	sessionID := session.ID
	localPath := msg.Path
	m.PopScreen()

	// A server refuses a file it has part of, unless asked to go on with it.
	// Only the name says that it is the same file, so that is up to the user.
	name := toServerName(filepath.Base(localPath))
	large, encoding := largeFiles(session.hlClient), session.encoding
	if part, ok := session.filesScreen.unfinishedUpload(name); ok {
		detail := "Resume only if it is the same file. To start over, delete it from the server first."
		if large {
			detail = "If the partial file cannot be verified, the upload will restart from the beginning."
		}
		return m.confirm(ModalTypeConfirm, "Resume the upload of "+singleLineText(name)+"?",
			"The server has "+formatBytes(part.size)+" of an unfinished upload with this name. "+detail,
			[]string{"Cancel", "Resume"}, func() tea.Cmd { return m.prepareUpload(sessionID, localPath, filePath, part.name, large, encoding) })
	}
	return m.prepareUpload(sessionID, localPath, filePath, "", large, encoding)
}

// prepareUpload returns the command that looks at the file or folder to upload.
// partName asks the server to go on with an unfinished upload of a file, which
// it lists by that name.
func (m *Model) prepareUpload(sessionID, localPath string, filePath []string, partName string, large bool, encoding textEncoding) tea.Cmd {
	return func() tea.Msg {
		fileInfo, err := os.Stat(localPath)
		if err != nil {
			return fileUploadPreparedMsg{err: fmt.Errorf("failed to access file: %w", err)}
		}
		if fileInfo.IsDir() {
			items, totalSize, err := m.scanUploadFolder(localPath, large, encoding)
			if err != nil {
				return fileUploadPreparedMsg{err: fmt.Errorf("failed to read folder: %w", err)}
			}
			return fileUploadPreparedMsg{
				sessionID: sessionID,
				localPath: localPath,
				filePath:  filePath,
				fileName:  toServerName(filepath.Base(localPath)),
				fileSize:  totalSize,
				isFolder:  true,
				items:     items,
			}
		}
		size, wire := fileInfo.Size(), int64(0)
		if large {
			size, wire, err = m.uploadSizes(localPath, fileInfo, encoding)
			if err != nil {
				return fileUploadPreparedMsg{err: err}
			}
		}
		return fileUploadPreparedMsg{
			wireSize:   wire,
			sessionID:  sessionID,
			localPath:  localPath,
			filePath:   filePath,
			fileName:   toServerName(filepath.Base(localPath)),
			fileSize:   size,
			resume:     partName != "",
			listedName: partName,
		}
	}
}

func (m *Model) handleFilePickerCancelledMsg() {
	// Remember location for next time
	if m.filePickerScreen != nil {
		m.lastPickerLocation = m.filePickerScreen.GetLastLocation()
	}
	m.PopScreen()
}
