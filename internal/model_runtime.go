package internal

import (
	"fmt"
	"os"
	"reflect"

	"charm.land/bubbles/v2/progress"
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
	m.registerHandler(serverReachedMsg{}, m.handleServerReachedMsg)
	m.registerHandler(trackerListMsg{}, m.handleTrackerListMsg)
	m.registerHandler(trackerFetchResultMsg{}, m.handleTrackerFetchResultMsg)
	m.registerHandler(clockTickMsg{}, m.handleClockTick)
	m.registerHandler(toastFadeMsg{}, m.handleToastFade)
	m.registerHandler(toastFrameMsg{}, m.handleToastFrame)
	m.registerHandler(toastExpiredMsg{}, m.handleToastExpired)
	m.registerHandler(tea.FocusMsg{}, m.handleFocus)
	m.registerHandler(tea.ImageSupportMsg{}, m.handleImageSupport)
	m.registerHandler(tea.BlurMsg{}, m.handleBlur)
	m.registerHandler(homeBannerFrameMsg{}, m.handleHomeBannerFrame)
	m.registerHandler(preferencesSavedMsg{}, m.handlePreferencesSavedMsg)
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
	m.registerHandler(discardExpiredMsg{}, m.handleDiscardExpired)
	m.registerHandler(discardWarningMsg{}, m.handleDiscardWarning)
	m.registerHandler(chatEndedMsg{}, m.handleChatEnded)
	m.registerHandler(modalSettledMsg{}, m.handleModalSettled)
	m.registerScreenActionHandler(ScreenAccountEdit, AccountsDeleteMsg{}, m.handleAccountsDeleteMsg)
	m.registerHandler(taskProgressMsg{}, m.handleTaskProgressMsg)
	m.registerHandler(progress.FrameMsg{}, m.handleProgressFrameMsg)
	m.registerHandler(taskStatusMsg{}, m.handleTaskStatusMsg)
	m.registerHandler(uploadSavedMsg{}, m.handleUploadSavedMsg)
	m.registerHandler(transferRequestResultMsg{}, m.handleTransferRequestResultMsg)
	m.registerHandler(fileUploadPreparedMsg{}, m.handleFileUploadPreparedMsg)
	m.registerHandler(downloadReplyMsg{}, m.handleDownloadReplyMsg)
	m.registerHandler(uploadReplyMsg{}, m.handleUploadReplyMsg)
	m.registerScreenActionHandler(ScreenModal, ModalButtonClickedMsg{}, m.handleModalButtonClickedMsgHandler)
	m.registerScreenActionHandler(ScreenModal, ModalCancelledMsg{}, m.handleModalCancelledMsgHandler)
	m.registerScreenActionHandler(ScreenLoading, LoadingCancelledMsg{}, m.handleLoadingCancelledMsgHandler)
	m.registerGlobalScreenActionHandlers()
	m.registerSessionCoreActionHandlers()
	m.registerPrivateChatActionHandlers()
	m.registerSessionNewsActionHandlers()

	m.registerHandler(updateAvailableMsg{}, m.handleUpdateAvailable)

	m.bannerAnimating = true
	return tea.Batch(clockTick(), homeBannerFrame(), m.checkForUpdate(), tea.RequestImageSupport)
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	scene := m.imageScene()
	model, cmd := m.update(msg)
	// Bubble Tea's renderer can lose track of the cells under a picture when
	// the pictures on screen change, leaving stale characters (or Kitty's
	// image placeholders, drawn as "�") behind. Repaint the whole screen
	// whenever that happens.
	if after := m.imageScene(); after != scene && (!scene.banner.Empty() || !after.banner.Empty()) {
		cmd = tea.Batch(cmd, tea.ClearScreen)
	}
	// The home banner animates only while it is on screen. Restart it when
	// the user comes back home.
	if !m.bannerAnimating && m.visibleScreen() == ScreenHome {
		m.bannerAnimating = true
		cmd = tea.Batch(cmd, homeBannerFrame())
	}
	if heldCmd := m.showHeldDialogs(); heldCmd != nil {
		cmd = tea.Batch(cmd, heldCmd)
	}
	// Close the connections of sessions this update removed.
	if closeCmd := m.closePendingConnections(); closeCmd != nil {
		cmd = tea.Batch(cmd, closeCmd)
	}
	// A rejoin moves on to its next server once the last one is done.
	if rejoinCmd := m.continueRejoin(); rejoinCmd != nil {
		cmd = tea.Batch(cmd, rejoinCmd)
	}
	return model, cmd
}

