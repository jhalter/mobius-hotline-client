package internal

import (
	"fmt"
	"regexp"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/mobius-hotline-client/internal/style"
	"github.com/jhalter/mobius/hotline"
)

func (m *Model) handleChatMsgfunc(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	return m, m.reduceChatMessage(session, msg.(chatMsg))
}

func (m *Model) reduceChatMessage(session *ServerSession, msg chatMsg) tea.Cmd {
	m.addChatMessage(session, msg.text)
	if m.inBackground() {
		m.unreadWhileBlurred++
	}
	if session != m.activeSession() {
		session.hasUnreadActivity = true
		return nil
	}
	if m.soundPlayer != nil {
		m.soundPlayer.PlayAsync(SoundChatMsg)
	}
	// Ring for attention only when the window is in the background, or when
	// the terminal doesn't report focus at all.
	if m.prefs.EnableBell && (!m.focusReported || m.blurred) {
		return m.ringBell()
	}
	return nil
}

// chatSpeakerPattern matches the speaker prefix of a chat line, such as
// "  alice:  ".
var chatSpeakerPattern = regexp.MustCompile(`^[^:]*:`)

func (m *Model) addChatMessage(session *ServerSession, text string) {
	var formattedMsg string

	// Check if this is a system message (already styled, starts with <<<)
	if strings.Contains(text, "<<<") {
		// System messages are already styled, use as-is
		formattedMsg = text
	} else {
		// Color the speaker so each person keeps the same color.
		match := chatSpeakerPattern.FindString(text)
		message := strings.TrimPrefix(text, match)
		speaker := strings.TrimSuffix(strings.TrimSpace(match), ":")
		formattedMsg = style.UsernameStyle.Foreground(style.NickColor(speaker)).Render(match) + message
	}

	// Add to server screen if it exists
	if session.serverScreen != nil {
		session.serverScreen.AddChatMessage(formattedMsg)
	}
}

// addSystemMessage adds a muted, single-line notice such as a join or leave
// to a session's chat.
func (m *Model) addSystemMessage(session *ServerSession, icon, text string) {
	if session.serverScreen == nil {
		return
	}
	session.serverScreen.AddChatMessage(style.SystemMessageStyle.Render(icon + " " + text))
}

