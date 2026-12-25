package internal

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
)

// Private chat: the user's actions and the reduction of the server's
// replies and notices. The transaction callbacks are in
// handlers_transaction_chat.go, the rooms in screen_server_rooms.go.

func (m *Model) registerPrivateChatActionHandlers() {
	m.registerScreenActionHandler(ScreenServerUI, ServerStartPrivateChatMsg{}, m.handleServerStartPrivateChatAction)
	m.registerScreenActionHandler(ScreenServerUI, ServerLeavePrivateChatMsg{}, m.handleServerLeavePrivateChatAction)
	m.registerScreenActionHandler(ScreenServerUI, ServerOpenChatInviteMsg{}, m.handleServerOpenChatInviteAction)
	m.registerScreenActionHandler(ScreenServerUI, ServerOpenChatSubjectMsg{}, m.handleServerOpenChatSubjectAction)

	m.registerScreenActionHandler(ScreenChatInvite, ChatInviteSelectedMsg{}, m.handleChatInviteSelectedAction)
	m.registerScreenActionHandler(ScreenChatInvite, ChatInviteCancelledMsg{}, m.handleChatPanelCancelledAction)
	m.registerScreenActionHandler(ScreenChatSubject, ChatSubjectSetMsg{}, m.handleChatSubjectSetAction)
	m.registerScreenActionHandler(ScreenChatSubject, ChatSubjectCancelledMsg{}, m.handleChatPanelCancelledAction)
}

// handleServerStartPrivateChatAction asks the server for a new private chat
// with a user. The reply, chatCreatedMsg, opens its room.
func (m *Model) handleServerStartPrivateChatAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	start := msg.(ServerStartPrivateChatMsg)
	session := m.activeSession()
	if session == nil || !session.userAccess.IsSet(hotline.AccessOpenChat) {
		return m, nil
	}
	t := hotline.NewTransaction(hotline.TranInviteNewChat,
		hotline.NewField(hotline.FieldUserID, start.TargetUserID.Bytes()),
	)
	if session.pendingChatInvites == nil {
		session.pendingChatInvites = make(map[uint32]string)
	}
	t.ID = session.newRequestID()
	session.pendingChatInvites[t.ID] = userName(session.userList, start.TargetUserID)
	return m, m.sendRequest(session, "start private chat", t)
}

// userName returns the name of the user with the given ID, or "".
func userName(users []hotline.User, id hotline.ClientID) string {
	for _, u := range users {
		if u.ID == id {
			return u.Name
		}
	}
	return ""
}

func (m *Model) handleServerLeavePrivateChatAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	leave := msg.(ServerLeavePrivateChatMsg)
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	chat := session.findPrivateChat(leave.ChatID)
	if chat == nil {
		return m, nil
	}
	label := ansi.Truncate(session.roomLabel(chat), maxRoomLabelWidth, "…")
	m.modalScreen = NewModalScreen(ModalTypeLeaveChat, "Leave "+label+"?",
		"You can only come back if someone in the chat invites you again.", []string{"Cancel", "Leave"}, m)
	m.modalScreen.bindSession(session.ID)
	m.modalScreen.bindChat(chat.id)
	m.PushScreen(ScreenModal)
	return m, m.modalScreen.Init()
}

// leavePrivateChat leaves a chat and takes its room away.
func (m *Model) leavePrivateChat(session *ServerSession, id hotline.ChatID) tea.Cmd {
	if session == nil {
		return nil
	}
	if !session.removePrivateChat(id) {
		// It ended while the dialog was open.
		if session.serverScreen != nil {
			session.serverScreen.CloseEndedRoom(id)
		}
		return nil
	}
	if session.serverScreen != nil {
		session.serverScreen.RemoveRoom(id)
	}
	t := hotline.NewTransaction(hotline.TranLeaveChat,
		hotline.NewField(hotline.FieldChatID, id.Bytes()),
	)
	return m.sendRequest(session, "leave private chat", t)
}

func (m *Model) handleServerOpenChatInviteAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	open := msg.(ServerOpenChatInviteMsg)
	session := m.activeSession()
	if session == nil || !session.userAccess.IsSet(hotline.AccessOpenChat) {
		return m, nil
	}
	chat := session.findPrivateChat(open.ChatID)
	if chat == nil {
		return m, nil
	}
	var candidates []hotline.User
	for _, u := range session.userList {
		if chat.memberIndex(u.ID) < 0 && !session.isSelf(u) {
			candidates = append(candidates, u)
		}
	}
	session.chatInviteScreen = NewChatInviteScreen(chat.id, session.roomLabel(chat), candidates, m)
	m.PushScreen(ScreenChatInvite)
	return m, nil
}

func (m *Model) handleChatInviteSelectedAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	selected := msg.(ChatInviteSelectedMsg)
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	m.PopScreen()
	if session.findPrivateChat(selected.ChatID) == nil {
		return m, nil
	}
	t := hotline.NewTransaction(hotline.TranInviteToChat,
		hotline.NewField(hotline.FieldUserID, selected.UserID.Bytes()),
		hotline.NewField(hotline.FieldChatID, selected.ChatID.Bytes()),
	)
	m.addRoomSystemMessage(session, selected.ChatID, "✉", "you invited "+selected.Name)
	return m, m.sendRequest(session, "invite to private chat", t)
}

func (m *Model) handleServerOpenChatSubjectAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	open := msg.(ServerOpenChatSubjectMsg)
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	chat := session.findPrivateChat(open.ChatID)
	if chat == nil {
		return m, nil
	}
	var cmd tea.Cmd
	session.chatSubjectScreen, cmd = NewChatSubjectScreen(chat.id, chat.subject, m)
	m.PushScreen(ScreenChatSubject)
	return m, cmd
}

func (m *Model) handleChatSubjectSetAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	set := msg.(ChatSubjectSetMsg)
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	m.PopScreen()
	if session.findPrivateChat(set.ChatID) == nil {
		return m, nil
	}
	// The server tells every member, us included, with a subject notice.
	t := hotline.NewTransaction(hotline.TranSetChatSubject,
		hotline.NewField(hotline.FieldChatID, set.ChatID.Bytes()),
		hotline.NewField(hotline.FieldChatSubject, session.encoding.encode(set.Subject)),
	)
	return m, m.sendRequest(session, "set private chat subject", t)
}

func (m *Model) handleChatPanelCancelledAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, m.showNextDeferredModal()
}

// addRoomSystemMessage adds a muted notice to a private chat's room.
func (m *Model) addRoomSystemMessage(session *ServerSession, id hotline.ChatID, icon, text string) {
	if session.serverScreen != nil {
		session.serverScreen.AddRoomEntry(id, icon+" "+text, chatSystem)
	}
}

// syncRoom shows a private chat's current members and name in its room.
func (m *Model) syncRoom(session *ServerSession, chat *privateChat) {
	if session.serverScreen == nil {
		return
	}
	session.serverScreen.SetRoomLabel(chat.id, session.roomLabel(chat))
	session.serverScreen.SetRoomMembers(chat.id, slices.Clone(chat.members))
}

// openPrivateChat records a chat we are now in and shows its room.
func (m *Model) openPrivateChat(session *ServerSession, chat *privateChat) {
	if existing := session.findPrivateChat(chat.id); existing != nil {
		existing.subject = chat.subject
		existing.members = chat.members
		chat = existing
	} else {
		session.privateChats = append(session.privateChats, chat)
	}
	if session.serverScreen != nil {
		session.serverScreen.AddPrivateRoom(chat.id, session.roomLabel(chat), slices.Clone(chat.members))
		session.serverScreen.SwitchToRoom(chat.id)
		session.serverScreen.FocusChatInput()
	}
}

func (m *Model) reduceChatCreated(session *ServerSession, msg chatCreatedMsg) tea.Cmd {
	name, ok := session.pendingChatInvites[msg.txID]
	delete(session.pendingChatInvites, msg.txID)
	if !ok {
		return nil
	}
	if msg.self.ID != 0 {
		session.selfID, session.selfIDKnown = msg.self.ID, true
	}
	if session.findPrivateChat(msg.chatID) == nil && len(session.privateChats) >= maxPrivateChats {
		// The server made the chat with us in it; don't stay.
		t := hotline.NewTransaction(hotline.TranLeaveChat, hotline.NewField(hotline.FieldChatID, msg.chatID.Bytes()))
		return tea.Batch(m.sendRequest(session, "leave private chat", t),
			m.pushToast(toastError, "Too many private chats open"))
	}
	m.openPrivateChat(session, &privateChat{id: msg.chatID, members: []hotline.User{msg.self}})
	if name == "" {
		name = "them"
	}
	m.addRoomSystemMessage(session, msg.chatID, "✉", "you invited "+name+" to a private chat")
	return nil
}