// closePendingConnections returns the command that closes the connections
// of removed sessions, and forgets them.
func (m *Model) closePendingConnections() tea.Cmd {
	if len(m.connectionsToClose) == 0 {
		return nil
	}
	clients := m.connectionsToClose
	m.connectionsToClose = nil
	return func() tea.Msg {
		for _, client := range clients {
			_ = client.Close()
		}
		return nil
	}
}

func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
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
		if keyMsg.String() != "ctrl+q" {
			m.quitWarned = false
		}
		switch keyMsg.String() {
		case "ctrl+l", "ctrl+k", "shift+right", "ctrl+tab", "shift+left", "ctrl+shift+tab",
			"f1", "f2", "f3", "f4", "f5", "f6", "f7", "f8", "f9", "f10":
			if first := m.answerFirst(); first != "" {
				return m, m.pushToast(toastInfo, first)
			}
		}
		switch keyMsg.String() {
		case "ctrl+q":
			return m, m.askToQuit()
		case "ctrl+l":
			m.toggleGlobalScreen(ScreenLogs, func() { m.logsScreen = NewLogsScreen(m.debugBuffer, m) })
			return m, nil
		case "ctrl+c":
			// The news uses it for a new category. Anywhere else it is likely
			// meant to quit.
			if m.visibleScreen() != ScreenNews || m.activeSession().newsScreen.IsViewingCategory() {
				return m, m.pushToast(toastInfo, "ctrl+q quits")
			}
		// Tab switching shortcuts (F1 through F9, F10 for 10th)
		case "f1":
			return m, m.showSession(0)
		case "f2":
			return m, m.showSession(1)
		case "f3":
			return m, m.showSession(2)
		case "f4":
			return m, m.showSession(3)
		case "f5":
			return m, m.showSession(4)
		case "f6":
			return m, m.showSession(5)
		case "f7":
			return m, m.showSession(6)
		case "f8":
			return m, m.showSession(7)
		case "f9":
			return m, m.showSession(8)
		case "f10":
			return m, m.showSession(9)
		case "ctrl+r":
			// From any of the server's screens, so what is open or being
			// written stays put.
			if session := m.activeSession(); session != nil && session.offline && isServerScreen(m.visibleScreen()) {
				return m, m.reconnect(session)
			}
		case "ctrl+k":
			m.toggleGlobalScreen(ScreenQuickMenu, func() { m.quickMenuScreen = NewQuickMenuScreen(m) })
			return m, nil

		// Cycle server tabs. Many terminals (iTerm2, Terminal.app) keep
		// ctrl+tab for their own tabs, so shift+arrows work there too; the
		// chat input's textinput leaves them unbound.
		case "shift+right", "ctrl+tab":
			return m, m.switchToNextSession()
		case "shift+left", "ctrl+shift+tab":
			return m, m.switchToPreviousSession()
		}
	}

	if m.CurrentScreen() == ScreenModal && m.modalScreen != nil && m.modalScreen.settling {
		switch msg.(type) {
		case tea.KeyPressMsg, tea.PasteMsg:
			return m, m.holdKey(msg)
		}
	}

	if mouseMsg, ok := msg.(tea.MouseMsg); ok {
		if model, cmd, handled := m.handleMouse(mouseMsg); handled {
			return model, cmd
		}
	}

	// Handle session disconnect
	if disconnectMsg, ok := msg.(disconnectSessionMsg); ok {
		session := m.getSessionByID(disconnectMsg.sessionID)
		if session == nil || session.offline {
			return m, nil
		}
		if !session.clientDisconnecting && session.loggedIn() {
			return m, m.dropSession(session)
		}
		wasVisibleAgreementOrigin := m.isAgreementModalForSession(session.ID)
		wasVisiblePrivateMessageOrigin := m.isShowingPrivateMessageModalForSession(session.ID)
		wasVisibleSessionModalOrigin := m.isShowingDeferredSessionModalForSession(session.ID)

		// Only show error if client didn't initiate disconnect
		var cmd tea.Cmd
		serverSaid := ""
		if !session.clientDisconnecting {
			serverSaid = session.disconnectMessage
			cmd = func() tea.Msg {
				return errorMsg{text: "The connection to " + session.tabName() + " was closed."}
			}
		}

		// Remove the session
		m.clearPendingAgreement(session)
		sessionIndex := m.getSessionIndex(disconnectMsg.sessionID)
		onScreen := session == m.activeSession()
		if sessionIndex >= 0 {
			m.removeSession(sessionIndex)
		}
		if onScreen {
			m.showActiveSessionBeneath()
		}
		if wasVisiblePrivateMessageOrigin || wasVisibleSessionModalOrigin {
			m.PopScreen()
		}

		// A session can disappear while its agreement is on screen. Reuse the
		// same modal history entry for the next pending agreement instead of
		// leaving a modal whose origin no longer exists.
		var deferredModalCmd tea.Cmd
		if wasVisibleAgreementOrigin {
			deferredModalCmd = m.advanceAgreementModal()
		}

		if wasVisibleAgreementOrigin && !m.isShowingAgreementModal() {
			deferredModalCmd = m.showNextDeferredModal()
		}
		if wasVisiblePrivateMessageOrigin || wasVisibleSessionModalOrigin {
			deferredModalCmd = m.showNextDeferredModal()
		}

		// What the server said is always shown, after any modal on screen.
		if serverSaid != "" {
			if m.soundPlayer != nil {
				m.soundPlayer.PlayAsync(SoundError)
			}
			return m, tea.Batch(deferredModalCmd,
				m.showOrDeferGlobalModal(ModalTypeError, "Disconnected from "+session.tabName(), serverSaid, []string{"Close"}))
		}

		// Do not replace an unresolved agreement with a generic disconnect
		// error. The agreement queue remains the active interaction.
		if m.isShowingAgreementModal() {
			return m, deferredModalCmd
		}
		if wasVisibleAgreementOrigin || wasVisiblePrivateMessageOrigin || wasVisibleSessionModalOrigin {
			return m, tea.Batch(deferredModalCmd, cmd)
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

	var content string
	var images []tea.Image
	var cursor *tea.Cursor
	visible := m.visibleScreen()
	if isOverlayScreen(visible) {
		content, images = m.overlayView(screen.View())
	} else {
		view := m.drawScreen(visible, screen)
		content, images, cursor = view.Content, view.Images, view.Cursor
	}

	if len(m.toasts) > 0 {
		toasts, areas := m.toastLayers(lipgloss.Height(content))
		content = lipgloss.NewCompositor(append([]*lipgloss.Layer{lipgloss.NewLayer(content)}, toasts...)...).Render()
		for _, area := range areas {
			images = clipImagesAround(images, area)
		}
	}

	v := tea.NewView(content)
	v.Images = images
	v.Cursor = cursor
	// Set global background color
	v.BackgroundColor = style.CurrentTheme.BackgroundPanel
	v.ForegroundColor = style.CurrentTheme.TextColor
	v.WindowTitle = m.windowTitle()
	v.ProgressBar = m.transferProgress()
	v.ReportFocus = true
	if m.prefs == nil || !m.prefs.DisableMouse {
		v.MouseMode = tea.MouseModeCellMotion
	}

	v.AltScreen = true
	return v
}

func (m *Model) Start() error {
	// Store program reference for sending messages from transaction handlers
	var opts []tea.ProgramOption
	if protocol, ok := preferredImageProtocol(os.Getenv); ok {
		opts = append(opts, tea.WithImageProtocol(protocol))
	}
	m.roundedTabs = drawsPowerlineGlyphs(os.Getenv)
	m.program = tea.NewProgram(m, opts...)

	// Transaction handlers are now registered per-session in registerSessionHandlers()

	_, err := m.program.Run()
	return err
}
