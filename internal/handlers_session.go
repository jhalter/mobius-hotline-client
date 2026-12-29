package internal

import (
	"fmt"
	"maps"
	"regexp"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

func (m *Model) handleChatMsgfunc(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	return m, m.reduceChatMessage(session, msg.(chatMsg))
}

func (m *Model) reduceChatMessage(session *ServerSession, msg chatMsg) tea.Cmd {
	if msg.chatID != 0 {
		return m.reducePrivateChatMessage(session, msg)
	}
	kind := m.addChatMessage(session, msg.text)
	if m.inBackground() {
		m.unreadWhileBlurred++
	}

	mention := kind == chatMention
	// A mention is on screen when public chat is shown in the tab shown,
	// whether or not the window has focus. A toast is drawn in the window, so
	// it only helps for a mention that isn't on screen; the bell is what
	// reaches a window in the background.
	onScreen := session == m.activeSession() && m.visibleScreen() == ScreenServerUI &&
		session.serverScreen != nil && session.serverScreen.ActiveChatID() == 0
	var cmd tea.Cmd
	if mention && !onScreen {
		speaker, _ := splitChatSpeaker(msg.text)
		text := speaker + " mentioned you"
		if session != m.activeSession() {
			text += " on " + session.tabName()
		}
		cmd = m.pushToast(toastMention, text)
	}

	if session != m.activeSession() {
		session.hasUnreadActivity = true
		session.calledFor = session.calledFor || mention
		// A mention still calls for attention from a background tab.
		if mention && m.prefs.EnableBell {
			return tea.Batch(cmd, m.ringBell())
		}
		return cmd
	}
	if m.soundPlayer != nil {
		m.soundPlayer.PlayAsync(SoundChatMsg)
	}
	// Ring for attention only when the window is in the background, or when
	// the terminal doesn't report focus at all, or for a mention off screen.
	if m.prefs.EnableBell && (!m.focusReported || m.blurred || (mention && !onScreen)) {
		return tea.Batch(cmd, m.ringBell())
	}
	return cmd
}

// chatSpeakerPattern matches the speaker prefix of a chat line, such as
// "  alice:  ".
var chatSpeakerPattern = regexp.MustCompile(`^[^:]*:`)

// splitChatSpeaker splits a chat line into its speaker's name and the
// message after the colon. A line without a speaker returns an empty name, as
// does an action: nothing marks where the name in it ends.
func splitChatSpeaker(text string) (speaker, message string) {
	if isAction(text) {
		return "", text
	}
	match := chatSpeakerPattern.FindString(text)
	return strings.TrimSpace(strings.TrimSuffix(match, ":")), strings.TrimPrefix(text, match)
}

// isAction reports whether a chat line says what a user does, as sent with
// /me. Servers write these as "*** name does something".
func isAction(text string) bool {
	return strings.HasPrefix(text, "*** ")
}

// isBroadcast reports whether a chat line is a server notice. Hotline
// servers wrap these in <<< >>>.
func isBroadcast(text string) bool {
	return strings.Contains(text, "<<<")
}

// mentions reports whether message names user as a whole word, ignoring
// case.
func mentions(message, user string) bool {
	user = strings.TrimSpace(user)
	if user == "" {
		return false
	}
	pattern := `(?i)(^|[^\pL\pN_])` + regexp.QuoteMeta(user) + `($|[^\pL\pN_])`
	matched, err := regexp.MatchString(pattern, message)
	return err == nil && matched
}

// classifyChat says how a line of chat from the server is drawn.
func (m *Model) classifyChat(text string) chatKind {
	switch speaker, message := splitChatSpeaker(text); {
	case isBroadcast(text):
		return chatBroadcast
	case speaker != "" && !strings.EqualFold(speaker, strings.TrimSpace(m.prefs.Username)) &&
		mentions(message, m.prefs.Username):
		return chatMention
	}
	return chatSpeech
}

// addChatMessage adds a line from the server's public chat and returns how
// it was classified.
func (m *Model) addChatMessage(session *ServerSession, text string) chatKind {
	kind := m.classifyChat(text)
	if session.serverScreen != nil {
		session.serverScreen.AddChatEntry(text, kind)
	}
	return kind
}

// addSystemMessage adds a muted, single-line notice such as a join or leave
// to a session's chat.
func (m *Model) addSystemMessage(session *ServerSession, icon, text string) {
	if session.serverScreen == nil {
		return
	}
	session.serverScreen.AddRoomEntry(0, icon+" "+text, chatSystem)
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

	case userInfoMsg:
		title := "User Info"
		if name := strings.TrimSpace(sessionUpdate.name); name != "" {
			title += " · " + name
		}
		content := sessionUpdate.text
		if strings.TrimSpace(content) == "" {
			content = "The server returned no user information."
		}
		return m, m.showOrDeferSessionModal(session, ModalTypeUserInfo, title, content, []string{"Close"})

	case errorMsg:
		return m, m.reduceSessionError(session, sessionUpdate)

	case searchAnswered:
		if screen := session.filesScreen; screen != nil && screen.search == sessionUpdate.panel {
			screen.search.accept(sessionUpdate)
		}

	case filesMsg:
		m.reduceFilesMessage(session, sessionUpdate)

	case fileInfoMsg:
		notice := m.reduceFileInfoMessage(session, sessionUpdate)
		return m, m.showOrDeferSessionNotice(session, notice)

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

	case panelRefusedMsg:
		return m, m.reducePanelRefused(session, sessionUpdate)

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
			if !session.awaitingUserList {
				if session == m.activeSession() && m.soundPlayer != nil {
					m.soundPlayer.PlayAsync(SoundUserJoin)
				}
				m.addSystemMessage(session, "→", newUser.Name+" joined")
			}
		}
		session.userList = newUserList
		if session.serverScreen != nil {
			session.serverScreen.SetUserList(newUserList)
		}
		if updated {
			m.reconcileChatsUserChanged(session, newUser)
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
			}
			m.addSystemMessage(session, "←", leavingUsername+" left")
		}
		session.userList = newUserList
		if session.serverScreen != nil {
			session.serverScreen.SetUserList(newUserList)
		}
		m.reconcileChatsUserLeft(session, sessionUpdate.userID)

	case userAccessMsg:
		session.userAccess = sessionUpdate.access
		m.logger.Debug("Permissions", "bits", fmt.Sprintf("%b", session.userAccess))
		if session.serverScreen != nil {
			session.serverScreen.SetUserAccess(session.userAccess)
		}
		if session.messageBoardScreen != nil {
			session.messageBoardScreen.SetUserAccess(session.userAccess)
		}
		if session.newsScreen != nil {
			session.newsScreen.SetUserAccess(session.userAccess)
		}

	case outboxSentMsg:
		return m, m.handleOutboxSent(session, sessionUpdate)

	case serverDisconnectMsg:
		session.disconnectMessage = sessionUpdate.text

	case keepaliveCheckMsg:
		return m, m.handleKeepaliveCheck(session, sessionUpdate)

	case reconnectDueMsg:
		return m, m.handleReconnectDue(session, sessionUpdate)

	case submissionAnsweredMsg:
		return m, m.reduceSubmissionAnswered(session, sessionUpdate)

	case chatSendResultMsg:
		if sessionUpdate.err != nil && session.serverScreen != nil {
			session.serverScreen.restoreFailedChat(sessionUpdate.chatID, sessionUpdate.text, sessionUpdate.err.Error())
		}

	case chatCreatedMsg:
		return m, m.reduceChatCreated(session, sessionUpdate)

	case chatJoinedMsg:
		return m, m.reduceChatJoined(session, sessionUpdate)

	case chatRequestFailedMsg:
		m.reduceChatRequestFailed(session, sessionUpdate)

	case chatInviteMsg:
		return m, m.reduceChatInvite(session, sessionUpdate)

	case chatMemberChangedMsg:
		m.reduceChatMemberChanged(session, sessionUpdate)

	case chatMemberLeftMsg:
		m.reduceChatMemberLeft(session, sessionUpdate)

	case chatSubjectMsg:
		m.reduceChatSubject(session, sessionUpdate)

	case bannerReplyMsg:
		return m, m.reduceBannerReply(session, sessionUpdate)

	case bannerLinkMsg:
		if session.serverScreen != nil {
			session.serverScreen.SetBannerLink(sessionUpdate.url)
		}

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

	case quickviewLoadedMsg:
		return m, m.reduceQuickviewLoaded(session, sessionUpdate)

	case quickviewRequestFailedMsg:
		m.reduceQuickviewRequestFailed(session, sessionUpdate)

	case quickviewFrameMsg:
		if session.quickviewScreen == nil {
			return m, nil
		}
		return m, session.quickviewScreen.Advance(session.ID, sessionUpdate.seq, m.quickviewOnScreen(session))

	case downloadInfoMsg:
		return m, m.reduceDownloadInfo(session, sessionUpdate)

	case folderDownloadReplyMsg:
		return m.handleFolderDownloadReplyForSession(session, sessionUpdate)

	case uploadReplyMsg:
		return m.handleUploadReplyForSession(session, sessionUpdate)

	case transferRejectedMsg:
		return m, m.reduceTransferRejected(session, sessionUpdate)

	case agreementOverdueMsg:
		return m, m.handleAgreementOverdue(session, sessionUpdate)

	case agreeRefusedMsg:
		// The error says why. A server that has already let us in takes
		// requests all the same, and any other closes the connection.
		return m, m.releaseOutbox(session)

	case agreementMsg:
		session.agreementSeen = true
		if sessionUpdate.none {
			if session.legacyLogin {
				return m, nil // it does not know TranAgreed
			}
			return m, m.sendRequest(session, "accept server agreement", m.agreedTransaction(session))
		}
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
		released := m.releaseOutbox(session)
		return m, tea.Batch(released, m.reduceAgreed(session))
	}

	return m, nil
}