// handleSessionMsg applies transaction results to their originating session on
// the Bubble Tea update loop.
func (m *Model) handleSessionMsg(msg SessionMsg) (tea.Model, tea.Cmd) {
	session := m.getSessionByID(msg.SessionID)
	if session == nil {
		return m, nil
	}

	switch sessionUpdate := msg.Msg.(type) {
	case chatMsg:
		return m, m.reduceChatMessage(session, sessionUpdate)

	case newNewsMsg:
		if session == m.activeSession() {
			if m.soundPlayer != nil {
				m.soundPlayer.PlayAsync(SoundNewNews)
			}
		} else {
			session.hasUnreadActivity = true
		}

	case serverMsgMsg:
		return m, m.reducePrivateMessage(session, sessionUpdate)

	case userListMsg:
		m.reduceUserList(session, sessionUpdate)

	case errorMsg:
		return m, m.reduceSessionError(session, sessionUpdate)

	case filesMsg:
		m.reduceFilesMessage(session, sessionUpdate)

	case fileInfoMsg:
		notice := m.reduceFileInfoMessage(session, sessionUpdate)
		return m, m.showOrDeferSessionModal(session, notice.modalType, notice.title, notice.content, notice.buttons)

	case messageBoardMsg:
		m.reduceMessageBoardMessage(session, sessionUpdate)

	case newsCategoriesMsg:
		m.reduceNewsCategoriesMessage(session, sessionUpdate)

	case newsArticlesMsg:
		m.reduceNewsArticlesMessage(session, sessionUpdate)

	case newsArticleDataMsg:
		m.reduceNewsArticleDataMessage(session, sessionUpdate)

	case accountListMsg:
		m.reduceAccountListMessage(session, sessionUpdate)

	case userChangedMsg:
		newUser := sessionUpdate.user
		updated := false
		newUserList := make([]hotline.User, 0, len(session.userList)+1)
		for _, user := range session.userList {
			if user.ID == newUser.ID {
				if user.Name != newUser.Name {
					m.addSystemMessage(session, "✎", fmt.Sprintf("%s is now known as %s", user.Name, newUser.Name))
				}
				user = newUser
				updated = true
			}
			newUserList = append(newUserList, user)
		}
		if !updated {
			newUserList = append(newUserList, newUser)
			if session == m.activeSession() && m.soundPlayer != nil {
				m.soundPlayer.PlayAsync(SoundUserJoin)
			} else if session != m.activeSession() {
				session.hasUnreadActivity = true
			}
			m.addSystemMessage(session, "→", newUser.Name+" joined")
		}
		session.userList = newUserList
		if session.serverScreen != nil {
			session.serverScreen.SetUserList(newUserList)
		}

	case userDeletedMsg:
		newUserList := make([]hotline.User, 0, len(session.userList))
		leavingUsername := ""
		for _, user := range session.userList {
			if user.ID == sessionUpdate.userID {
				leavingUsername = user.Name
				continue
			}
			newUserList = append(newUserList, user)
		}
		if leavingUsername != "" {
			if session == m.activeSession() && m.soundPlayer != nil {
				m.soundPlayer.PlayAsync(SoundUserLeave)
			} else if session != m.activeSession() {
				session.hasUnreadActivity = true
			}
			m.addSystemMessage(session, "←", leavingUsername+" left")
		}
		session.userList = newUserList
		if session.serverScreen != nil {
			session.serverScreen.SetUserList(newUserList)
		}

	case userAccessMsg:
		session.userAccess = sessionUpdate.access
		m.logger.Debug("Permissions", "bits", fmt.Sprintf("%b", session.userAccess))
		if session.serverScreen != nil {
			session.serverScreen.SetUserAccess(session.userAccess)
		}
		if session.messageBoardScreen != nil {
			session.messageBoardScreen.SetUserAccess(session.userAccess)
		}

	case outboxSentMsg:
		return m, m.handleOutboxSent(session, sessionUpdate)

	case keepaliveTickMsg:
		return m, m.handleKeepaliveTick(session)

	case chatSendResultMsg:
		if sessionUpdate.err != nil && session.serverScreen != nil {
			session.serverScreen.restoreFailedChat(sessionUpdate.text, sessionUpdate.err.Error())
		}

	case bannerReplyMsg:
		return m, m.reduceBannerReply(session, sessionUpdate)

	case bannerLoadedMsg:
		if session.serverScreen == nil {
			return m, nil
		}
		cmd := session.serverScreen.SetBanner(session.ID, sessionUpdate.banner)
		if !m.imageCellsKnown {
			// Size the banner to the terminal's real cell shape.
			cmd = tea.Batch(cmd, tea.RequestImageSupport)
		}
		return m, cmd

	case bannerFrameMsg:
		if session.serverScreen == nil {
			return m, nil
		}
		return m, session.serverScreen.AdvanceBanner(session.ID, sessionUpdate.seq, m.bannerOnScreen(session))

	case downloadReplyMsg:
		return m.handleDownloadReplyForSession(session, sessionUpdate)

	case folderDownloadReplyMsg:
		return m.handleFolderDownloadReplyForSession(session, sessionUpdate)

	case uploadReplyMsg:
		return m.handleUploadReplyForSession(session, sessionUpdate)

	case transferRejectedMsg:
		return m, m.reduceTransferRejected(session, sessionUpdate)

	case agreementMsg:
		m.enqueueAgreement(session, sessionUpdate.text)
		return m, m.showNextPendingAgreement()

	case agreementSendResultMsg:
		if !session.hasPendingAgreement || sessionUpdate.token != session.pendingAgreementToken {
			break
		}
		if sessionUpdate.err != nil {
			session.agreementSubmitting = false
			if m.isAgreementModalForSession(session.ID) &&
				m.modalScreen.agreementToken == session.pendingAgreementToken {
				return m, m.modalScreen.setAgreementError(fmt.Sprintf("Failed to accept server agreement: %v", sessionUpdate.err))
			}
		}

	case agreedMsg:
		m.clearPendingAgreement(session)
		session.NavigateTo(ScreenServerUI)
		if m.isAgreementModalForSession(session.ID) {
			if cmd := m.advanceAgreementModal(); cmd != nil {
				return m, cmd
			}
		}
		// An acknowledgement for a queued agreement can arrive before the
		// agreement currently on screen. Do not let that background response
		// dismiss the unresolved modal.
		if session == m.activeSession() && !m.isShowingAgreementModal() {
			m.NavigateTo(ScreenServerUI)
		}
		if !m.isShowingAgreementModal() {
			return m, m.showNextDeferredModal()
		}
	}

	return m, nil
}

