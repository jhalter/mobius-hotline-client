package internal

import tea "charm.land/bubbletea/v2"

func (m *Model) registerSessionCoreActionHandlers() {
	m.registerScreenActionHandler(ScreenServerUI, ServerDisconnectRequestedMsg{}, m.handleServerDisconnectRequestedAction)
	m.registerScreenActionHandler(ScreenServerUI, ServerSendChatMsg{}, m.handleServerSendChatAction)
	m.registerScreenActionHandler(ScreenServerUI, ServerOpenNewsMsg{}, m.handleServerOpenNewsAction)
	m.registerScreenActionHandler(ScreenServerUI, ServerOpenMessageBoardMsg{}, m.handleServerOpenMessageBoardAction)
	m.registerScreenActionHandler(ScreenServerUI, ServerOpenFilesMsg{}, m.handleServerOpenFilesAction)
	m.registerScreenActionHandler(ScreenServerUI, ServerOpenAccountsMsg{}, m.handleServerOpenAccountsAction)
	m.registerScreenActionHandler(ScreenServerUI, ServerOpenTasksMsg{}, m.handleServerOpenTasksAction)
	m.registerScreenActionHandler(ScreenServerUI, ServerComposeMessageMsg{}, m.handleServerComposeMessageAction)

	m.registerScreenActionHandler(ScreenFiles, FilesCancelledMsg{}, m.handleFilesCancelledAction)
	m.registerScreenActionHandler(ScreenFiles, FilesDownloadMsg{}, m.handleFilesDownloadAction)
	m.registerScreenActionHandler(ScreenFiles, FilesGetInfoMsg{}, m.handleFilesGetInfoAction)
	m.registerScreenActionHandler(ScreenFiles, FilesUploadMsg{}, m.handleFilesUploadAction)
	m.registerScreenActionHandler(ScreenFiles, FilesNavigateMsg{}, m.handleFilesNavigateAction)

	m.registerScreenActionHandler(ScreenComposeMessage, ComposeMessageSentMsg{}, m.handleComposeMessageSentAction)
	m.registerScreenActionHandler(ScreenComposeMessage, ComposeMessageCancelledMsg{}, m.handleComposeMessageCancelledAction)

	m.registerScreenActionHandler(ScreenMessageBoard, MessageBoardCancelledMsg{}, m.handleMessageBoardCancelledAction)
	m.registerScreenActionHandler(ScreenMessageBoard, MessageBoardPostRequestedMsg{}, m.handleMessageBoardPostRequestedAction)

	m.registerScreenActionHandler(ScreenTasks, TasksCancelledMsg{}, m.handleTasksCancelledAction)
}

func (m *Model) handleServerDisconnectRequestedAction(tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleServerDisconnectRequestedMsg()
}

func (m *Model) handleServerSendChatAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.handleServerSendChatMsg(msg.(ServerSendChatMsg))
	return m, nil
}

func (m *Model) handleServerOpenNewsAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.handleServerOpenNewsMsg()
	return m, nil
}

func (m *Model) handleServerOpenMessageBoardAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.handleServerOpenMessageBoardMsg()
	return m, nil
}

func (m *Model) handleServerOpenFilesAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.handleServerOpenFilesMsg()
	return m, nil
}

func (m *Model) handleServerOpenAccountsAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.handleServerOpenAccountsMsg()
	return m, nil
}

func (m *Model) handleServerOpenTasksAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.handleServerOpenTasksMsg()
	return m, nil
}

func (m *Model) handleServerComposeMessageAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleServerComposeMessageMsg(msg.(ServerComposeMessageMsg))
}

func (m *Model) handleFilesCancelledAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}

func (m *Model) handleFilesDownloadAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleFilesDownloadMsg(msg.(FilesDownloadMsg))
}

func (m *Model) handleFilesGetInfoAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.handleFilesGetInfoMsg(msg.(FilesGetInfoMsg))
	return m, nil
}

func (m *Model) handleFilesUploadAction(tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleFilesUploadMsg()
}

func (m *Model) handleFilesNavigateAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.handleFilesNavigateMsg(msg.(FilesNavigateMsg))
	return m, nil
}

func (m *Model) handleComposeMessageSentAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleComposeMessageSentMsg(msg.(ComposeMessageSentMsg))
}

func (m *Model) handleComposeMessageCancelledAction(tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleComposeMessageCancelledMsg()
}

func (m *Model) handleMessageBoardCancelledAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}

func (m *Model) handleMessageBoardPostRequestedAction(tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleMessageBoardPostRequestedMsg()
}

func (m *Model) handleTasksCancelledAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}
