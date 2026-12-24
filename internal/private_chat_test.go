package internal

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
)

var (
	testChat      = hotline.ChatID(7)
	otherTestChat = hotline.ChatID(9)
	aliceID       = hotline.ClientID(1)
	bobID         = hotline.ClientID(2)
	selfID        = hotline.ClientID(9)
)

// newPrivateChatTestModel is a model showing a server where we, "me", may
// start private chats, with alice and bob online.
func newPrivateChatTestModel(t *testing.T) (*Model, *ServerSession, *recordingConn) {
	t.Helper()
	m, session := newServerUITestModel(t)
	conn := attachRecordingClient(m, session)
	session.loginName = "me"
	session.loginIcon = []byte{0, 1}
	session.userList = []hotline.User{
		{ID: aliceID, Name: "alice", Flags: 0},
		{ID: bobID, Name: "bob", Flags: 0},
		{ID: selfID, Name: "me", Flags: 0},
	}
	session.serverScreen.SetUserList(session.userList)
	var access hotline.AccessBitmap
	access.Set(hotline.AccessOpenChat)
	session.userAccess = access
	session.serverScreen.SetUserAccess(access)
	return m, session, conn
}

// deliverChat reduces a server message into the session, as the transaction
// callbacks' SessionMsg would be.
func deliverChat(m *Model, session *ServerSession, msg tea.Msg) tea.Cmd {
	_, cmd := m.Update(SessionMsg{SessionID: session.ID, Msg: msg})
	return cmd
}

// runQuick runs cmd and the commands of any batch it returns, side by
// side, and returns the messages they produce within a moment. Commands that
// wait, such as a toast's timer or a cursor's blink, are left behind.
func runQuick(cmd tea.Cmd) []tea.Msg {
	var out []tea.Msg
	pending := []tea.Cmd{cmd}
	for len(pending) > 0 {
		results := make(chan tea.Msg, len(pending))
		started := 0
		for _, c := range pending {
			if c != nil {
				started++
				go func() { results <- c() }()
			}
		}
		pending = nil
		deadline := time.After(100 * time.Millisecond)
	wait:
		for range started {
			select {
			case msg := <-results:
				switch msg := msg.(type) {
				case nil:
				case tea.BatchMsg:
					pending = append(pending, msg...)
				default:
					out = append(out, msg)
				}
			case <-deadline:
				break wait
			}
		}
	}
	return out
}

// runSends runs cmd's outbox writes, reducing each write's outcome.
func runSends(t *testing.T, m *Model, session *ServerSession, cmd tea.Cmd) {
	t.Helper()
	for cmd != nil {
		var next []tea.Cmd
		for _, msg := range runQuick(cmd) {
			if scoped, ok := msg.(SessionMsg); ok && scoped.SessionID == session.ID {
				if sent, ok := scoped.Msg.(outboxSentMsg); ok {
					next = append(next, m.handleOutboxSent(session, sent))
				}
			}
		}
		cmd = nil
		if len(next) > 0 {
			cmd = tea.Batch(next...)
		}
	}
}

// sentOfType returns the transactions of the given type the connection
// carried.
func sentOfType(t *testing.T, conn *recordingConn, typ hotline.TranType) []hotline.Transaction {
	t.Helper()
	var sent []hotline.Transaction
	for _, tran := range conn.transactions(t) {
		if tran.Type == typ {
			sent = append(sent, tran)
		}
	}
	return sent
}

// userWithInfo encodes a user as servers send it in a user list.
func userWithInfo(t *testing.T, u hotline.User) []byte {
	t.Helper()
	b, err := u.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// joinTestChat puts the session in testChat with alice, as joining does.
func joinTestChat(t *testing.T, m *Model, session *ServerSession) {
	t.Helper()
	txID := uint32(16909060)
	session.pendingChatJoins = map[uint32]hotline.ChatID{txID: testChat}
	_ = deliverChat(m, session, chatJoinedMsg{txID: txID, members: []hotline.User{
		{ID: aliceID, Name: "alice"},
		{ID: selfID, Name: "me"},
	}})
	if session.findPrivateChat(testChat) == nil {
		t.Fatal("join did not open the chat")
	}
}

func TestChatTransactionsAreParsedAndRoutedByChatID(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("one")
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0

	run := func(handler func(context.Context, *hotline.Client, *hotline.Transaction) ([]hotline.Transaction, error), tran *hotline.Transaction) []tea.Msg {
		t.Helper()
		collector := &messageCollector{}
		m.messageSink = collector.send
		_, _ = m.makeSessionHandler(session.ID, handler)(context.Background(), nil, tran)
		var msgs []tea.Msg
		for _, msg := range collector.all() {
			scoped, ok := msg.(SessionMsg)
			if !ok || scoped.SessionID != session.ID {
				t.Fatalf("emitted %#v, want a SessionMsg for %q", msg, session.ID)
			}
			msgs = append(msgs, scoped.Msg)
		}
		return msgs
	}
	chatLine := func(id []byte) *hotline.Transaction {
		fields := []hotline.Field{hotline.NewField(hotline.FieldData, []byte("\r  alice:  hi"))}
		if id != nil {
			fields = append(fields, hotline.NewField(hotline.FieldChatID, id))
		}
		return &hotline.Transaction{Fields: fields}
	}

	for _, test := range []struct {
		name string
		id   []byte
		want []tea.Msg
	}{
		{"public", nil, []tea.Msg{chatMsg{text: "  alice:  hi"}}},
		{"frogblast public", []byte{0, 0, 0, 0}, []tea.Msg{chatMsg{text: "  alice:  hi"}}},
		{"private", testChat.Bytes(), []tea.Msg{chatMsg{text: "  alice:  hi", chatID: testChat}}},
		{"private, in 2 bytes", []byte{0, 7}, []tea.Msg{chatMsg{text: "  alice:  hi", chatID: 7}}},
		{"malformed", []byte{0, 0, 7}, nil},
	} {
		if got := run(m.HandleClientChatMsg, chatLine(test.id)); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s chat: got %#v, want %#v", test.name, got, test.want)
		}
	}

	got := run(m.HandleNotifyChatDeleteUser, &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldChatID, testChat.Bytes()),
		hotline.NewField(hotline.FieldUserID, aliceID.Bytes()),
	}})
	if want := []tea.Msg{chatMemberLeftMsg{chatID: testChat, userID: aliceID}}; !reflect.DeepEqual(got, want) {
		t.Errorf("chat delete user: got %#v, want %#v", got, want)
	}

	invite := &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldChatID, testChat.Bytes()),
		hotline.NewField(hotline.FieldUserName, []byte("ali\nce")),
		hotline.NewField(hotline.FieldUserID, aliceID.Bytes()),
	}}
	got = run(m.HandleInviteToChat, invite)
	if want := []tea.Msg{chatInviteMsg{chatID: testChat, fromName: "ali ce", fromID: aliceID}}; !reflect.DeepEqual(got, want) {
		t.Errorf("invitation: got %#v, want %#v", got, want)
	}
	// Our own invitation's reply shares the type: it is not an invitation.
	reply := *invite
	reply.IsReply = true
	if got := run(m.HandleInviteToChat, &reply); len(got) != 0 {
		t.Errorf("invitation reply emitted %#v", got)
	}
	reply.ErrorCode = 1
	reply.Fields = []hotline.Field{hotline.NewField(hotline.FieldError, []byte("no"))}
	if got := run(m.HandleInviteToChat, &reply); len(got) != 1 || got[0] != (errorMsg{text: "no"}) {
		t.Errorf("refused invitation reply emitted %#v", got)
	}

	created := &hotline.Transaction{ID: 9, Fields: []hotline.Field{
		hotline.NewField(hotline.FieldChatID, testChat.Bytes()),
		hotline.NewField(hotline.FieldUserName, []byte("me")),
		hotline.NewField(hotline.FieldUserID, selfID.Bytes()),
		hotline.NewField(hotline.FieldUserIconID, []byte{0, 1}),
		hotline.NewField(hotline.FieldUserFlags, []byte{0, 0}),
	}}
	got = run(m.HandleInviteNewChat, created)
	if len(got) != 1 {
		t.Fatalf("new chat reply emitted %#v", got)
	}
	if c, ok := got[0].(chatCreatedMsg); !ok || c.chatID != testChat || c.self.ID != selfID || c.self.Name != "me" || c.txID != created.ID {
		t.Errorf("new chat reply = %#v", got[0])
	}
	created.Fields = created.Fields[1:] // no chat ID
	if got := run(m.HandleInviteNewChat, created); len(got) != 1 || got[0] != (chatRequestFailedMsg{txID: created.ID}) {
		t.Errorf("new chat reply without an ID emitted %#v", got)
	}

	join := &hotline.Transaction{ID: 8, Fields: []hotline.Field{
		hotline.NewField(hotline.FieldChatSubject, []byte("Macs\r\x1b[2J")),
		hotline.NewField(hotline.FieldUsernameWithInfo, userWithInfo(t, hotline.User{ID: aliceID, Icon: 1, Flags: 0, Name: "alice"})),
		hotline.NewField(hotline.FieldUsernameWithInfo, userWithInfo(t, hotline.User{ID: selfID, Icon: 1, Flags: 0, Name: "me"})),
	}}
	got = run(m.HandleJoinChat, join)
	joined, ok := got[0].(chatJoinedMsg)
	if len(got) != 1 || !ok || joined.txID != join.ID || len(joined.members) != 2 || joined.members[0].Name != "alice" {
		t.Fatalf("join reply emitted %#v", got)
	}
	if strings.ContainsAny(joined.subject, "\r\n\x1b") || !strings.HasPrefix(joined.subject, "Macs") {
		t.Errorf("join subject %q was not made safe for one line", joined.subject)
	}
	join.Fields[1].Data = join.Fields[1].Data[:9] // the name runs past the record
	if got := run(m.HandleJoinChat, join); len(got) != 1 || got[0] != (chatRequestFailedMsg{txID: join.ID}) {
		t.Errorf("truncated join reply emitted %#v", got)
	}

	got = run(m.HandleNotifyChatSubject, &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldChatID, testChat.Bytes()),
		hotline.NewField(hotline.FieldChatSubject, []byte("new\nsubject")),
	}})
	if want := []tea.Msg{chatSubjectMsg{chatID: testChat, subject: "new subject"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("subject: got %#v, want %#v", got, want)
	}

	got = run(m.HandleNotifyChatChangeUser, &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldChatID, testChat.Bytes()),
		hotline.NewField(hotline.FieldUserName, []byte("bob")),
		hotline.NewField(hotline.FieldUserID, bobID.Bytes()),
	}})
	if c, ok := got[0].(chatMemberChangedMsg); len(got) != 1 || !ok || c.chatID != testChat || c.user.Name != "bob" {
		t.Errorf("chat change user emitted %#v", got)
	}

	// Notices about the public chat's zero ID are not private chat notices.
	for _, handler := range []func(context.Context, *hotline.Client, *hotline.Transaction) ([]hotline.Transaction, error){
		m.HandleNotifyChatDeleteUser, m.HandleNotifyChatChangeUser, m.HandleNotifyChatSubject, m.HandleInviteToChat,
	} {
		if got := run(handler, &hotline.Transaction{Fields: []hotline.Field{hotline.NewField(hotline.FieldChatID, []byte{0, 0, 0, 0})}}); len(got) != 0 {
			t.Errorf("zero chat ID emitted %#v", got)
		}
	}
}