func (m *Model) handleUserListMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}

	m.reduceUserList(session, msg.(userListMsg))
	return m, nil
}

func (m *Model) reduceUserList(session *ServerSession, msg userListMsg) {
	session.userList = msg.users

	// Update server screen if it exists
	if session.serverScreen != nil {
		session.serverScreen.SetUserList(msg.users)
	}
}

func (m *Model) handleErrorMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	errorMessage := msg.(errorMsg)
	m.logger.Error("Received error message", "text", errorMessage.text)
	if m.soundPlayer != nil {
		m.soundPlayer.PlayAsync(SoundError)
	}
	if m.isShowingAgreementModal() {
		// Preserve the agreement form's current lifecycle. In particular, an
		// unrelated error must not make an in-flight submission look retryable.
		m.modalScreen.setAgreementNotice(errorMessage.text)
		return m, nil
	}
	// Pop loading screen if it's active, so error modal replaces it properly
	if m.CurrentScreen() == ScreenLoading {
		m.PopScreen()
	}
	return m, m.showOrDeferGlobalModal(ModalTypeError, "✖ Error", errorMessage.text, []string{"Close"})
}

func (m *Model) reduceSessionError(session *ServerSession, errorMessage errorMsg) tea.Cmd {
	m.logger.Error("Received session error message", "sessionID", session.ID, "text", errorMessage.text)
	if session != m.activeSession() {
		return m.showOrDeferSessionModal(session, ModalTypeError, "✖ Error", errorMessage.text, []string{"Close"})
	}
	if m.soundPlayer != nil {
		m.soundPlayer.PlayAsync(SoundError)
	}
	if m.isAgreementModalForSession(session.ID) {
		m.modalScreen.setAgreementNotice(errorMessage.text)
		return nil
	}
	if m.CurrentScreen() == ScreenLoading {
		m.PopScreen()
	}
	return m.showOrDeferSessionModal(session, ModalTypeError, "✖ Error", errorMessage.text, []string{"Close"})
}

func (m *Model) handleServerMsgMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	return m, m.reducePrivateMessage(session, msg.(serverMsgMsg))
}

func (m *Model) reducePrivateMessage(session *ServerSession, serverMessage serverMsgMsg) tea.Cmd {
	// Add to private message stack
	pm := PrivateMessage{
		From:   serverMessage.from,
		UserID: serverMessage.userID,
		Text:   serverMessage.text,
		Time:   serverMessage.time,
	}
	session.privateMessages = append(session.privateMessages, pm)
	if session != m.activeSession() {
		session.hasUnreadActivity = true
		if m.isShowingPrivateMessageModalForSession(session.ID) {
			return m.showPrivateMessageModal(session)
		}
		return nil
	}
	if m.soundPlayer != nil {
		m.soundPlayer.PlayAsync(SoundServerMsg)
	}
	return m.showPrivateMessageModal(session)
}

func (m *Model) handleAgreementMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	agreementMessage := msg.(agreementMsg)
	session := m.activeSession()
	if session != nil {
		m.enqueueAgreement(session, agreementMessage.text)
		return m, m.showNextPendingAgreement()
	}
	return m, m.showAgreementModal("", agreementMessage.text, 0, false)
}

func (m *Model) isAgreementModalForSession(sessionID string) bool {
	return m.isShowingAgreementModal() && m.modalScreen.sessionID == sessionID
}

func (m *Model) isShowingAgreementModal() bool {
	return m.CurrentScreen() == ScreenModal && m.modalScreen != nil &&
		m.modalScreen.modalType == ModalTypeAgreement
}