// reduceAgreed closes a session's agreement once the server has let us in.
func (m *Model) reduceAgreed(session *ServerSession) tea.Cmd {
	m.clearPendingAgreement(session)
	resumed := session.connection > 0 // with whatever was open
	if m.isAgreementModalForSession(session.ID) {
		if cmd := m.advanceAgreementModal(); cmd != nil {
			return cmd
		}
	}
	// An acknowledgement for a queued agreement can arrive before the
	// agreement currently on screen. Do not let that background response
	// dismiss the unresolved modal.
	if session == m.activeSession() && !m.isShowingAgreementModal() && !resumed {
		m.showActiveSessionBeneath()
	}
	if !m.isShowingAgreementModal() {
		return m.showNextDeferredModal()
	}
	return nil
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
	session.awaitingUserList = false

	// Update server screen if it exists
	if session.serverScreen != nil {
		session.serverScreen.SetUserList(msg.users)
	}
}

func (m *Model) handleErrorMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	errorMessage := msg.(errorMsg)
	if errorMessage.err != nil {
		m.logger.Error("Received error message", "text", errorMessage.text, "err", errorMessage.err)
	} else {
		m.logger.Error("Received error message", "text", errorMessage.text)
	}
	if m.soundPlayer != nil {
		m.soundPlayer.PlayAsync(SoundError)
	}
	if m.isShowingAgreementModal() {
		// Preserve the agreement form's current lifecycle. In particular, an
		// unrelated error must not make an in-flight submission look retryable.
		m.modalScreen.setAgreementNotice(errorMessage.text)
		return m, nil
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
	return m.showOrDeferSessionModal(session, ModalTypeError, "✖ Error", errorMessage.text, []string{"Close"})
}