func TestLeavingAPrivateChatLeavesThePublicUserListAlone(t *testing.T) {
	m, session, _ := newPrivateChatTestModel(t)
	joinTestChat(t, m, session)

	_ = deliverChat(m, session, chatMemberLeftMsg{chatID: testChat, userID: aliceID})

	if len(session.userList) != 3 || len(session.serverScreen.userList) != 3 {
		t.Fatalf("public users = %v, want all three still online", session.userList)
	}
	for _, msg := range session.serverScreen.publicRoom().messages {
		if strings.Contains(msg, "left") {
			t.Fatalf("public chat says %q", msg)
		}
	}
	chat := session.findPrivateChat(testChat)
	if chat.memberIndex(aliceID) >= 0 {
		t.Fatal("alice is still in the chat")
	}
	room := session.serverScreen.room()
	if room.id != testChat || len(room.members) != 1 || !strings.Contains(room.messages[len(room.messages)-1], "alice left the chat") {
		t.Fatalf("room = %#v", room)
	}
}

func TestStartingAPrivateChatOpensItsRoom(t *testing.T) {
	m, session, conn := newPrivateChatTestModel(t)

	_, cmd := m.Update(ServerStartPrivateChatMsg{TargetUserID: aliceID})
	runOutbox(t, m, session, cmd)
	sent := sentOfType(t, conn, hotline.TranInviteNewChat)
	if len(sent) != 1 || !bytes.Equal(sent[0].Field(hotline.FieldUserID).Data, aliceID.Bytes()) {
		t.Fatalf("sent %#v, want one new chat invitation for alice", sent)
	}
	if session.findPrivateChat(testChat) != nil {
		t.Fatal("chat opened before the server replied")
	}

	_ = deliverChat(m, session, chatCreatedMsg{txID: sent[0].ID, chatID: testChat, self: hotline.User{ID: selfID, Name: "me"}})

	if !session.selfIDKnown || session.selfID != selfID {
		t.Fatal("our user ID was not learned from the reply")
	}
	if len(session.pendingChatInvites) != 0 {
		t.Fatal("pending invitation kept after its reply")
	}
	screen := session.serverScreen
	if screen.ActiveChatID() != testChat || screen.focusOnUserList {
		t.Fatalf("room on screen = %v, focus on users = %v", screen.ActiveChatID(), screen.focusOnUserList)
	}
	if got := screen.room().messages; len(got) != 1 || !strings.Contains(got[0], "you invited alice") {
		t.Fatalf("room messages = %q", got)
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "Members 1 in chat") {
		t.Fatal("user pane does not show the chat's members")
	}

	// A reply that answers nothing we asked opens nothing.
	_ = deliverChat(m, session, chatCreatedMsg{txID: 1542, chatID: otherTestChat})
	if session.findPrivateChat(otherTestChat) != nil {
		t.Fatal("an unrequested chat was opened")
	}
}

func TestRefusedChatRequestsDropTheirPendingEntries(t *testing.T) {
	m, session, _ := newPrivateChatTestModel(t)
	session.pendingChatInvites = map[uint32]string{1: "alice"}
	session.pendingChatJoins = map[uint32]hotline.ChatID{2: testChat}

	_ = deliverChat(m, session, chatRequestFailedMsg{txID: 1})
	_ = deliverChat(m, session, chatRequestFailedMsg{txID: 2})

	if len(session.pendingChatInvites) != 0 || len(session.pendingChatJoins) != 0 {
		t.Fatalf("pending = %v, %v", session.pendingChatInvites, session.pendingChatJoins)
	}
}

