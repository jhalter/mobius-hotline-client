package internal

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"github.com/google/uuid"
	"github.com/jhalter/mobius-hotline-client/internal/style"
	"github.com/jhalter/mobius/hotline"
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

	// Create screen if needed
	if session.filesScreen == nil {
		session.filesScreen = NewFilesScreen(m)
	}

	// The list belongs to the folder its request asked for.
	if path, ok := session.pendingFileLists[filesMessage.txID]; ok {
		delete(session.pendingFileLists, filesMessage.txID)
		session.filesScreen.SetFilePath(path)
	}
	session.filesScreen.SetFiles(filesMessage.files)

	m.routeSessionResponseScreen(session, ScreenFiles)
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
	return m, m.showOrDeferGlobalModal(notice.modalType, notice.title, notice.content, notice.buttons)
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

// fileInfoModal is deliberately pure so transaction routing can format a file
// response without mutating whichever session happens to be active.
func fileInfoModal(fileInfoMessage fileInfoMsg) deferredGlobalModal {
	const dateFormat = "Jan 2, 2006 3:04 PM"

	rows := [][]string{{"File", fileInfoMessage.fileName}}
	if fileInfoMessage.fileTypeString != "" {
		rows = append(rows, []string{"Type", fileInfoMessage.fileTypeString})
	}
	if fileInfoMessage.fileCreatorString != "" {
		rows = append(rows, []string{"Creator", fileInfoMessage.fileCreatorString})
	}
	rows = append(rows,
		[]string{"Created", fileInfoMessage.createDate.Format(dateFormat)},
		[]string{"Modified", fileInfoMessage.modifyDate.Format(dateFormat)},
	)
	if fileInfoMessage.hasFileSize {
		rows = append(rows, []string{"Size", fmt.Sprintf("%s (%d bytes)", formatBytes(int64(fileInfoMessage.fileSize)), fileInfoMessage.fileSize)})
	}

	labelStyle := style.TableHeaderStyle.Align(lipgloss.Right)
	info := table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(style.TableBorderStyle).
		BorderColumn(false).
		Rows(rows...).
		StyleFunc(func(row, col int) lipgloss.Style {
			if col == 0 {
				return labelStyle
			}
			return style.TableCellStyle
		}).
		Render()

	content := info
	if fileInfoMessage.comment != "" {
		comment := lipgloss.NewStyle().Foreground(style.CurrentTheme.TextMuted).Italic(true).Render(fileInfoMessage.comment)
		content = lipgloss.JoinVertical(lipgloss.Left, info, "", style.TableHeaderStyle.UnsetPadding().Render("Comment"), comment)
	}

	return deferredGlobalModal{
		modalType: ModalTypeGeneric,
		title:     "File Information",
		content:   content,
		buttons:   []string{"Close"},
	}
}

func (m *Model) handleServerOpenFilesMsg() tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Create fresh files screen
	session.filesScreen = NewFilesScreen(m)
	clear(session.pendingFileLists)
	// Request file list (handler will push screen when response arrives)
	return m.requestFileList(session, nil)
}

// requestFileList asks for the list of a folder, and records which folder,
// so the files screen moves there when the list arrives. The top folder is
// asked for without a path: some servers refuse a path with an empty name.
func (m *Model) requestFileList(session *ServerSession, path []string) tea.Cmd {
	t := hotline.NewTransaction(hotline.TranGetFileNameList, [2]byte{})
	if len(path) > 0 {
		t.Fields = append(t.Fields, hotline.NewField(hotline.FieldFilePath, hotline.EncodeFilePath(strings.Join(path, "/"))))
	}
	if session.pendingFileLists == nil {
		session.pendingFileLists = make(map[[4]byte][]string)
	}
	session.pendingFileLists[t.ID] = append([]string(nil), path...)
	return m.sendRequest(session, "request file list", t)
}

// FilesScreen message handlers

func (m *Model) handleFilesDownloadMsg(msg FilesDownloadMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Pop back to previous screen
	m.PopScreen()

	filePath := append([]string(nil), msg.FilePath...)
	task := &Task{
		ID:        uuid.New().String(),
		FileName:  msg.FileName,
		FilePath:  filePath,
		Status:    TaskPending,
		StartTime: time.Now(),
		IsFolder:  msg.IsFolder,
	}
	tranType := hotline.TranDownloadFile
	if msg.IsFolder {
		tranType = hotline.TranDownloadFldr
	}
	t := hotline.NewTransaction(
		tranType,
		[2]byte{},
		hotline.NewField(hotline.FieldFileName, []byte(msg.FileName)),
	)
	if len(filePath) > 0 {
		pathStr := strings.Join(filePath, "/")
		t.Fields = append(t.Fields, hotline.NewField(hotline.FieldFilePath, hotline.EncodeFilePath(pathStr)))
	}

	var err error
	t, err = reserveTransferTransaction(session, t, task.ID, false)
	if err != nil {
		return func() tea.Msg { return errorMsg{text: err.Error()} }
	}
	m.taskManager.Add(task)
	sessionID := session.ID
	taskID := task.ID
	return m.queueSend(session, outboundTransaction{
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
	})
}

func (m *Model) handleFilesGetInfoMsg(msg FilesGetInfoMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Create transaction with file name
	t := hotline.NewTransaction(
		hotline.TranGetFileInfo,
		[2]byte{},
		hotline.NewField(hotline.FieldFileName, []byte(msg.FileName)),
	)

	// Add file path if in subdirectory
	if len(msg.FilePath) > 0 {
		pathStr := strings.Join(msg.FilePath, "/")
		t.Fields = append(t.Fields, hotline.NewField(hotline.FieldFilePath, hotline.EncodeFilePath(pathStr)))
	}

	return m.sendRequest(session, "request file info", t)
}

func (m *Model) handleFilesUploadMsg() tea.Cmd {
	// Create file picker screen
	m.filePickerScreen = NewFilePickerScreen(m.lastPickerLocation, m)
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
	session := m.activeSession()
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

	return func() tea.Msg {
		fileInfo, err := os.Stat(localPath)
		if err != nil {
			return fileUploadPreparedMsg{err: fmt.Errorf("failed to access file: %w", err)}
		}
		if fileInfo.IsDir() {
			items, totalSize, err := scanUploadFolder(localPath)
			if err != nil {
				return fileUploadPreparedMsg{err: fmt.Errorf("failed to read folder: %w", err)}
			}
			return fileUploadPreparedMsg{
				sessionID: sessionID,
				localPath: localPath,
				filePath:  filePath,
				fileName:  filepath.Base(localPath),
				fileSize:  totalSize,
				isFolder:  true,
				items:     items,
			}
		}
		return fileUploadPreparedMsg{
			sessionID: sessionID,
			localPath: localPath,
			filePath:  filePath,
			fileName:  filepath.Base(localPath),
			fileSize:  fileInfo.Size(),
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