func (m *Model) handleServerMsgMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	return m, m.reducePrivateMessage(session, msg.(serverMsgMsg))
}

// displayedName is the name to show for a user, who may have none.
func displayedName(name string) string {
	if name = singleLineText(name); name != "" {
		return name
	}
	return "someone"
}

// sender is the name to show for who a message is from.
func (msg serverMsgMsg) sender() string {
	if fromServer(msg.from, msg.userID) {
		return "the server"
	}
	return displayedName(msg.from)
}

// fromServer reports whether a message names no user: the server itself sent
// it, or it hides who did.
func fromServer(name string, userID hotline.ClientID) bool {
	return name == "" && userID == 0
}

// logPrivateMessage records a private message, sent or received, in the
// session's chat: the dialog that shows one is gone once it is closed.
func (m *Model) logPrivateMessage(session *ServerSession, who, text string) {
	if session.serverScreen != nil {
		session.serverScreen.AddChatEntry("✉ "+who+": "+text, chatPrivate)
	}
}

// reducePrivateMessageRefused reports that a user takes no private messages.
// The server accepts the request itself all the same, so the messages sent to
// them are no longer waiting for an answer.
func (m *Model) reducePrivateMessageRefused(session *ServerSession, serverMessage serverMsgMsg) tea.Cmd {
	// An invitation to a private chat is refused in the same way, and only
	// the text tells the two apart.
	text := strings.ToLower(serverMessage.text)
	invitation := strings.Contains(text, "private chat") && !strings.Contains(text, "private message")
	refused := false
	if !invitation {
		maps.DeleteFunc(session.submissions, func(_ uint32, sub submission) bool {
			forUser := sub.message && sub.to == serverMessage.userID
			refused = refused || forUser
			return forUser
		})
	}
	if refused {
		m.addSystemMessage(session, "✖", "message to "+displayedName(serverMessage.from)+" not sent")
	}
	return m.reduceSessionError(session, errorMsg{text: serverMessage.text})
}