func TestStartingAChatNeedsThePermission(t *testing.T) {
	m, session, conn := newPrivateChatTestModel(t)
	session.userAccess = hotline.AccessBitmap{}
	session.serverScreen.SetUserAccess(session.userAccess)

	session.serverScreen.setFocusOnUserList(true)
	if _, cmd := session.serverScreen.handleKeys(keyPress("c")); cmd != nil {
		t.Fatal("c started a chat without the permission")
	}
	_, cmd := m.Update(ServerStartPrivateChatMsg{TargetUserID: aliceID})
	runOutbox(t, m, session, cmd)
	if sent := sentOfType(t, conn, hotline.TranInviteNewChat); len(sent) != 0 {
		t.Fatalf("sent %#v without the permission", sent)
	}
}

func TestInvitationsAreJoinedOrDeclinedFromTheModal(t *testing.T) {
	m, session, conn := newPrivateChatTestModel(t)

	_ = deliverChat(m, session, chatInviteMsg{chatID: testChat, fromName: "alice", fromID: aliceID})
	_ = deliverChat(m, session, chatInviteMsg{chatID: testChat, fromName: "alice", fromID: aliceID}) // a repeat
	_ = deliverChat(m, session, chatInviteMsg{chatID: otherTestChat, fromName: "bob", fromID: bobID})

	if len(session.chatInvites) != 2 {
		t.Fatalf("invitations = %#v, want two", session.chatInvites)
	}
	if !m.isShowingChatInviteModalForSession(session.ID) || !strings.Contains(m.modalScreen.content, "alice") ||
		!strings.Contains(m.modalScreen.title, "1 of 2") {
		t.Fatalf("modal = %v %q %q", m.CurrentScreen(), m.modalScreen.title, m.modalScreen.content)
	}

	_, cmd := m.Update(modalButtonMessage(m, ModalTypeChatInvite, "Join", session.ID))
	runOutbox(t, m, session, cmd)
	joins := sentOfType(t, conn, hotline.TranJoinChat)
	if len(joins) != 1 || !bytes.Equal(joins[0].Field(hotline.FieldChatID).Data, testChat.Bytes()) {
		t.Fatalf("sent joins %#v", joins)
	}
	if session.pendingChatJoins[joins[0].ID] != testChat {
		t.Fatal("join was not recorded as pending")
	}
	// The next invitation takes the modal.
	if !m.isShowingChatInviteModalForSession(session.ID) || !strings.Contains(m.modalScreen.content, "bob") {
		t.Fatalf("next invitation not shown: %v %q", m.CurrentScreen(), m.modalScreen.content)
	}

	// Esc declines.
	_, cmd = m.Update(modalCancelMessage(m, session.ID))
	runOutbox(t, m, session, cmd)
	rejects := sentOfType(t, conn, hotline.TranRejectChatInvite)
	if len(rejects) != 1 || !bytes.Equal(rejects[0].Field(hotline.FieldChatID).Data, otherTestChat.Bytes()) {
		t.Fatalf("sent rejections %#v", rejects)
	}
	if m.CurrentScreen() != ScreenServerUI || len(session.chatInvites) != 0 {
		t.Fatalf("screen = %v, invitations = %#v", m.CurrentScreen(), session.chatInvites)
	}

	// The join's reply opens the room with its subject.
	_ = deliverChat(m, session, chatJoinedMsg{txID: joins[0].ID, subject: "Macs", members: []hotline.User{{ID: aliceID, Name: "alice"}, {ID: selfID, Name: "me"}}})
	if session.serverScreen.ActiveChatID() != testChat || session.serverScreen.room().label != "Macs" {
		t.Fatalf("room = %#v", session.serverScreen.room())
	}
	if len(session.pendingChatJoins) != 0 {
		t.Fatal("pending join kept after its reply")
	}
}

func TestInvitationsWaitForTheirTabAndForOtherModals(t *testing.T) {
	m, session, _ := newPrivateChatTestModel(t)
	other := newTestSession("other")
	other.DisplayName = "Other"
	other.serverScreen = NewServerScreen(m)
	attachRecordingClient(m, other)
	m.sessions = append(m.sessions, other)

	// A background tab: no modal, but attention.
	cmd := deliverChat(m, other, chatInviteMsg{chatID: testChat, fromName: "zed"})
	if m.CurrentScreen() != ScreenServerUI || !other.hasUnreadActivity || len(other.chatInvites) != 1 {
		t.Fatalf("screen = %v, unread = %v, invitations = %d", m.CurrentScreen(), other.hasUnreadActivity, len(other.chatInvites))
	}
	if !strings.Contains(m.toasts[len(m.toasts)-1].text, "zed invited you to a private chat on Other") {
		t.Fatalf("toast = %q", m.toasts[len(m.toasts)-1].text)
	}
	_ = cmd

	// Another modal on screen: the invitation waits for it.
	m.modalScreen = NewModalScreen(ModalTypeError, "Error", "x", []string{"OK"}, m)
	m.PushScreen(ScreenModal)
	_ = deliverChat(m, session, chatInviteMsg{chatID: otherTestChat, fromName: "alice"})
	if m.modalScreen.modalType != ModalTypeError {
		t.Fatal("invitation replaced the modal on screen")
	}
	_, _ = m.Update(modalButtonMessage(m, ModalTypeError, "OK", ""))
	if !m.isShowingChatInviteModalForSession(session.ID) {
		t.Fatalf("waiting invitation not shown after the modal closed: %v", m.CurrentScreen())
	}

	// Switching to the other tab shows its invitation once this one is answered.
	_, _ = m.Update(modalButtonMessage(m, ModalTypeChatInvite, "Decline", session.ID))
	_ = m.switchToSession(1)
	if !m.isShowingChatInviteModalForSession(other.ID) || !strings.Contains(m.modalScreen.content, "zed") {
		t.Fatalf("background invitation not shown on its tab: %v", m.CurrentScreen())
	}
}

func TestRefusingPrivateChatsDeclinesWithoutAsking(t *testing.T) {
	m, session, conn := newPrivateChatTestModel(t)
	m.prefs.RefusePrivateChat = true

	cmd := deliverChat(m, session, chatInviteMsg{chatID: testChat, fromName: "alice"})
	runOutbox(t, m, session, cmd)

	if m.CurrentScreen() != ScreenServerUI || len(session.chatInvites) != 0 {
		t.Fatalf("screen = %v, invitations = %d", m.CurrentScreen(), len(session.chatInvites))
	}
	if rejects := sentOfType(t, conn, hotline.TranRejectChatInvite); len(rejects) != 1 {
		t.Fatalf("sent rejections %#v", rejects)
	}
}

func TestInvitationQueueIsBounded(t *testing.T) {
	m, session, conn := newPrivateChatTestModel(t)
	var cmds []tea.Cmd
	for i := range maxPendingChatInvite + 3 {
		cmds = append(cmds, deliverChat(m, session, chatInviteMsg{chatID: hotline.ChatID(1<<24 | i), fromName: "spam"}))
	}
	runOutbox(t, m, session, tea.Batch(cmds...))
	if len(session.chatInvites) != maxPendingChatInvite {
		t.Fatalf("queued %d invitations, want %d", len(session.chatInvites), maxPendingChatInvite)
	}
	if rejects := sentOfType(t, conn, hotline.TranRejectChatInvite); len(rejects) != 3 {
		t.Fatalf("declined %d past the limit, want 3", len(rejects))
	}
}