func (m *Model) nextPendingAgreement() *ServerSession {
	for len(m.agreementQueue) > 0 {
		session := m.getSessionByID(m.agreementQueue[0])
		if session != nil && session.hasPendingAgreement {
			return session
		}
		m.agreementQueue = m.agreementQueue[1:]
	}
	return nil
}

func (m *Model) enqueueAgreement(session *ServerSession, text string) {
	if session == nil || session.hasPendingAgreement {
		return
	}
	m.nextAgreementToken++
	if m.nextAgreementToken == 0 {
		m.nextAgreementToken++
	}
	session.pendingAgreement = text
	session.hasPendingAgreement = true
	session.pendingAgreementToken = m.nextAgreementToken
	session.agreementSubmitting = false
	m.agreementQueue = append(m.agreementQueue, session.ID)
}

func (m *Model) clearPendingAgreement(session *ServerSession) {
	if session == nil {
		return
	}
	session.pendingAgreement = ""
	session.hasPendingAgreement = false
	session.pendingAgreementToken = 0
	session.agreementSubmitting = false

	filtered := m.agreementQueue[:0]
	for _, sessionID := range m.agreementQueue {
		if sessionID != session.ID {
			filtered = append(filtered, sessionID)
		}
	}
	m.agreementQueue = filtered
}

func (m *Model) showNextPendingAgreement() tea.Cmd {
	// Any visible modal owns the single modal presentation slot. In
	// particular, do not replace the currently visible agreement merely
	// because another session appears earlier in the session list.
	if m.CurrentScreen() == ScreenModal {
		return nil
	}
	if session := m.nextPendingAgreement(); session != nil {
		return m.showAgreementModal(session.ID, session.pendingAgreement, session.pendingAgreementToken, false)
	}
	return nil
}

func (m *Model) advanceAgreementModal() tea.Cmd {
	if session := m.nextPendingAgreement(); session != nil {
		return m.showAgreementModal(session.ID, session.pendingAgreement, session.pendingAgreementToken, true)
	}
	if m.isShowingAgreementModal() {
		m.PopScreen()
	}
	return nil
}

func (m *Model) showAgreementModal(sessionID, text string, token uint64, replace bool) tea.Cmd {
	// Only remove a loading screen when it belongs to the session whose
	// agreement is being shown.
	if session := m.activeSession(); session != nil && session.ID == sessionID && m.CurrentScreen() == ScreenLoading {
		m.PopScreen()
	}
	m.modalScreen = NewModalScreen(
		ModalTypeAgreement,
		"Server Agreement",
		text,
		[]string{"Disagree", "Agree"},
		m,
	)
	m.modalScreen.bindAgreement(sessionID, token)
	if !replace {
		m.PushScreen(ScreenModal)
	}
	return m.modalScreen.Init()
}

func (m *Model) handleServerConnectedMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	serverConnected := msg.(serverConnectedMsg)
	session := m.getSessionByID(serverConnected.sessionID)
	if session == nil {
		return m, nil
	}
	isActive := session == m.activeSession()
	// The server accepted the login; the connection attempt is complete.
	m.endConnectAttemptForSession(session.ID)

	// Pop loading screen if it's active
	if isActive && m.CurrentScreen() == ScreenLoading {
		m.PopScreen()
	}

	session.serverName = session.DisplayName

	// Create and initialize ServerScreen for this session
	session.serverScreen = NewServerScreen(m)
	session.serverScreen.SetServerName(session.DisplayName)
	session.serverScreen.SetSize(m.width, m.height)
	session.serverScreen.SetUserAccess(session.userAccess)
	session.serverScreen.FocusChatInput()

	if isActive {
		m.NavigateTo(ScreenServerUI)
		if m.soundPlayer != nil {
			m.soundPlayer.PlayAsync(SoundLoggedIn)
		}
	}

	// Add initial join message to chat viewport
	m.addSystemMessage(session, "→", fmt.Sprintf("you joined as %s · %s", m.prefs.Username, m.now.Format("Mon Jan 2 2006")))

	return m, session.serverScreen.StartUptime()
}