func (m *Model) reduceChatJoined(session *ServerSession, msg chatJoinedMsg) tea.Cmd {
	id, ok := session.pendingChatJoins[msg.txID]
	delete(session.pendingChatJoins, msg.txID)
	if !ok {
		return nil
	}
	if session.findPrivateChat(id) == nil && len(session.privateChats) >= maxPrivateChats {
		t := hotline.NewTransaction(hotline.TranLeaveChat, hotline.NewField(hotline.FieldChatID, id.Bytes()))
		return m.sendRequest(session, "leave private chat", t)
	}
	m.openPrivateChat(session, &privateChat{id: id, subject: msg.subject, members: msg.members})
	m.addRoomSystemMessage(session, id, "→", "you joined the chat")
	if msg.subject != "" {
		m.addRoomSystemMessage(session, id, "✎", "subject: "+msg.subject)
	}
	return nil
}

func (m *Model) reduceChatRequestFailed(session *ServerSession, msg chatRequestFailedMsg) {
	delete(session.pendingChatInvites, msg.txID)
	delete(session.pendingChatJoins, msg.txID)
}

// reduceChatInvite queues an invitation for the user, or declines it
// without asking when the user refuses private chats or has too many.
func (m *Model) reduceChatInvite(session *ServerSession, msg chatInviteMsg) tea.Cmd {
	invite := chatInvite{chatID: msg.chatID, fromName: msg.fromName, fromID: msg.fromID}
	if session.findPrivateChat(msg.chatID) != nil || session.hasChatInvite(msg.chatID) {
		return nil
	}
	if m.prefs.RefusePrivateChat || len(session.privateChats) >= maxPrivateChats ||
		len(session.chatInvites) >= maxPendingChatInvite {
		m.logger.Info("Declined private chat invitation", "from", msg.fromName, "refused", m.prefs.RefusePrivateChat)
		return m.declineChatInvite(session, invite)
	}
	session.chatInvites = append(session.chatInvites, invite)

	from := msg.fromName
	if from == "" {
		from = "Someone"
	}
	if session != m.activeSession() {
		session.hasUnreadActivity = true
		session.calledFor = true
		if m.isShowingChatInviteModalForSession(session.ID) {
			return m.showChatInviteModal(session)
		}
		cmd := m.pushToast(toastMention, from+" invited you to a private chat on "+session.tabName())
		if m.prefs.EnableBell {
			cmd = tea.Batch(cmd, m.ringBell())
		}
		return cmd
	}
	if m.soundPlayer != nil {
		m.soundPlayer.PlayAsync(SoundServerMsg)
	}
	cmd := m.showChatInviteModal(session)
	if m.busy() {
		cmd = m.pushToast(toastMention, from+" invited you to a private chat")
	}
	if m.prefs.EnableBell && (!m.focusReported || m.blurred) {
		cmd = tea.Batch(cmd, m.ringBell())
	}
	return cmd
}

// joinPrivateChat accepts an invitation. The reply, chatJoinedMsg, opens
// the chat's room.
func (m *Model) joinPrivateChat(session *ServerSession, invite chatInvite) tea.Cmd {
	t := hotline.NewTransaction(hotline.TranJoinChat,
		hotline.NewField(hotline.FieldChatID, invite.chatID.Bytes()),
	)
	if session.pendingChatJoins == nil {
		session.pendingChatJoins = make(map[uint32]hotline.ChatID)
	}
	t.ID = session.newRequestID()
	session.pendingChatJoins[t.ID] = invite.chatID
	return m.sendRequest(session, "join private chat", t)
}

// declineChatInvite tells the server we won't join; it tells the chat.
func (m *Model) declineChatInvite(session *ServerSession, invite chatInvite) tea.Cmd {
	t := hotline.NewTransaction(hotline.TranRejectChatInvite,
		hotline.NewField(hotline.FieldChatID, invite.chatID.Bytes()),
	)
	return m.sendRequest(session, "decline private chat invitation", t)
}

