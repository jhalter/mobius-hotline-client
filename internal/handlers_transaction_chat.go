package internal

import (
	"context"

	"github.com/jhalter/mobius/hotline"
)

// Transaction callbacks for private chat. Like the other callbacks, they
// parse the transaction and send a message for Update to reduce; they never
// touch session or screen state.

// transactionChatID reads a transaction's chat ID. A missing or all-zero ID
// is the public chat (Frogblast sends zeros for it); ok is false when the
// field holds something that isn't a chat ID at all.
func transactionChatID(t *hotline.Transaction) (id hotline.ChatID, ok bool) {
	field := t.GetField(hotline.FieldChatID)
	if field == nil || field.Data == nil {
		return id, true
	}
	return hotline.ChatIDFromBytes(field.Data)
}

// privateChatID reads the chat ID a private-chat transaction must carry. ok
// is false when it is missing, malformed or the public chat's zero ID.
func privateChatID(t *hotline.Transaction) (hotline.ChatID, bool) {
	id, ok := transactionChatID(t)
	if !ok || id == (hotline.ChatID{}) {
		return hotline.ChatID{}, false
	}
	return id, true
}

// chatSubjectText makes a chat subject from the server safe to show on one
// line.
func chatSubjectText(b []byte) string {
	return singleLineText(hotlineText(b))
}

// HandleInviteNewChat reads the server's reply to our invitation to a new
// private chat.
func (m *Model) HandleInviteNewChat(ctx context.Context, c *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
	sessionID := getSessionIDFromContext(ctx)
	if m.checkTransactionError(ctx, t) {
		m.send(SessionMsg{SessionID: sessionID, Msg: chatRequestFailedMsg{txID: t.ID}})
		return nil, nil
	}
	chatID, ok := privateChatID(t)
	if !ok {
		m.logger.Debug("Dropped new chat reply without a chat ID")
		m.send(SessionMsg{SessionID: sessionID, Msg: chatRequestFailedMsg{txID: t.ID}})
		return nil, nil
	}
	self := parseNotifiedUser(t)
	self.Name = singleLineText(self.Name)
	m.send(SessionMsg{SessionID: sessionID, Msg: chatCreatedMsg{txID: t.ID, chatID: chatID, self: self}})
	return nil, nil
}

// HandleInviteToChat handles both an invitation from another user and the
// server's reply to our own invitation into an existing chat, which share
// a transaction type.
func (m *Model) HandleInviteToChat(ctx context.Context, c *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
	if t.IsReply == 1 {
		m.checkTransactionError(ctx, t)
		return nil, nil
	}
	chatID, ok := privateChatID(t)
	if !ok {
		m.logger.Debug("Dropped chat invitation without a chat ID")
		return nil, nil
	}
	invite := chatInviteMsg{
		chatID:   chatID,
		fromName: singleLineText(hotlineText(t.GetField(hotline.FieldUserName).Data)),
	}
	if field := t.GetField(hotline.FieldUserID); field != nil {
		copy(invite.fromID[:], field.Data)
	}
	m.send(SessionMsg{SessionID: getSessionIDFromContext(ctx), Msg: invite})
	return nil, nil
}

// HandleJoinChat reads the server's reply to joining a private chat: its
// subject and members.
func (m *Model) HandleJoinChat(ctx context.Context, c *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
	sessionID := getSessionIDFromContext(ctx)
	if m.checkTransactionError(ctx, t) {
		m.send(SessionMsg{SessionID: sessionID, Msg: chatRequestFailedMsg{txID: t.ID}})
		return nil, nil
	}
	members, err := parseUsersWithInfo(t.Fields)
	if err != nil {
		m.send(SessionMsg{SessionID: sessionID, Msg: chatRequestFailedMsg{txID: t.ID}})
		return nil, err
	}
	for i := range members {
		members[i].Name = singleLineText(members[i].Name)
	}
	m.send(SessionMsg{SessionID: sessionID, Msg: chatJoinedMsg{
		txID:    t.ID,
		subject: chatSubjectText(t.GetField(hotline.FieldChatSubject).Data),
		members: members,
	}})
	return nil, nil
}

// HandleNotifyChatChangeUser reads a notice that a user joined a private
// chat, or changed while in it.
func (m *Model) HandleNotifyChatChangeUser(ctx context.Context, c *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
	chatID, ok := privateChatID(t)
	if !ok {
		return nil, nil
	}
	user := parseNotifiedUser(t)
	user.Name = singleLineText(user.Name)
	m.send(SessionMsg{SessionID: getSessionIDFromContext(ctx), Msg: chatMemberChangedMsg{chatID: chatID, user: user}})
	return nil, nil
}

// HandleNotifyChatDeleteUser reads a notice that a user left a private chat.
// It is not the public user list's departure notice.
func (m *Model) HandleNotifyChatDeleteUser(ctx context.Context, c *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
	chatID, ok := privateChatID(t)
	if !ok {
		return nil, nil
	}
	left := chatMemberLeftMsg{chatID: chatID}
	if field := t.GetField(hotline.FieldUserID); field != nil {
		copy(left.userID[:], field.Data)
	}
	m.send(SessionMsg{SessionID: getSessionIDFromContext(ctx), Msg: left})
	return nil, nil
}

// HandleNotifyChatSubject reads a private chat's new subject.
func (m *Model) HandleNotifyChatSubject(ctx context.Context, c *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
	chatID, ok := privateChatID(t)
	if !ok {
		return nil, nil
	}
	m.send(SessionMsg{SessionID: getSessionIDFromContext(ctx), Msg: chatSubjectMsg{
		chatID:  chatID,
		subject: chatSubjectText(t.GetField(hotline.FieldChatSubject).Data),
	}})
	return nil, nil
}
