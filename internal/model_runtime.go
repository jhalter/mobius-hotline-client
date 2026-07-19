package internal

import (
	"fmt"
	"reflect"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

func (m *Model) Init() tea.Cmd {
	// Initialize home screen
	m.homeScreen = NewHomeScreen(m)

	m.registerHandler(tea.WindowSizeMsg{}, m.handleWindowResize)
	m.registerHandler(chatMsg{}, m.handleChatMsgfunc)
	m.registerHandler(newNewsMsg{}, m.handleNewNewsMsg)
	m.registerHandler(userListMsg{}, m.handleUserListMsg)
	m.registerHandler(messageBoardMsg{}, m.handleMessageBoardMsg)
	m.registerHandler(errorMsg{}, m.handleErrorMsg)
	m.registerHandler(serverMsgMsg{}, m.handleServerMsgMsg)
	m.registerHandler(agreementMsg{}, m.handleAgreementMsg)
	m.registerHandler(serverConnectedMsg{}, m.handleServerConnectedMsg)
	m.registerHandler(serverConnectionAttemptMsg{}, m.handleServerConnectionAttemptMsg)
	m.registerHandler(trackerListMsg{}, m.handleTrackerListMsg)
	m.registerScreenActionHandler(ScreenSettings, SettingsSavedMsg{}, m.handleSettingsSavedMsg)
	m.registerScreenActionHandler(ScreenSettings, SettingsCancelledMsg{}, m.handleSettingsCancelledMsg)

	m.registerHandler(filesMsg{}, m.handleFilesMsg)
	m.registerHandler(newsCategoriesMsg{}, m.handleNewsCategoriesMsg)
	m.registerHandler(newsArticlesMsg{}, m.handleNewsArticlesMsg)
	m.registerHandler(newsArticleDataMsg{}, m.handleNewsArticleDataMsg)
	m.registerHandler(fileInfoMsg{}, m.handleFileInfoMsg)
	m.registerHandler(accountListMsg{}, m.handleAccountListMsg)
	m.registerScreenActionHandler(ScreenAccounts, AccountEditRequestMsg{}, m.handleAccountEditRequestMsg)
	m.registerScreenActionHandler(ScreenAccounts, AccountNewRequestMsg{}, m.handleAccountNewRequestMsg)
	m.registerScreenActionHandler(ScreenAccountEdit, AccountEditCancelledMsg{}, m.handleAccountEditCancelledMsg)
	m.registerScreenActionHandler(ScreenAccountEdit, AccountsSaveMsg{}, m.handleAccountsSaveMsg)
	m.registerHandler(accountSaveSuccessMsg{}, m.handleAccountSaveSuccessMsg)
	m.registerScreenActionHandler(ScreenAccountEdit, AccountsDeleteMsg{}, m.handleAccountsDeleteMsg)
	m.registerHandler(accountDeleteSuccessMsg{}, m.handleAccountDeleteSuccessMsg)
	m.registerHandler(taskProgressMsg{}, m.handleTaskProgressMsg)
	m.registerHandler(taskStatusMsg{}, m.handleTaskStatusMsg)
	m.registerHandler(transferRequestResultMsg{}, m.handleTransferRequestResultMsg)
	m.registerHandler(fileUploadPreparedMsg{}, m.handleFileUploadPreparedMsg)
	m.registerHandler(downloadReplyMsg{}, m.handleDownloadReplyMsg)
	m.registerHandler(uploadReplyMsg{}, m.handleUploadReplyMsg)
	m.registerScreenActionHandler(ScreenModal, ModalButtonClickedMsg{}, m.handleModalButtonClickedMsgHandler)
	m.registerScreenActionHandler(ScreenModal, ModalCancelledMsg{}, m.handleModalCancelledMsgHandler)
	m.registerScreenActionHandler(ScreenLoading, LoadingCancelledMsg{}, m.handleLoadingCancelledMsgHandler)
	m.registerGlobalScreenActionHandlers()
	m.registerSessionCoreActionHandlers()
	m.registerSessionNewsActionHandlers()

	return nil
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if scoped, ok := msg.(sessionScreenActionMsg); ok {
		session := m.activeSession()
		if session == nil || session.ID != scoped.sessionID {
			return m, nil
		}
		msg = scoped.msg
	}

	m.logger.Debug("Update UI", "tea.Msg", fmt.Sprintf("%v", msg), "currentScreen", m.CurrentScreen())

	// Handle global keybindings
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		switch keyMsg.String() {
		case "ctrl+q":
			return m, tea.Quit
		case "ctrl+l":
			m.logsScreen = NewLogsScreen(m.debugBuffer, m)
			m.PushScreen(ScreenLogs)
			return m, nil
		// Tab switching shortcuts (F1 through F9, F10 for 10th)
		case "f1":
			m.switchToSession(0)
			return m, nil
		case "f2":
			m.switchToSession(1)
			return m, nil
		case "f3":
			m.switchToSession(2)
			return m, nil
		case "f4":
			m.switchToSession(3)
			return m, nil
		case "f5":
			m.switchToSession(4)
			return m, nil
		case "f6":
			m.switchToSession(5)
			return m, nil
		case "f7":
			m.switchToSession(6)
			return m, nil
		case "f8":
			m.switchToSession(7)
			return m, nil
		case "f9":
			m.switchToSession(8)
			return m, nil
		case "f10":
			m.switchToSession(9)
			return m, nil
		case "ctrl+k":
			// Show quick menu only when NOT on a server screen (which uses ctrl+n for News)
			m.quickMenuScreen = NewQuickMenuScreen(m)
			m.PushScreen(ScreenQuickMenu)
			return m, nil

		case "ctrl+tab":
			m.switchToNextSession()
			return m, nil
		case "ctrl+shift+tab":
			m.switchToPreviousSession()
			return m, nil
		}
	}

	// Handle session disconnect
	if disconnectMsg, ok := msg.(disconnectSessionMsg); ok {
		session := m.getSessionByID(disconnectMsg.sessionID)
		if session == nil {
			return m, nil
		}
		wasVisibleAgreementOrigin := m.isAgreementModalForSession(session.ID)

		// Only show error if client didn't initiate disconnect
		var cmd tea.Cmd
		if !session.clientDisconnecting {
			cmd = func() tea.Msg {
				return errorMsg{text: "Server connection closed."}
			}
		}

		// Remove the session
		m.clearPendingAgreement(session)
		sessionIndex := m.getSessionIndex(disconnectMsg.sessionID)
		if sessionIndex >= 0 {
			m.removeSession(sessionIndex)
		}

		// A session can disappear while its agreement is on screen. Reuse the
		// same modal history entry for the next pending agreement instead of
		// leaving a modal whose origin no longer exists.
		var agreementCmd tea.Cmd
		if wasVisibleAgreementOrigin {
			agreementCmd = m.advanceAgreementModal()
		}

		// If no more sessions, navigate to home
		if len(m.sessions) == 0 {
			m.NavigateTo(ScreenHome)
		}

		// Do not replace an unresolved agreement with a generic disconnect
		// error. The agreement queue remains the active interaction.
		if m.isShowingAgreementModal() {
			return m, agreementCmd
		}

		return m, cmd
	}

	// Transaction callbacks wrap messages that need to mutate a particular
	// session. Apply those mutations here on Bubble Tea's update loop.
	if sessionMsg, ok := msg.(SessionMsg); ok {
		return m.handleSessionMsg(sessionMsg)
	}

	// Check if we have a registered handler for this message type
	msgType := reflect.TypeOf(msg)
	if handler, ok := m.msgHandlers[msgType]; ok {
		return handler(msg)
	}

	if screen := m.currentScreen(); screen != nil {
		_, cmd := screen.Update(msg)
		visibleScreen := m.visibleScreen()
		if session := m.activeSession(); session != nil && isServerScreen(visibleScreen) {
			cmd = m.scopeSessionScreenActionCommand(session.ID, cmd)
		}
		return m, cmd
	}

	return m, nil
}