// chatInviteModalContent describes the oldest waiting invitation.
func chatInviteModalContent(session *ServerSession) (title, content string) {
	invite := session.chatInvites[0]
	from := invite.fromName
	if from == "" {
		from = "Someone"
	}
	title = "Private Chat Invitation"
	if n := len(session.chatInvites); n > 1 {
		title += fmt.Sprintf(" (1 of %d)", n)
	}
	return title, from + " invites you to a private chat."
}

func (m *Model) isShowingChatInviteModalForSession(sessionID string) bool {
	return m.CurrentScreen() == ScreenModal && m.modalScreen != nil &&
		m.modalScreen.modalType == ModalTypeChatInvite && m.modalScreen.sessionID == sessionID
}

// showChatInviteModal shows the session's oldest waiting invitation, or
// updates the one on screen. While another modal is up it waits;
// showNextDeferredModal brings it back.
func (m *Model) showChatInviteModal(session *ServerSession) tea.Cmd {
	if session == nil || len(session.chatInvites) == 0 {
		return nil
	}
	if m.holdDialog() {
		return nil
	}
	replace := false
	if m.CurrentScreen() == ScreenModal {
		if !m.isShowingChatInviteModalForSession(session.ID) {
			return nil
		}
		replace = true
	}
	title, content := chatInviteModalContent(session)
	m.modalScreen = NewModalScreen(ModalTypeChatInvite, title, content, []string{"Decline", "Join"}, m)
	m.modalScreen.bindSession(session.ID)
	m.modalScreen.bindChat(session.chatInvites[0].chatID)
	if !replace {
		m.PushScreen(ScreenModal)
	}
	return m.modalScreen.Init()
}

// answerChatInvite joins or declines the invitation on screen and gives up
// the modal slot.
func (m *Model) answerChatInvite(sessionID string, join bool) tea.Cmd {
	session := m.getSessionByID(sessionID)
	chatID := m.modalScreen.chatID
	m.PopScreen()
	if session == nil || len(session.chatInvites) == 0 || session.chatInvites[0].chatID != chatID {
		return m.showNextDeferredModal()
	}
	invite := session.chatInvites[0]
	session.chatInvites = session.chatInvites[1:]
	var cmd tea.Cmd
	if join {
		cmd = m.joinPrivateChat(session, invite)
	} else {
		cmd = m.declineChatInvite(session, invite)
	}
	return tea.Batch(cmd, m.showNextDeferredModal())
}

// reducePrivateChatMessage adds a line to a private chat's room and calls
// for attention when the room is out of view.
func (m *Model) reducePrivateChatMessage(session *ServerSession, msg chatMsg) tea.Cmd {
	chat := session.findPrivateChat(msg.chatID)
	if chat == nil || session.serverScreen == nil {
		m.logger.Debug("Dropped chat message for a private chat we are not in")
		return nil
	}
	kind := m.classifyChat(msg.text)
	session.serverScreen.AddRoomEntry(chat.id, msg.text, kind)
	if m.inBackground() {
		m.unreadWhileBlurred++
	}

	speaker, _ := splitChatSpeaker(msg.text)
	if speaker == "" || m.isOwnSpeaker(session, speaker) {
		return nil
	}
	// The room is on screen when it is the room shown in the server screen of
	// the tab shown, whether or not the window has focus. A toast is drawn in
	// the window, so it only helps for a room that isn't on screen; the bell
	// is what reaches a window in the background.
	onScreen := session == m.activeSession() && m.visibleScreen() == ScreenServerUI &&
		session.serverScreen.ShowsChat(chat.id)

	var cmd tea.Cmd
	if !onScreen {
		text := speaker + " in " + session.roomLabel(chat)
		if session != m.activeSession() {
			text += " on " + session.tabName()
		}
		cmd = m.pushToast(toastMention, text)
	}
	if session != m.activeSession() {
		session.hasUnreadActivity = true
		session.calledFor = true
	} else if m.soundPlayer != nil {
		m.soundPlayer.PlayAsync(SoundChatMsg)
	}
	if m.prefs.EnableBell && (!onScreen || !m.focusReported || m.blurred) {
		cmd = tea.Batch(cmd, m.ringBell())
	}
	return cmd
}

