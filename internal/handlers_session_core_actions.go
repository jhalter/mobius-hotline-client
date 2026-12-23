package internal

import tea "charm.land/bubbletea/v2"

func (m *Model) registerSessionCoreActionHandlers() {
	m.registerScreenActionHandler(ScreenServerUI, ServerDisconnectRequestedMsg{}, m.handleServerDisconnectRequestedAction)
	m.registerScreenActionHandler(ScreenServerUI, ServerSendChatMsg{}, m.handleServerSendChatAction)
	m.registerScreenActionHandler(ScreenServerUI, ServerSetNameMsg{}, m.handleServerSetNameMsg)
	m.registerScreenActionHandler(ScreenServerUI, ServerOpenNewsMsg{}, m.handleServerOpenNewsAction)
	m.registerScreenActionHandler(ScreenServerUI, ServerOpenMessageBoardMsg{}, m.handleServerOpenMessageBoardAction)
	m.registerScreenActionHandler(ScreenServerUI, ServerOpenFilesMsg{}, m.handleServerOpenFilesAction)
	m.registerScreenActionHandler(ScreenServerUI, ServerOpenAccountsMsg{}, m.handleServerOpenAccountsAction)
	m.registerScreenActionHandler(ScreenServerUI, ServerOpenTasksMsg{}, m.handleServerOpenTasksAction)
	m.registerScreenActionHandler(ScreenServerUI, ServerComposeMessageMsg{}, m.handleServerComposeMessageAction)
	m.registerScreenActionHandler(ScreenServerUI, ServerGetUserInfoMsg{}, m.handleServerGetUserInfoAction)

	m.registerScreenActionHandler(ScreenFiles, FilesCancelledMsg{}, m.handleFilesCancelledAction)
	m.registerScreenActionHandler(ScreenFiles, FilesDownloadMsg{}, m.handleFilesDownloadAction)
	m.registerScreenActionHandler(ScreenFiles, FilesGetInfoMsg{}, m.handleFilesGetInfoAction)
	m.registerScreenActionHandler(ScreenFiles, FilesOpenTasksMsg{}, m.handleServerOpenTasksAction)
	m.registerScreenActionHandler(ScreenFiles, FilesUploadMsg{}, m.handleFilesUploadAction)
	m.registerScreenActionHandler(ScreenFiles, FilesNavigateMsg{}, m.handleFilesNavigateAction)
	m.registerScreenActionHandler(ScreenFiles, FilesQuickviewMsg{}, m.handleFilesQuickviewAction)
	m.registerScreenActionHandler(ScreenQuickview, QuickviewClosedMsg{}, m.handleQuickviewClosedAction)
	m.registerScreenActionHandler(ScreenQuickview, QuickviewJoinBookmarkMsg{}, m.handleQuickviewJoinBookmarkAction)
	m.registerScreenActionHandler(ScreenQuickview, QuickviewSaveBookmarkMsg{}, m.handleQuickviewSaveBookmarkAction)

	m.registerScreenActionHandler(ScreenComposeMessage, ComposeMessageSentMsg{}, m.handleComposeMessageSentAction)
	m.registerScreenActionHandler(ScreenComposeMessage, ComposeMessageCancelledMsg{}, m.handleComposeMessageCancelledAction)

	m.registerScreenActionHandler(ScreenMessageBoard, MessageBoardCancelledMsg{}, m.handleMessageBoardCancelledAction)
	m.registerScreenActionHandler(ScreenMessageBoard, MessageBoardPostRequestedMsg{}, m.handleMessageBoardPostRequestedAction)

	m.registerScreenActionHandler(ScreenTasks, TasksCancelledMsg{}, m.handleTasksCancelledAction)
	m.registerScreenActionHandler(ScreenTasks, TaskCancelRequestedMsg{}, m.handleTaskCancelRequestedAction)
}

func (m *Model) handleServerDisconnectRequestedAction(tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleServerDisconnectRequestedMsg()
}

func (m *Model) handleServerSendChatAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleServerSendChatMsg(msg.(ServerSendChatMsg))
}

func (m *Model) handleServerOpenNewsAction(tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleServerOpenNewsMsg()
}

func (m *Model) handleServerOpenMessageBoardAction(tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleServerOpenMessageBoardMsg()
}

func (m *Model) handleServerOpenFilesAction(tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleServerOpenFilesMsg()
}

func (m *Model) handleServerOpenAccountsAction(tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleServerOpenAccountsMsg()
}

func (m *Model) handleServerOpenTasksAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.handleServerOpenTasksMsg()
	return m, nil
}

func (m *Model) handleServerComposeMessageAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleServerComposeMessageMsg(msg.(ServerComposeMessageMsg))
}

func (m *Model) handleServerGetUserInfoAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleServerGetUserInfoMsg(msg.(ServerGetUserInfoMsg))
}

func (m *Model) handleFilesCancelledAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}

func (m *Model) handleFilesDownloadAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleFilesDownloadMsg(msg.(FilesDownloadMsg))
}

func (m *Model) handleFilesGetInfoAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleFilesGetInfoMsg(msg.(FilesGetInfoMsg))
}

func (m *Model) handleFilesUploadAction(tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleFilesUploadMsg()
}

func (m *Model) handleFilesNavigateAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleFilesNavigateMsg(msg.(FilesNavigateMsg))
}

func (m *Model) handleFilesQuickviewAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleFilesQuickviewMsg(msg.(FilesQuickviewMsg))
}

func (m *Model) handleQuickviewClosedAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.handleQuickviewClosedMsg()
	return m, nil
}

func (m *Model) handleQuickviewJoinBookmarkAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleQuickviewJoinBookmarkMsg(msg.(QuickviewJoinBookmarkMsg))
}

func (m *Model) handleQuickviewSaveBookmarkAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleQuickviewSaveBookmarkMsg(msg.(QuickviewSaveBookmarkMsg))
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

func (m *Model) handleTaskCancelRequestedAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.cancelTransfer(m.taskManager.Get(msg.(TaskCancelRequestedMsg).TaskID))
}

func (m *Model) handleTasksCancelledAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}