func TestPrivateChatMessagesGoToTheirRoom(t *testing.T) {
	m, session, _ := newPrivateChatTestModel(t)
	joinTestChat(t, m, session)
	screen := session.serverScreen
	screen.switchRoom(0)
	before := len(screen.publicRoom().messages)

	cmd := deliverChat(m, session, chatMsg{text: "        alice:  psst", chatID: testChat})

	if len(screen.publicRoom().messages) != before {
		t.Fatal("private line shown in the public chat")
	}
	room := screen.rooms[screen.roomIndex(testChat)]
	if got := room.messages[len(room.messages)-1]; !strings.Contains(got, "psst") || room.unread != 1 {
		t.Fatalf("room last = %q unread = %d", got, room.unread)
	}
	if !strings.Contains(m.toasts[len(m.toasts)-1].text, "alice in alice") {
		t.Fatalf("toast = %q", m.toasts[len(m.toasts)-1].text)
	}
	_ = cmd
	if !strings.Contains(ansi.Strip(m.View().Content), "alice ●1") {
		t.Fatal("room strip does not show the unread line")
	}

	// A chat we are not in gets nothing.
	_ = deliverChat(m, session, chatMsg{text: "x: y", chatID: otherTestChat})
	if len(screen.rooms) != 2 {
		t.Fatal("a line for an unknown chat made a room")
	}

	// Our own line raises no toast.
	toasts := len(m.toasts)
	_ = deliverChat(m, session, chatMsg{text: "           me:  hello", chatID: testChat})
	if len(m.toasts) != toasts {
		t.Fatal("our own line raised a toast")
	}

	// Showing the room clears its unread count.
	screen.switchRoom(screen.roomIndex(testChat))
	if screen.room().unread != 0 {
		t.Fatalf("unread = %d after showing the room", screen.room().unread)
	}
}

func TestSendingInAPrivateRoomCarriesItsChatID(t *testing.T) {
	m, session, conn := newPrivateChatTestModel(t)
	joinTestChat(t, m, session)
	screen := session.serverScreen
	screen.chatInput.SetValue("hello room")

	_, cmd := screen.handleKeys(specialKey(tea.KeyEnter))
	send := runCommandAs[ServerSendChatMsg](t, cmd)
	if send.ChatID != testChat {
		t.Fatalf("send = %#v", send)
	}
	_, cmd = m.Update(send)
	runOutbox(t, m, session, cmd)
	sent := sentOfType(t, conn, hotline.TranChatSend)
	if len(sent) != 1 || !bytes.Equal(sent[0].Field(hotline.FieldChatID).Data, testChat.Bytes()) {
		t.Fatalf("sent %#v", sent)
	}

	// Public chat sends no chat ID.
	screen.switchRoom(0)
	screen.chatInput.SetValue("hello all")
	_, cmd = screen.handleKeys(specialKey(tea.KeyEnter))
	_, cmd = m.Update(runCommandAs[ServerSendChatMsg](t, cmd))
	runOutbox(t, m, session, cmd)
	sent = sentOfType(t, conn, hotline.TranChatSend)
	if len(sent) != 2 || sent[1].Field(hotline.FieldChatID).Data != nil {
		t.Fatalf("public send = %#v", sent[1])
	}
}

func TestAFailedPrivateSendReturnsToItsRoom(t *testing.T) {
	m, session, _ := newPrivateChatTestModel(t)
	joinTestChat(t, m, session)
	screen := session.serverScreen
	screen.switchRoom(0)
	screen.chatInput.SetValue("public draft")

	_ = deliverChat(m, session, chatSendResultMsg{text: "lost", chatID: testChat, err: errors.New("broken pipe")})

	if screen.ActiveChatID() != testChat || screen.chatInput.Value() != "lost" || screen.chatError == "" {
		t.Fatalf("room = %v input = %q error = %q", screen.ActiveChatID(), screen.chatInput.Value(), screen.chatError)
	}
	screen.switchRoom(0)
	if screen.chatInput.Value() != "public draft" {
		t.Fatalf("public draft = %q", screen.chatInput.Value())
	}
}

func TestRoomsKeepTheirDraftAndPlace(t *testing.T) {
	m, session, _ := newPrivateChatTestModel(t)
	for range 60 {
		m.addChatMessage(session, "alice: filler")
	}
	joinTestChat(t, m, session)
	screen := session.serverScreen
	screen.switchRoom(0)
	screen.chatViewport.GotoTop()
	screen.chatInput.SetValue("half typed")

	_, _ = screen.handleKeys(ctrlKey('o'))
	if screen.ActiveChatID() != testChat || screen.chatInput.Value() != "" {
		t.Fatalf("ctrl+o showed %v with input %q", screen.ActiveChatID(), screen.chatInput.Value())
	}
	_, _ = screen.handleKeys(ctrlKey('o'))
	if screen.activeRoom != 0 || screen.chatInput.Value() != "half typed" || !screen.scrolledBack() {
		t.Fatalf("back in public: room %d input %q scrolled back %v", screen.activeRoom, screen.chatInput.Value(), screen.scrolledBack())
	}
}

func TestRoomStripAppearsOnlyWithPrivateChatsAndTakesClicks(t *testing.T) {
	m, session, _ := newPrivateChatTestModel(t)
	screen := session.serverScreen
	if strings.Contains(ansi.Strip(screen.View().Content), publicRoomLabel+" │") || screen.roomStripRows() != 0 {
		t.Fatal("room strip shown with only the public chat")
	}
	chatHeight := screen.chatViewport.Height()
	if screen.keys.NextRoom.Enabled() || screen.keys.LeaveRoom.Enabled() {
		t.Fatal("room keys enabled with only the public chat")
	}

	joinTestChat(t, m, session)
	if screen.roomStripRows() != 1 || screen.chatViewport.Height() != chatHeight-1 {
		t.Fatalf("strip rows %d, chat height %d (was %d)", screen.roomStripRows(), screen.chatViewport.Height(), chatHeight)
	}
	if !screen.keys.NextRoom.Enabled() || !screen.keys.LeaveRoom.Enabled() || !screen.keys.InviteToChat.Enabled() {
		t.Fatal("room keys not enabled in a private room")
	}
	if lines := strings.Split(screen.View().Content, "\n"); len(lines) != screen.height {
		t.Fatalf("view is %d rows, want %d", len(lines), screen.height)
	}

	_, regions := screen.roomStrip(screen.width)
	_, _ = screen.Update(tea.MouseClickMsg{X: regions[0].start, Y: 0, Button: tea.MouseLeft})
	if screen.activeRoom != 0 {
		t.Fatal("click on Public did not show the public chat")
	}
	_, _ = screen.Update(tea.MouseClickMsg{X: regions[1].start, Y: 0, Button: tea.MouseLeft})
	if screen.ActiveChatID() != testChat {
		t.Fatal("click on the room did not show it")
	}
	// The user pane sits below the strip: its first row is a strip row down.
	_, _ = screen.Update(tea.MouseClickMsg{X: screen.chatPaneWidth() + 2, Y: userListTop + 1 + 1, Button: tea.MouseLeft})
	if !screen.focusOnUserList || screen.selectedUserIdx != 1 {
		t.Fatalf("click on the second member: focus %v index %d", screen.focusOnUserList, screen.selectedUserIdx)
	}
}