// isOwnSpeaker reports whether a chat line's speaker is us. Servers cut the
// name to 13 characters.
func (m *Model) isOwnSpeaker(session *ServerSession, speaker string) bool {
	own := strings.TrimSpace(session.loginName)
	if own == "" {
		own = strings.TrimSpace(m.prefs.Username)
	}
	if strings.EqualFold(speaker, own) {
		return true
	}
	return len(speaker) >= 13 && strings.HasPrefix(strings.ToLower(own), strings.ToLower(speaker))
}

func (m *Model) reduceChatMemberChanged(session *ServerSession, msg chatMemberChangedMsg) {
	chat := session.findPrivateChat(msg.chatID)
	if chat == nil {
		return
	}
	if i := chat.memberIndex(msg.user.ID); i >= 0 {
		if old := chat.members[i].Name; old != msg.user.Name && msg.user.Name != "" {
			m.addRoomSystemMessage(session, chat.id, "✎", fmt.Sprintf("%s is now known as %s", old, msg.user.Name))
		}
		chat.members[i] = msg.user
	} else {
		chat.members = append(chat.members, msg.user)
		m.addRoomSystemMessage(session, chat.id, "→", msg.user.Name+" joined the chat")
	}
	m.syncRoom(session, chat)
}

func (m *Model) reduceChatMemberLeft(session *ServerSession, msg chatMemberLeftMsg) {
	chat := session.findPrivateChat(msg.chatID)
	if chat == nil {
		return
	}
	m.removeChatMember(session, chat, msg.userID)
}

// removeChatMember takes a user out of a private chat, if they are in it.
func (m *Model) removeChatMember(session *ServerSession, chat *privateChat, id hotline.ClientID) {
	i := chat.memberIndex(id)
	if i < 0 {
		return
	}
	name := chat.members[i].Name
	chat.members = slices.Delete(chat.members, i, i+1)
	m.addRoomSystemMessage(session, chat.id, "←", name+" left the chat")
	m.syncRoom(session, chat)
}

// reconcileChatsUserChanged carries a user's new details from the public
// user list into the private chats they are in: some servers only notify
// a chat when someone joins it.
func (m *Model) reconcileChatsUserChanged(session *ServerSession, user hotline.User) {
	for _, chat := range session.privateChats {
		i := chat.memberIndex(user.ID)
		if i < 0 {
			continue
		}
		if old := chat.members[i].Name; old != user.Name && user.Name != "" {
			m.addRoomSystemMessage(session, chat.id, "✎", fmt.Sprintf("%s is now known as %s", old, user.Name))
		}
		chat.members[i] = user
		m.syncRoom(session, chat)
	}
}

// reconcileChatsUserLeft takes a user who left the server out of every
// private chat: some servers don't tell the chats.
func (m *Model) reconcileChatsUserLeft(session *ServerSession, id hotline.ClientID) {
	for _, chat := range session.privateChats {
		m.removeChatMember(session, chat, id)
	}
}

func (m *Model) reduceChatSubject(session *ServerSession, msg chatSubjectMsg) {
	chat := session.findPrivateChat(msg.chatID)
	if chat == nil || chat.subject == msg.subject {
		return
	}
	chat.subject = msg.subject
	if msg.subject == "" {
		m.addRoomSystemMessage(session, chat.id, "✎", "subject cleared")
	} else {
		m.addRoomSystemMessage(session, chat.id, "✎", "subject: "+msg.subject)
	}
	m.syncRoom(session, chat)
}

// userOptions encodes the user preferences servers act on for us: for now,
// whether we refuse private chat invitations.
func userOptions(prefs *Settings) []byte {
	var options hotline.UserOptions
	options.Set(hotline.UserOptRefuseChat, prefs != nil && prefs.RefusePrivateChat)
	return options.Bytes()
}

// sendUserOptions tells a server our user preferences. The transaction also
// sets our name and icon, so it sends the ones the server knows us by.
func (m *Model) sendUserOptions(session *ServerSession) tea.Cmd {
	if session == nil {
		return nil
	}
	t := hotline.NewTransaction(hotline.TranSetClientUserInfo,
		hotline.NewField(hotline.FieldUserName, session.encoding.encode(session.loginName)),
		hotline.NewField(hotline.FieldUserIconID, append([]byte(nil), session.loginIcon...)),
		hotline.NewField(hotline.FieldOptions, userOptions(m.prefs)),
	)
	return m.sendRequest(session, "update user options", t)
}