func (m *Model) reducePrivateMessage(session *ServerSession, serverMessage serverMsgMsg) tea.Cmd {
	if serverMessage.refused {
		return m.reducePrivateMessageRefused(session, serverMessage)
	}
	sender := serverMessage.sender()
	if serverMessage.broadcast {
		sender += " to everyone"
	}
	m.logPrivateMessage(session, sender, serverMessage.text)

	// Add to private message stack
	pm := PrivateMessage{
		From:   serverMessage.from,
		UserID: serverMessage.userID,
		Text:   serverMessage.text,
		Time:   serverMessage.time,

		Broadcast: serverMessage.broadcast,

		connection: session.connection,
	}
	session.privateMessages = append(session.privateMessages, pm)
	if session != m.activeSession() {
		session.hasUnreadActivity = true
		session.calledFor = true
		if m.isShowingPrivateMessageModalForSession(session.ID) {
			return m.showPrivateMessageModal(session)
		}
		return nil
	}
	if m.soundPlayer != nil {
		m.soundPlayer.PlayAsync(SoundServerMsg)
	}
	if m.busy() {
		return tea.Batch(m.showPrivateMessageModal(session),
			m.pushToast(toastMention, "Message from "+serverMessage.sender()))
	}
	return m.showPrivateMessageModal(session)
}

func (m *Model) handleAgreementMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	agreementMessage := msg.(agreementMsg)
	if agreementMessage.none {
		return m, nil
	}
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
	session.legacyLogin = serverConnected.legacyLogin
	session.serverVersion = serverConnected.serverVersion
	session.holdUntilAgreed = !session.legacyLogin
	session.awaitingUserList = session.legacyLogin
	if session.legacyLogin {
		// It never says what we may do. It refuses what we may not.
		for i := range session.userAccess {
			session.userAccess[i] = 0xff
		}
	}
	isActive := session == m.activeSession()

	if isActive && session.connection == 0 && !session.background {
		m.retireConnectionLoadingScreen() // the user waited for this server
	}

	if session.connection > 0 {
		// It has its screens already, and the user may be busy in one.
		session.serverScreen.SetConnection(stateConnected)
		if isActive && m.soundPlayer != nil {
			m.soundPlayer.PlayAsync(SoundLoggedIn)
		}
		session.serverScreen.SetUserAccess(session.userAccess)
		return m, m.introduceToLegacyServer(session)
	}

	session.serverName = session.DisplayName

	// Create and initialize ServerScreen for this session
	session.serverScreen = NewServerScreen(m)
	session.serverScreen.SetServerName(session.DisplayName)
	session.serverScreen.SetSize(m.width, m.sessionScreenHeight())
	session.serverScreen.SetUserAccess(session.userAccess)
	session.serverScreen.FocusChatInput()

	if isActive {
		if session.background {
			m.showActiveSessionBeneath()
		} else {
			dialog := m.CurrentScreen() == ScreenModal
			m.NavigateTo(ScreenServerUI)
			if dialog {
				m.PushScreen(ScreenModal) // it still has to be answered
			}
		}
		if m.soundPlayer != nil {
			m.soundPlayer.PlayAsync(SoundLoggedIn)
		}
	}

	return m, m.introduceToLegacyServer(session)
}

// addJoinedMessage says in the chat that the server has let us in.
func (m *Model) addJoinedMessage(session *ServerSession) {
	verb := "joined"
	if session.connection > 0 {
		verb = "rejoined"
	}
	m.addSystemMessage(session, "→", fmt.Sprintf("you %s as %s · %s", verb, m.prefs.Username, m.now.Format("Mon Jan 2 2006")))
}

// introduceToLegacyServer gives a server that uses the 1.2.3 login flow our
// name, icon and options, as the 1.9 client does. We are in at the login
// there; TranAgreed gives them to others, and gets us in.
func (m *Model) introduceToLegacyServer(session *ServerSession) tea.Cmd {
	if !session.legacyLogin {
		return nil
	}
	m.addJoinedMessage(session)
	return m.sendUserOptions(session)
}