func TestRoomKeysEmitTheirActions(t *testing.T) {
	m, session, _ := newPrivateChatTestModel(t)
	screen := session.serverScreen
	screen.setFocusOnUserList(true)
	screen.selectedUserIdx = 1
	if got := runCommandAs[ServerStartPrivateChatMsg](t, mustKey(t, screen, keyPress("c"))); got.TargetUserID != bobID {
		t.Fatalf("c = %#v", got)
	}
	if _, cmd := screen.handleKeys(keyPress("a")); cmd != nil {
		t.Fatal("a acted in the public chat")
	}

	joinTestChat(t, m, session)
	screen.setFocusOnUserList(true)
	if got := runCommandAs[ServerOpenChatInviteMsg](t, mustKey(t, screen, keyPress("a"))); got.ChatID != testChat {
		t.Fatalf("a = %#v", got)
	}
	if got := runCommandAs[ServerOpenChatSubjectMsg](t, mustKey(t, screen, keyPress("s"))); got.ChatID != testChat {
		t.Fatalf("s = %#v", got)
	}
	if got := runCommandAs[ServerLeavePrivateChatMsg](t, mustKey(t, screen, ctrlKey('x'))); got.ChatID != testChat {
		t.Fatalf("ctrl+x = %#v", got)
	}

	// In the chat input, the letters are text.
	screen.setFocusOnUserList(false)
	for _, k := range []string{"c", "a", "s"} {
		_, _ = screen.handleKeys(keyPress(k))
	}
	if screen.chatInput.Value() != "cas" {
		t.Fatalf("input = %q", screen.chatInput.Value())
	}
}

func mustKey(t *testing.T, screen *ServerScreen, key tea.KeyPressMsg) tea.Cmd {
	t.Helper()
	_, cmd := screen.handleKeys(key)
	if cmd == nil {
		t.Fatalf("%v did nothing", key)
	}
	return cmd
}

func TestLeavingAChatAsksThenLeaves(t *testing.T) {
	m, session, conn := newPrivateChatTestModel(t)
	joinTestChat(t, m, session)

	_, _ = m.Update(ServerLeavePrivateChatMsg{ChatID: testChat})
	if m.CurrentScreen() != ScreenModal || m.modalScreen.modalType != ModalTypeLeaveChat {
		t.Fatalf("screen = %v", m.CurrentScreen())
	}
	_, _ = m.Update(modalButtonMessage(m, ModalTypeLeaveChat, "Cancel", session.ID))
	if session.findPrivateChat(testChat) == nil {
		t.Fatal("cancel left the chat")
	}

	_, _ = m.Update(ServerLeavePrivateChatMsg{ChatID: testChat})
	_, cmd := m.Update(modalButtonMessage(m, ModalTypeLeaveChat, "Leave", session.ID))
	runOutbox(t, m, session, cmd)
	if session.findPrivateChat(testChat) != nil || len(session.serverScreen.rooms) != 1 || session.serverScreen.activeRoom != 0 {
		t.Fatal("chat still open after leaving")
	}
	if leaves := sentOfType(t, conn, hotline.TranLeaveChat); len(leaves) != 1 || !bytes.Equal(leaves[0].Field(hotline.FieldChatID).Data, testChat.Bytes()) {
		t.Fatalf("sent %#v", leaves)
	}
	if m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("screen = %v", m.CurrentScreen())
	}
}

func TestChatMembersFollowJoinsRenamesAndDepartures(t *testing.T) {
	m, session, _ := newPrivateChatTestModel(t)
	joinTestChat(t, m, session)
	chat := session.findPrivateChat(testChat)
	room := func() *chatRoom { return session.serverScreen.room() }
	last := func() string { return room().messages[len(room().messages)-1] }

	_ = deliverChat(m, session, chatMemberChangedMsg{chatID: testChat, user: hotline.User{ID: bobID, Name: "bob"}})
	if chat.memberIndex(bobID) < 0 || !strings.Contains(last(), "bob joined the chat") || room().label != "alice, bob" {
		t.Fatalf("after join: members %v, last %q, label %q", chat.members, last(), room().label)
	}

	// mobius only notifies a chat of joins, so renames come from the public list.
	_ = deliverChat(m, session, userChangedMsg{user: hotline.User{ID: aliceID, Name: "alicia"}})
	if chat.members[chat.memberIndex(aliceID)].Name != "alicia" || !strings.Contains(last(), "alice is now known as alicia") {
		t.Fatalf("after rename: members %v, last %q", chat.members, last())
	}

	// ... and so do departures from the server.
	_ = deliverChat(m, session, userDeletedMsg{userID: bobID})
	if chat.memberIndex(bobID) >= 0 || !strings.Contains(last(), "bob left the chat") {
		t.Fatalf("after disconnect: members %v, last %q", chat.members, last())
	}
	count := len(room().messages)
	_ = deliverChat(m, session, chatMemberLeftMsg{chatID: testChat, userID: bobID})
	if len(room().messages) != count {
		t.Fatal("a second departure notice was posted")
	}

	_ = deliverChat(m, session, chatSubjectMsg{chatID: testChat, subject: "Macs"})
	if room().label != "Macs" || !strings.Contains(last(), "subject: Macs") {
		t.Fatalf("after subject: label %q, last %q", room().label, last())
	}
	_ = deliverChat(m, session, chatSubjectMsg{chatID: testChat, subject: ""})
	if room().label != "alicia" || !strings.Contains(last(), "subject cleared") {
		t.Fatalf("after clearing: label %q, last %q", room().label, last())
	}
}

func TestInvitePickerAndSubjectFormSendTheirRequests(t *testing.T) {
	m, session, conn := newPrivateChatTestModel(t)
	joinTestChat(t, m, session)

	_, _ = m.Update(ServerOpenChatInviteMsg{ChatID: testChat})
	if m.CurrentScreen() != ScreenChatInvite {
		t.Fatalf("screen = %v", m.CurrentScreen())
	}
	var names []string
	for _, item := range session.chatInviteScreen.list.Items() {
		names = append(names, item.(chatInviteItem).user.Name)
	}
	if !reflect.DeepEqual(names, []string{"bob"}) {
		t.Fatalf("invite candidates = %v, want those not in the chat", names)
	}
	_, cmd := session.chatInviteScreen.Update(specialKey(tea.KeyEnter))
	_, cmd = m.Update(runCommandAs[ChatInviteSelectedMsg](t, cmd))
	runOutbox(t, m, session, cmd)
	invites := sentOfType(t, conn, hotline.TranInviteToChat)
	if len(invites) != 1 || !bytes.Equal(invites[0].Field(hotline.FieldUserID).Data, bobID.Bytes()) ||
		!bytes.Equal(invites[0].Field(hotline.FieldChatID).Data, testChat.Bytes()) {
		t.Fatalf("sent %#v", invites)
	}
	if m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("screen = %v after inviting", m.CurrentScreen())
	}

	_, _ = m.Update(ServerOpenChatSubjectMsg{ChatID: testChat})
	if m.CurrentScreen() != ScreenChatSubject {
		t.Fatalf("screen = %v", m.CurrentScreen())
	}
	_, cmd = m.Update(ChatSubjectSetMsg{ChatID: testChat, Subject: "Macs"})
	runOutbox(t, m, session, cmd)
	subjects := sentOfType(t, conn, hotline.TranSetChatSubject)
	if len(subjects) != 1 || string(subjects[0].Field(hotline.FieldChatSubject).Data) != "Macs" {
		t.Fatalf("sent %#v", subjects)
	}
	if m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("screen = %v after setting the subject", m.CurrentScreen())
	}
}

func TestPrivateChatActionsIgnoreStaleSources(t *testing.T) {
	m, session, conn := newPrivateChatTestModel(t)
	joinTestChat(t, m, session)
	session.messageBoardScreen = NewMessageBoardScreen("", m)
	m.PushScreen(ScreenMessageBoard)

	for _, action := range []tea.Msg{
		ServerStartPrivateChatMsg{TargetUserID: aliceID},
		ServerLeavePrivateChatMsg{ChatID: testChat},
		ServerOpenChatInviteMsg{ChatID: testChat},
		ServerOpenChatSubjectMsg{ChatID: testChat},
		ChatInviteSelectedMsg{ChatID: testChat, UserID: bobID},
		ChatSubjectSetMsg{ChatID: testChat, Subject: "x"},
	} {
		_, cmd := m.Update(action)
		runOutbox(t, m, session, cmd)
		if m.CurrentScreen() != ScreenMessageBoard {
			t.Fatalf("%T moved to %v", action, m.CurrentScreen())
		}
	}
	if sent := conn.transactions(t); len(sent) != 0 {
		t.Fatalf("stale actions sent %d transactions", len(sent))
	}
}