func (m *Model) scopeSessionScreenActionCommand(sessionID string, cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg {
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			scoped := make(tea.BatchMsg, len(batch))
			for index, batchCmd := range batch {
				scoped[index] = m.scopeSessionScreenActionCommand(sessionID, batchCmd)
			}
			return scoped
		}
		if _, alreadyScoped := msg.(sessionScreenActionMsg); alreadyScoped {
			return msg
		}
		owner, isAction := m.screenActionOwners[reflect.TypeOf(msg)]
		if !isAction || !isServerScreen(owner) {
			return msg
		}
		return sessionScreenActionMsg{sessionID: sessionID, msg: msg}
	}
}

func (m *Model) View() tea.View {
	screen := m.currentScreen()
	if screen == nil {
		v := tea.NewView("")
		v.AltScreen = true
		return v
	}

	screenView := screen.View()

	var v tea.View
	// Show tab bar when connected to servers and on a server-related screen
	if len(m.sessions) > 0 && isServerScreen(m.CurrentScreen()) {
		tabBar := m.RenderTabBar()
		tabBarHeight := lipgloss.Height(tabBar)
		// Use lipgloss layers to compose tab bar above screen content
		tabBarLayer := lipgloss.NewLayer(tabBar)
		screenLayer := lipgloss.NewLayer(screenView.Content).Y(tabBarHeight)
		compositor := lipgloss.NewCompositor(tabBarLayer, screenLayer)
		v = tea.NewView(compositor.Render())
	} else {
		v = screenView
	}
	// Set global background color
	v.BackgroundColor = style.CurrentTheme.BackgroundPanel
	v.ForegroundColor = style.CurrentTheme.TextColor

	v.AltScreen = true
	return v
}

func (m *Model) Start() error {
	// Store program reference for sending messages from transaction handlers
	m.program = tea.NewProgram(m)

	// Transaction handlers are now registered per-session in registerSessionHandlers()

	_, err := m.program.Run()
	return err
}
