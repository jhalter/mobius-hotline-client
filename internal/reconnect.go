package internal

import (
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

// Dropped connections. A server we were logged in to keeps its tab when the
// connection drops, with its chat, its open screens and whatever was being
// written. With the AutoReconnect setting on it keeps trying to reconnect, ever
// less often; the user can also ask for a try. A new connection is a new
// ServerSession that takes over the old one's ID, tab and screens, so nothing
// that belonged to the old connection, such as a request waiting for its
// answer, can be mistaken for the new one's.

// connectionState is what the server screen shows of its connection.
type connectionState int

const (
	stateConnected connectionState = iota
	stateDisconnected
	stateWaiting // disconnected, until the next automatic try
	stateReconnecting
)

const (
	// The first automatic try to reconnect comes firstReconnectDelay after
	// the connection drops. The delay doubles with each try after that, up to
	// maxReconnectDelay.
	firstReconnectDelay = 2 * time.Second
	maxReconnectDelay   = 10 * time.Minute
	// steadyConnection is how long a new connection must last for the delay
	// to start over, so a server that keeps dropping us isn't hammered.
	steadyConnection = time.Minute
)

// reconnectDueMsg says that a session's wait to reconnect is over.
type reconnectDueMsg struct {
	wait uint64
}

// loggedIn reports whether the session has got past the login, so its tab is
// worth keeping when the connection drops. One that has reconnected has been
// before.
func (s *ServerSession) loggedIn() bool {
	return s.serverScreen != nil && (s.connection > 0 || s.legacyLogin || !s.hasPendingAgreement)
}

// dropSession takes a session offline after its connection dropped.
func (m *Model) dropSession(session *ServerSession) tea.Cmd {
	reason := session.disconnectMessage
	session.disconnectMessage = ""

	// Dialogs that need an answer sent to the server have lost their point.
	agreementShown := m.isAgreementModalForSession(session.ID)
	inviteShown := m.isShowingChatInviteModalForSession(session.ID)
	m.clearPendingAgreement(session)
	session.chatInvites = nil

	if client := session.detach(); client != nil {
		m.connectionsToClose = append(m.connectionsToClose, client)
	}
	session.offline = true

	cmds := []tea.Cmd{m.abandonRequests(session)}
	for _, screen := range []Screen{ScreenChatInvite, ScreenChatSubject} {
		m.closeSessionScreen(session, screen)
	}
	session.chatInviteScreen, session.chatSubjectScreen = nil, nil
	m.reduceUserList(session, userListMsg{})

	name := session.tabName()
	line := "disconnected"
	if reason != "" {
		line += ": " + singleLineText(reason)
	}
	m.addSystemMessage(session, "✖", line)
	session.serverScreen.SetConnection(stateDisconnected)
	if time.Since(session.resumedAt) >= steadyConnection {
		session.reconnectTries = 0
	}
	// Even when the server gave a reason: it may only be restarting.
	cmds = append(cmds, m.reconnectLater(session))

	if agreementShown {
		cmds = append(cmds, m.advanceAgreementModal())
	} else if inviteShown {
		m.PopScreen()
	}

	if m.soundPlayer != nil {
		m.soundPlayer.PlayAsync(SoundError)
	}
	switch {
	case reason != "":
		cmds = append(cmds, m.showOrDeferGlobalModal(ModalTypeError, "Disconnected from "+name, reason, []string{"Close"}))
	case !m.showsServerScreen(session):
		cmds = append(cmds, m.pushToast(toastError, "Disconnected from "+name))
	}
	if agreementShown || inviteShown {
		cmds = append(cmds, m.showNextDeferredModal())
	}
	return tea.Batch(cmds...)
}

// showsServerScreen reports whether the user is looking at the session's
// server screen, and so at the state of its connection.
func (m *Model) showsServerScreen(session *ServerSession) bool {
	return session == m.activeSession() && m.visibleScreen() == ScreenServerUI
}

// abandonRequests settles everything that was waiting for the server.
func (m *Model) abandonRequests(session *ServerSession) tea.Cmd {
	m.failPendingTransfersForSession(session)
	// A preview's download ends with the connection too.
	if session.quickviewScreen != nil && session.quickviewScreen.loading {
		m.closeSessionScreen(session, ScreenQuickview)
		m.closeQuickview(session)
	}
	clear(session.pendingQuickviews)

	for txID := range session.panelRequests {
		_ = m.reducePanelRefused(session, panelRefusedMsg{txID: txID, unsent: true})
	}
	_ = m.reducePanelRefused(session, panelRefusedMsg{txID: session.pendingArticle.txID, unsent: true})

	// Forms keep their text, ready to send again.
	maps.DeleteFunc(session.submissions, func(_ uint32, sub submission) bool {
		if sub.form != nil {
			sub.form.setSending(false)
		}
		return !sub.message
	})
	session.pendingChatJoins, session.pendingChatInvites = nil, nil

	// What was never written says so, which puts a chat line back in the
	// input.
	var cmds []tea.Cmd
	for _, item := range session.outbox {
		cmds = append(cmds, unsentResult(item))
	}
	session.outbox = nil
	return tea.Batch(cmds...)
}

// unsentResult returns the command that reports a transaction as not sent,
// or nil if nobody is waiting to hear.
func unsentResult(item outboundTransaction) tea.Cmd {
	if item.result == nil {
		return nil
	}
	return func() tea.Msg { return item.result(hotline.ErrClosed) }
}

// closeTab removes the session and shows the tab next to it as it was left,
// or the home screen if it was the last.
func (m *Model) closeTab(session *ServerSession) tea.Cmd {
	m.clearPendingAgreement(session)
	if index := m.getSessionIndex(session.ID); index >= 0 {
		m.removeSession(index)
	}
	next := m.activeSession()
	if next == nil {
		m.NavigateTo(ScreenHome)
		return m.showNextDeferredModal()
	}
	m.screenHistory = []Screen{next.CurrentScreen()}
	return m.switchToSession(m.activeSessionIndex)
}

// reconnectAttempt returns the ID of the attempt to reconnect the session.
func (m *Model) reconnectAttempt(session *ServerSession) (id uint64, ok bool) {
	for id, attempt := range m.connectAttempts {
		if attempt.replaces == session.ID {
			return id, true
		}
	}
	return 0, false
}

// reconnect connects to a dropped session's server again because the user
// asked, unless it is already trying to.
func (m *Model) reconnect(session *ServerSession) tea.Cmd {
	cmd := m.startReconnect(session, false)
	if cmd != nil && !m.showsServerScreen(session) {
		cmd = tea.Batch(cmd, m.pushToast(toastInfo, "Reconnecting to "+session.tabName()))
	}
	return cmd
}

func (m *Model) startReconnect(session *ServerSession, automatic bool) tea.Cmd {
	if _, trying := m.reconnectAttempt(session); trying || !session.offline {
		return nil
	}
	session.reconnectWait = 0
	cmd := m.connectInBackground(sessionServer(session), session.ID)
	if id, ok := m.reconnectAttempt(session); ok {
		m.connectAttempts[id].automatic = automatic
	}
	session.serverScreen.SetConnection(stateReconnecting)
	return cmd
}

// reconnectLater waits to reconnect a dropped session, if the user wants that
// done automatically.
func (m *Model) reconnectLater(session *ServerSession) tea.Cmd {
	if !m.prefs.AutoReconnect {
		return nil
	}
	delay := reconnectDelay(session.reconnectTries)
	session.reconnectTries++
	m.lastReconnectWait++
	wait := m.lastReconnectWait
	session.reconnectWait = wait
	session.serverScreen.SetConnection(stateWaiting)
	id := session.ID
	return tea.Tick(delay, func(time.Time) tea.Msg {
		return SessionMsg{SessionID: id, Msg: reconnectDueMsg{wait: wait}}
	})
}

// reconnectDelay is how long to wait before the next automatic try, after
// some number of them.
func reconnectDelay(tries int) time.Duration {
	delay := firstReconnectDelay
	for range tries {
		if delay *= 2; delay >= maxReconnectDelay {
			return maxReconnectDelay
		}
	}
	return delay
}

// handleReconnectDue tries to reconnect, unless something else, such as
// ctrl+r, has ended the wait.
func (m *Model) handleReconnectDue(session *ServerSession, due reconnectDueMsg) tea.Cmd {
	if session.reconnectWait != due.wait {
		return nil
	}
	return m.startReconnect(session, true)
}

// stopWaitingToReconnect leaves dropped sessions to the user, once automatic
// reconnecting is turned off. A try already under way goes on.
func (m *Model) stopWaitingToReconnect() {
	for _, session := range m.sessions {
		if session.reconnectWait != 0 {
			session.reconnectWait = 0
			session.serverScreen.SetConnection(stateDisconnected)
		}
	}
}

// finishReconnect puts the new connection in the dropped session's place, or
// says why there is none and waits to try again. Automatic tries give each
// reason once, not every time.
func (m *Model) finishReconnect(result serverConnectionAttemptMsg, attempt *connectAttempt) tea.Cmd {
	m.endConnectAttempt(result.attemptID)
	index := m.getSessionIndex(attempt.replaces)
	old := m.sessions[index] // removing it would have ended the attempt
	if result.err != nil {
		m.logger.Error("Reconnecting failed", "err", result.err, "sessionID", old.ID)
		old.serverScreen.SetConnection(stateDisconnected)
		// The first paragraph says what is wrong; the rest is advice.
		reason, _, _ := strings.Cut(result.err.Error(), "\n")
		if !attempt.automatic || reason != old.reconnectProblem {
			m.addSystemMessage(old, "✖", "couldn't reconnect: "+reason)
		}
		old.reconnectProblem = reason

		// A server that refuses the login will go on refusing it.
		var refused *hotline.ReplyError
		var cmd tea.Cmd
		if !errors.As(result.err, &refused) {
			cmd = m.reconnectLater(old)
		}
		// An automatic try is worth a toast only when it was the last.
		if m.showsServerScreen(old) || attempt.automatic && old.reconnectWait != 0 {
			return cmd
		}
		return tea.Batch(cmd, m.pushToast(toastError, "Couldn't reconnect to "+old.tabName()))
	}

	session := result.session
	session.resume(old)
	m.sessions[index] = session
	m.endPrivateChats(session)

	var toast tea.Cmd
	if !m.showsServerScreen(session) {
		toast = m.pushToast(toastSuccess, "Reconnected to "+session.tabName())
	}
	// The tab's keepalive checks have been running all along.
	return tea.Batch(
		toast,
		m.loginAccepted(session, session.hlClient.LoginReply()),
		m.waitForSessionDisconnect(session.ID, session.hlClient, session.connectionCtx),
		waitForAgreement(session),
	)
}

// resume takes over what the user sees of a dropped session, and leaves
// behind what belonged to its connection.
func (s *ServerSession) resume(old *ServerSession) {
	s.connection = old.connection + 1
	s.reconnectTries = old.reconnectTries
	s.resumedAt = time.Now()
	s.serverName = old.serverName
	s.userAccess = old.userAccess // until the server says
	s.privateMessages = old.privateMessages
	s.deferredModals = old.deferredModals
	s.hasUnreadActivity, s.calledFor = old.hasUnreadActivity, old.calledFor
	s.quickviewSeq = old.quickviewSeq

	s.screenHistory = old.screenHistory
	s.serverScreen = old.serverScreen
	s.newsScreen = old.newsScreen
	if s.newsScreen != nil {
		s.newsScreen.parentRefused = false // the new connection may allow it
	}
	s.newsArticlePostScreen = old.newsArticlePostScreen
	s.newsArticleViewScreen = old.newsArticleViewScreen
	s.newsBundleFormScreen = old.newsBundleFormScreen
	s.newsCategoryFormScreen = old.newsCategoryFormScreen
	s.legacyNewsPostScreen = old.legacyNewsPostScreen
	s.accountsScreen = old.accountsScreen
	s.accountEditScreen = old.accountEditScreen
	s.filesScreen = old.filesScreen
	if s.filesScreen != nil {
		s.filesScreen.bindSearch(s)
	}
	s.messageBoardScreen = old.messageBoardScreen
	s.composeMessageScreen = old.composeMessageScreen
	s.quickviewScreen = old.quickviewScreen
}

// endPrivateChats ends the private chats, which the server closed along with
// the old connection. Their rooms stay until the user closes them.
func (m *Model) endPrivateChats(session *ServerSession) {
	if session.serverScreen.EndPrivateRooms() {
		m.addSystemMessage(session, "←", "your private chats ended when the connection dropped")
	}
}

func (m *Model) handleChatEnded(tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.pushToast(toastInfo, "This chat has ended")
}

// refuseOffline says that an action needs the server, if it does, while the
// session is offline. handled is false for an action that can go ahead.
func (m *Model) refuseOffline(session *ServerSession, msg tea.Msg) (cmd tea.Cmd, handled bool) {
	switch msg := msg.(type) {
	case ServerSendChatMsg:
		session.serverScreen.restoreFailedChat(msg.ChatID, msg.typed(), "")
	case NewsNavigateToBundleMsg:
		// Going up needs the list of the level above, so esc leaves the news
		// instead.
		if len(msg.Path) < len(session.newsScreen.GetPath()) {
			m.PopScreen()
			return nil, true
		}
	case ServerOpenNewsMsg, ServerOpenMessageBoardMsg, ServerOpenFilesMsg, ServerOpenAccountsMsg,
		ServerGetUserInfoMsg, ServerComposeMessageMsg,
		ServerStartPrivateChatMsg, ServerOpenChatInviteMsg, ServerOpenChatSubjectMsg,
		ComposeMessageSentMsg,
		FilesDownloadMsg, FilesGetInfoMsg, FilesUploadMsg, FilesNavigateMsg, FilesQuickviewMsg,
		MessageBoardPostRequestedMsg, LegacyNewsPostedMsg,
		NewsNavigateToCategoryMsg, NewsRequestArticleMsg, NewsPostArticleMsg, NewsArticlePostedMsg,
		NewsArticleViewReplyMsg, NewsCreateBundleMsg, NewsBundleCreatedMsg,
		NewsCreateCategoryMsg, NewsCategoryCreatedMsg,
		AccountEditRequestMsg, AccountNewRequestMsg, AccountsSaveMsg, AccountsDeleteMsg:
	default:
		return nil, false
	}
	return m.notConnected(session), true
}

func (m *Model) notConnected(session *ServerSession) tea.Cmd {
	if _, trying := m.reconnectAttempt(session); trying {
		return m.pushToast(toastInfo, "Not connected yet")
	}
	return m.pushToast(toastInfo, "Not connected: ctrl+r reconnects")
}

// findUserAgain returns the ID a user has now, given the name and ID they
// had on the session's connection numbered connection. A server gives users
// new IDs when they come back and may give an old one to someone else, so
// after reconnecting it goes by the name. problem says why there is no answer.
func (s *ServerSession) findUserAgain(id hotline.ClientID, name string, connection int) (found hotline.ClientID, problem string) {
	if connection == s.connection {
		return id, ""
	}
	matches := 0
	for _, user := range s.userList {
		if name != "" && user.Name == name {
			found = user.ID
			matches++
		}
	}
	switch {
	case matches == 1:
		return found, ""
	case matches > 1:
		return 0, fmt.Sprintf("More than one %s is on the server", displayedName(name))
	case len(s.userList) == 0:
		return 0, "The user list hasn't arrived yet"
	default:
		return 0, displayedName(name) + " isn't on the server now"
	}
}