func TestUserOptionsCarryTheRefusal(t *testing.T) {
	if got := userOptions(&Settings{}); !bytes.Equal(got, []byte{0, 0}) {
		t.Fatalf("options = %v, want none", got)
	}
	if got := userOptions(&Settings{RefusePrivateChat: true}); !bytes.Equal(got, []byte{0, 2}) {
		t.Fatalf("options = %v, want the refuse-chat bit", got)
	}
}

func TestRefusalIsSentAtLoginOrWithTheAgreement(t *testing.T) {
	m, session, conn := newPrivateChatTestModel(t)
	m.prefs.RefusePrivateChat = true
	session.serverScreen = nil

	_, cmd := m.Update(serverConnectedMsg{sessionID: session.ID, legacyLogin: true})
	runOutbox(t, m, session, cmd)
	infos := sentOfType(t, conn, hotline.TranSetClientUserInfo)
	if len(infos) != 1 {
		t.Fatalf("sent %d user info updates, want 1", len(infos))
	}
	info := infos[0]
	if string(info.Field(hotline.FieldUserName).Data) != "me" || !bytes.Equal(info.Field(hotline.FieldUserIconID).Data, []byte{0, 1}) ||
		!bytes.Equal(info.Field(hotline.FieldOptions).Data, []byte{0, 2}) {
		t.Fatalf("user info = %#v", info.Fields)
	}

	// A 1.5+ server gets them with the agreement, and nothing before it.
	m, session, conn = newPrivateChatTestModel(t)
	m.prefs.RefusePrivateChat = true
	session.serverScreen = nil
	_, cmd = m.Update(serverConnectedMsg{sessionID: session.ID})
	runOutbox(t, m, session, cmd)
	m.enqueueAgreement(session, "rules")
	_ = m.showNextPendingAgreement()
	_, cmd = m.Update(modalButtonMessage(m, ModalTypeAgreement, "Agree", session.ID))
	runOutbox(t, m, session, cmd)
	sent := conn.transactions(t)
	if len(sent) != 1 || sent[0].Type != hotline.TranAgreed || !bytes.Equal(sent[0].Field(hotline.FieldOptions).Data, []byte{0, 2}) {
		t.Fatalf("sent %#v, want only the agreement", sent)
	}
}

func TestNoUserInfoIsSentAtLoginWithoutTheRefusal(t *testing.T) {
	m, session, conn := newPrivateChatTestModel(t)
	session.serverScreen = nil
	_, cmd := m.Update(serverConnectedMsg{sessionID: session.ID})
	runOutbox(t, m, session, cmd)
	if infos := sentOfType(t, conn, hotline.TranSetClientUserInfo); len(infos) != 0 {
		t.Fatalf("sent %#v", infos)
	}
}

func TestChangingTheRefusalTellsConnectedServers(t *testing.T) {
	m, session, conn := newPrivateChatTestModel(t)
	recordPreferenceWrites(m)
	save := func(refuse bool) {
		t.Helper()
		_, cmd := m.handleSettingsSavedMsg(SettingsSavedMsg{Username: m.prefs.Username, IconID: m.prefs.IconID, RefusePrivateChat: refuse})
		saved, ok := cmd().(preferencesSavedMsg)
		if !ok {
			t.Fatalf("save command returned %T", saved)
		}
		_, cmd = m.Update(saved)
		runSends(t, m, session, cmd)
	}

	save(true)
	if !m.prefs.RefusePrivateChat {
		t.Fatal("setting not applied")
	}
	infos := sentOfType(t, conn, hotline.TranSetClientUserInfo)
	if len(infos) != 1 || string(infos[0].Field(hotline.FieldUserName).Data) != "me" ||
		!bytes.Equal(infos[0].Field(hotline.FieldOptions).Data, []byte{0, 2}) {
		t.Fatalf("sent %#v", infos)
	}

	// Saving without changing it sends nothing more.
	save(true)
	if infos := sentOfType(t, conn, hotline.TranSetClientUserInfo); len(infos) != 1 {
		t.Fatalf("sent %d updates, want still 1", len(infos))
	}

	save(false)
	infos = sentOfType(t, conn, hotline.TranSetClientUserInfo)
	if len(infos) != 2 || !bytes.Equal(infos[1].Field(hotline.FieldOptions).Data, []byte{0, 0}) {
		t.Fatalf("sent %#v after allowing chats again", infos)
	}
}

func TestChatInvitePickerKeys(t *testing.T) {
	m, session, _ := newPrivateChatTestModel(t)
	screen := NewChatInviteScreen(testChat, "Macs", []hotline.User{{ID: aliceID, Name: "alice"}, {ID: bobID, Name: "bob"}}, m)
	if screen.Init() != nil || !strings.Contains(ansi.Strip(screen.View().Content), "Invite to Macs") {
		t.Fatal("picker did not open")
	}
	_, _ = screen.Update(tea.WindowSizeMsg{Width: 90, Height: 28})
	if screen.width != 90 || screen.height != 28 {
		t.Fatalf("size = %dx%d", screen.width, screen.height)
	}

	// Filtering owns esc and enter while typing; esc then clears the filter
	// before closing the picker.
	for _, k := range []string{"/", "b", "o"} {
		pump(t, screen, keyPress(k))
	}
	for _, msg := range pump(t, screen, specialKey(tea.KeyEnter)) {
		if _, ok := msg.(ChatInviteSelectedMsg); ok {
			t.Fatal("enter while typing a filter invited someone")
		}
	}
	if got := runCommandAs[ChatInviteSelectedMsg](t, mustUpdate(t, screen, specialKey(tea.KeyEnter))); got.UserID != bobID || got.ChatID != testChat {
		t.Fatalf("picked %#v, want bob", got)
	}
	if _, cmd := screen.Update(specialKey(tea.KeyEscape)); cmd != nil || screen.list.FilterState() != 0 {
		t.Fatalf("esc with a filter applied: state %v", screen.list.FilterState())
	}
	runCommandAs[ChatInviteCancelledMsg](t, mustUpdate(t, screen, specialKey(tea.KeyEscape)))

	// Cancelling through the model returns to the chat.
	session.chatInviteScreen = screen
	m.PushScreen(ScreenChatInvite)
	_, _ = m.Update(ChatInviteCancelledMsg{})
	if m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("screen = %v after cancelling", m.CurrentScreen())
	}

	empty := NewChatInviteScreen(testChat, "Macs", nil, m)
	if !strings.Contains(ansi.Strip(empty.View().Content), "already in this chat") {
		t.Fatal("empty picker does not say why")
	}
	if _, cmd := empty.Update(specialKey(tea.KeyEnter)); cmd != nil {
		t.Fatal("enter on an empty picker did something")
	}
	if (chatInviteItem{user: hotline.User{Name: "bob"}}).FilterValue() != "bob" {
		t.Fatal("filter value is not the name")
	}
}

// pump updates screen with msg, then feeds it the messages its commands
// produce, a few rounds deep, and returns them all.
func pump(t *testing.T, screen ScreenModel, msg tea.Msg) []tea.Msg {
	t.Helper()
	_, cmd := screen.Update(msg)
	var out []tea.Msg
	for range 3 {
		if cmd == nil {
			break
		}
		var next []tea.Cmd
		for _, produced := range runQuick(cmd) {
			out = append(out, produced)
			_, c := screen.Update(produced)
			next = append(next, c)
		}
		cmd = tea.Batch(next...)
	}
	return out
}

func mustUpdate(t *testing.T, screen ScreenModel, msg tea.Msg) tea.Cmd {
	t.Helper()
	_, cmd := screen.Update(msg)
	if cmd == nil {
		t.Fatalf("%v did nothing", msg)
	}
	return cmd
}

func TestChatSubjectFormKeys(t *testing.T) {
	m, session, _ := newPrivateChatTestModel(t)
	screen, _ := NewChatSubjectScreen(testChat, "Old", m)
	_ = screen.Init()
	_, _ = screen.Update(tea.WindowSizeMsg{Width: 90, Height: 28})
	if screen.width != 90 || !strings.Contains(ansi.Strip(screen.View().Content), "Chat Subject") {
		t.Fatal("subject form did not size or draw")
	}
	for range 3 {
		_, _ = screen.Update(specialKey(tea.KeyBackspace))
	}
	for _, r := range "  Macs " {
		_, _ = screen.Update(keyPress(string(r)))
	}
	var set ChatSubjectSetMsg
	for _, msg := range pump(t, screen, specialKey(tea.KeyEnter)) {
		if s, ok := msg.(ChatSubjectSetMsg); ok {
			set = s
		}
	}
	if set.ChatID != testChat || set.Subject != "Macs" {
		t.Fatalf("set = %#v", set)
	}

	screen, _ = NewChatSubjectScreen(testChat, "", m)
	runCommandAs[ChatSubjectCancelledMsg](t, mustUpdate(t, screen, specialKey(tea.KeyEscape)))
	session.chatSubjectScreen = screen
	m.PushScreen(ScreenChatSubject)
	_, _ = m.Update(ChatSubjectCancelledMsg{})
	if m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("screen = %v after cancelling", m.CurrentScreen())
	}
}

func TestChatPanelsFollowTheTheme(t *testing.T) {
	m, session, _ := newPrivateChatTestModel(t)
	session.chatInviteScreen = NewChatInviteScreen(testChat, "Macs", nil, m)
	session.chatSubjectScreen, _ = NewChatSubjectScreen(testChat, "", m)
	original := m.prefs.Theme
	for _, name := range []string{"Hotline", original} {
		_ = m.applyTheme(name)
	}
	if session.chatInviteScreen.View().Content == "" || session.chatSubjectScreen.View().Content == "" {
		t.Fatal("panels did not draw after restyling")
	}
	session.chatInviteScreen.restyle()
	session.chatSubjectScreen.restyle()
}

func TestPrivateChatActionsNeedTheirChat(t *testing.T) {
	m, session, conn := newPrivateChatTestModel(t)
	for _, action := range []tea.Msg{
		ServerLeavePrivateChatMsg{ChatID: testChat},
		ServerOpenChatInviteMsg{ChatID: testChat},
		ServerOpenChatSubjectMsg{ChatID: testChat},
	} {
		_, cmd := m.Update(action)
		runSends(t, m, session, cmd)
		if m.CurrentScreen() != ScreenServerUI {
			t.Fatalf("%T for a chat we are not in opened %v", action, m.CurrentScreen())
		}
	}
	// A picker or form left open after the chat is gone sends nothing.
	session.chatInviteScreen = NewChatInviteScreen(testChat, "", nil, m)
	m.PushScreen(ScreenChatInvite)
	_, cmd := m.Update(ChatInviteSelectedMsg{ChatID: testChat, UserID: bobID})
	runSends(t, m, session, cmd)
	session.chatSubjectScreen, _ = NewChatSubjectScreen(testChat, "", m)
	m.PushScreen(ScreenChatSubject)
	_, cmd = m.Update(ChatSubjectSetMsg{ChatID: testChat, Subject: "x"})
	runSends(t, m, session, cmd)
	if sent := conn.transactions(t); len(sent) != 0 || m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("sent %d, screen %v", len(sent), m.CurrentScreen())
	}
	if cmd := m.leavePrivateChat(session, testChat); cmd != nil {
		t.Fatal("left a chat we are not in")
	}

	// Without a session, nothing happens at all.
	m.sessions, m.activeSessionIndex = nil, -1
	for _, call := range []func() tea.Cmd{
		func() tea.Cmd { _, c := m.handleServerStartPrivateChatAction(ServerStartPrivateChatMsg{}); return c },
		func() tea.Cmd { _, c := m.handleServerLeavePrivateChatAction(ServerLeavePrivateChatMsg{}); return c },
		func() tea.Cmd { _, c := m.handleServerOpenChatInviteAction(ServerOpenChatInviteMsg{}); return c },
		func() tea.Cmd { _, c := m.handleServerOpenChatSubjectAction(ServerOpenChatSubjectMsg{}); return c },
		func() tea.Cmd { _, c := m.handleChatInviteSelectedAction(ChatInviteSelectedMsg{}); return c },
		func() tea.Cmd { _, c := m.handleChatSubjectSetAction(ChatSubjectSetMsg{}); return c },
	} {
		if call() != nil {
			t.Fatal("an action without a session returned a command")
		}
	}
	if m.sendUserOptions(nil) != nil {
		t.Fatal("options sent without a session")
	}
}

func TestPrivateChatLimitsHoldAgainstAFloodingServer(t *testing.T) {
	m, session, conn := newPrivateChatTestModel(t)
	for i := range maxPrivateChats {
		session.privateChats = append(session.privateChats, &privateChat{id: hotline.ChatID(2<<24 | i)})
	}
	session.pendingChatInvites = map[uint32]string{1: "alice"}
	session.pendingChatJoins = map[uint32]hotline.ChatID{2: testChat}

	var cmds []tea.Cmd
	cmds = append(cmds, deliverChat(m, session, chatCreatedMsg{txID: 1, chatID: otherTestChat}))
	cmds = append(cmds, deliverChat(m, session, chatJoinedMsg{txID: 2}))
	cmds = append(cmds, deliverChat(m, session, chatInviteMsg{chatID: hotline.ChatID(3)}))
	runSends(t, m, session, tea.Batch(cmds...))

	if len(session.privateChats) != maxPrivateChats || len(session.chatInvites) != 0 {
		t.Fatalf("chats %d, invitations %d", len(session.privateChats), len(session.chatInvites))
	}
	if leaves := sentOfType(t, conn, hotline.TranLeaveChat); len(leaves) != 2 {
		t.Fatalf("left %d chats past the limit, want 2", len(leaves))
	}
	if rejects := sentOfType(t, conn, hotline.TranRejectChatInvite); len(rejects) != 1 {
		t.Fatalf("declined %d, want 1", len(rejects))
	}
}

func TestChatNoticesForUnknownChatsAreIgnored(t *testing.T) {
	m, session, _ := newPrivateChatTestModel(t)
	joinTestChat(t, m, session)
	before := len(session.serverScreen.room().messages)
	for _, msg := range []tea.Msg{
		chatMemberChangedMsg{chatID: otherTestChat, user: hotline.User{ID: bobID, Name: "bob"}},
		chatMemberLeftMsg{chatID: otherTestChat, userID: aliceID},
		chatSubjectMsg{chatID: otherTestChat, subject: "x"},
		chatSubjectMsg{chatID: testChat, subject: ""}, // unchanged
		chatMemberLeftMsg{chatID: testChat, userID: bobID},
		chatJoinedMsg{txID: 1799}, // never asked for
	} {
		_ = deliverChat(m, session, msg)
	}
	if got := len(session.serverScreen.room().messages); got != before || len(session.privateChats) != 1 {
		t.Fatalf("room has %d messages (was %d), %d chats", got, before, len(session.privateChats))
	}

	// A member's notice renames them in the chat, too.
	_ = deliverChat(m, session, chatMemberChangedMsg{chatID: testChat, user: hotline.User{ID: aliceID, Name: "al"}})
	if room := session.serverScreen.room(); room.label != "al" || !strings.Contains(room.messages[len(room.messages)-1], "alice is now known as al") {
		t.Fatalf("room = %q %q", room.label, room.messages[len(room.messages)-1])
	}
}

func TestRoomsWithoutAServerScreen(t *testing.T) {
	m, session, _ := newPrivateChatTestModel(t)
	session.serverScreen = nil
	chat := &privateChat{id: testChat, members: []hotline.User{{ID: aliceID, Name: "alice"}}}
	m.openPrivateChat(session, chat)
	m.syncRoom(session, chat)
	m.addRoomSystemMessage(session, testChat, "→", "x")
	if cmd := m.reducePrivateChatMessage(session, chatMsg{text: "a: b", chatID: testChat}); cmd != nil {
		t.Fatal("a line without a screen called for attention")
	}
	if session.findPrivateChat(testChat) == nil {
		t.Fatal("chat not recorded")
	}
	// Opening a chat we are in again updates it in place.
	m.openPrivateChat(session, &privateChat{id: testChat, subject: "Macs"})
	if len(session.privateChats) != 1 || session.privateChats[0].subject != "Macs" {
		t.Fatalf("chats = %#v", session.privateChats)
	}
	if session.removePrivateChat(otherTestChat) {
		t.Fatal("removed a chat we are not in")
	}
}

func TestRoomLabels(t *testing.T) {
	session := &ServerSession{loginName: "me"}
	for _, test := range []struct {
		chat privateChat
		want string
	}{
		{privateChat{subject: "  Macs "}, "Macs"},
		{privateChat{members: []hotline.User{{Name: "me"}, {Name: "alice"}, {Name: "me"}}}, "alice, me"},
		{privateChat{members: []hotline.User{{Name: "me"}}}, "Private chat"},
		{privateChat{}, "Private chat"},
	} {
		if got := session.roomLabel(&test.chat); got != test.want {
			t.Errorf("label of %#v = %q, want %q", test.chat, got, test.want)
		}
	}
	session.selfID, session.selfIDKnown = selfID, true
	if got := session.roomLabel(&privateChat{members: []hotline.User{{ID: selfID, Name: "renamed"}, {ID: aliceID, Name: "me"}}}); got != "me" {
		t.Errorf("label with a known ID = %q, want the other member", got)
	}
	if userName(nil, aliceID) != "" {
		t.Error("userName found a missing user")
	}
}

func TestRemovingRoomsKeepsTheRightOneOnScreen(t *testing.T) {
	m, session, _ := newPrivateChatTestModel(t)
	screen := session.serverScreen
	screen.AddPrivateRoom(testChat, "one", nil)
	screen.AddPrivateRoom(otherTestChat, "two", nil)
	screen.SwitchToRoom(otherTestChat)
	screen.RemoveRoom(testChat) // a room before the one shown
	if screen.ActiveChatID() != otherTestChat {
		t.Fatalf("room shown = %v", screen.ActiveChatID())
	}
	screen.RemoveRoom(hotline.ChatID(0))        // never the public chat
	screen.RemoveRoom(hotline.ChatID(84215045)) // not there
	if len(screen.rooms) != 2 {
		t.Fatalf("rooms = %d", len(screen.rooms))
	}
	// Adding a room that is there updates it.
	if i := screen.AddPrivateRoom(otherTestChat, "renamed", []hotline.User{{Name: "x"}}); screen.rooms[i].label != "renamed" || len(screen.rooms) != 2 {
		t.Fatalf("re-adding made %d rooms, label %q", len(screen.rooms), screen.rooms[i].label)
	}
	if screen.AddRoomEntry(hotline.ChatID(5), "x", chatPlain) {
		t.Fatal("added to a room that is not there")
	}
	screen.activeRoom = 99
	if screen.room() != screen.publicRoom() {
		t.Fatal("an out-of-range room index did not fall back to public chat")
	}
	_ = m
}

func TestPublicChatStaysPublicWhileAPrivateRoomIsShown(t *testing.T) {
	m, session, _ := newPrivateChatTestModel(t)
	joinTestChat(t, m, session)
	screen := session.serverScreen
	private := len(screen.room().messages)

	_ = deliverChat(m, session, chatMsg{text: "        alice:  public hello"})
	m.addSystemMessage(session, "→", "carol joined")
	screen.AddChatMessage("plain")

	if got := len(screen.room().messages); got != private {
		t.Fatalf("private room got %d public lines", got-private)
	}
	public := screen.publicRoom()
	if public.unread != 3 || !strings.Contains(public.messages[len(public.messages)-3], "public hello") {
		t.Fatalf("public room = %q unread %d", public.messages, public.unread)
	}
	if !strings.Contains(ansi.Strip(screen.View().Content), "Public ●3") {
		t.Fatal("room strip does not count the public lines")
	}
}

func TestNoToastForALineInTheRoomOnScreen(t *testing.T) {
	for _, focused := range []bool{true, false} {
		m, session, _ := newPrivateChatTestModel(t)
		bell := &recordingBell{}
		m.bell = bell.ring
		m.prefs.EnableBell = true
		if focused {
			_, _ = m.Update(tea.FocusMsg{})
		} else {
			// Visible beside another window, but not the one typed in.
			_, _ = m.Update(tea.BlurMsg{})
		}
		joinTestChat(t, m, session)

		toasts := len(m.toasts)
		runQuick(deliverChat(m, session, chatMsg{text: "      Halcyon:  hi", chatID: testChat}))
		if len(m.toasts) != toasts {
			t.Fatalf("focused=%v: toast %q for a line in the room on screen", focused, m.toasts[len(m.toasts)-1].text)
		}
		if rang := bell.calls() > 0; rang == focused {
			t.Fatalf("focused=%v: bell rang = %v", focused, rang)
		}

		// The same line in a room that isn't on screen still gets one.
		session.serverScreen.switchRoom(0)
		runQuick(deliverChat(m, session, chatMsg{text: "      Halcyon:  psst", chatID: testChat}))
		if len(m.toasts) != toasts+1 {
			t.Fatalf("focused=%v: no toast for a room off screen", focused)
		}
	}
}

func TestNoMentionToastForAMentionOnScreen(t *testing.T) {
	for _, focused := range []bool{true, false} {
		m, session, _ := newPrivateChatTestModel(t)
		m.prefs.Username = "me"
		bell := &recordingBell{}
		m.bell = bell.ring
		m.prefs.EnableBell = true
		if focused {
			_, _ = m.Update(tea.FocusMsg{})
		} else {
			_, _ = m.Update(tea.BlurMsg{})
		}

		runQuick(deliverChat(m, session, chatMsg{text: "        alice:  hi me"}))
		if len(m.toasts) != 0 {
			t.Fatalf("focused=%v: toast %q for a mention on screen", focused, m.toasts[0].text)
		}
		if rang := bell.calls() > 0; rang == focused {
			t.Fatalf("focused=%v: bell rang = %v", focused, rang)
		}

		// With a private room shown, the public mention is off screen.
		joinTestChat(t, m, session)
		runQuick(deliverChat(m, session, chatMsg{text: "        alice:  hi again me"}))
		if len(m.toasts) != 1 || m.toasts[0].text != "alice mentioned you" {
			t.Fatalf("focused=%v: toasts %v for a mention off screen", focused, m.toasts)
		}
	}
}
