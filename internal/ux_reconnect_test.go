package internal

import (
	"context"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

// quietConn is a connection on which the server says nothing until it is
// closed.
type quietConn struct {
	recordingConn
	once sync.Once
	done chan struct{}
}

func newQuietConn() *quietConn { return &quietConn{done: make(chan struct{})} }

func (c *quietConn) Read([]byte) (int, error) {
	<-c.done
	return 0, io.EOF
}

func (c *quietConn) Close() error {
	c.once.Do(func() { close(c.done) })
	return c.recordingConn.Close()
}

// droppingModel is a model on the second of three servers, whose next
// connections go to the returned dialer.
func droppingModel(t *testing.T) (*Model, *ServerSession, *testDialer) {
	t.Helper()
	m, first := newServerUITestModel(t)
	attachRecordingClient(m, first)
	session := newTestSession("middle")
	session.DisplayName, session.Address = "Middle", "middle.example:5500"
	session.login, session.password = "me", "pw"
	session.serverScreen = NewServerScreen(m)
	session.serverVersion = 190
	attachRecordingClient(m, session)
	last := newTestSession("last")
	last.DisplayName = "Last"
	last.serverScreen = NewServerScreen(m)
	attachRecordingClient(m, last)
	m.sessions = append(m.sessions, session, last)
	_ = m.showSession(1)
	m.NavigateTo(ScreenServerUI)
	_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: userListMsg{users: []hotline.User{{ID: 4, Name: "alice"}, {ID: 5, Name: "bob"}}}})
	dialer := &testDialer{}
	m.networkDial = dialer.dial
	return m, session, dialer
}

// testDialer refuses connections until it is given one.
type testDialer struct {
	conn    net.Conn
	dialled []string
}

func (d *testDialer) dial(_ context.Context, _, addr string) (net.Conn, error) {
	d.dialled = append(d.dialled, addr)
	if d.conn == nil {
		return nil, syscall.ECONNREFUSED
	}
	return newLoginConn(d.conn), nil
}

func drop(t *testing.T, m *Model, session *ServerSession) {
	t.Helper()
	play(t, m, disconnectSessionMsg{sessionID: session.ID})
}

func typeText(t *testing.T, m *Model, text string) {
	t.Helper()
	for _, r := range text {
		play(t, m, keyPress(string(r)))
	}
}

func TestADroppedServerKeepsItsTab(t *testing.T) {
	m, session, dialer := droppingModel(t)
	play(t, m, SessionMsg{SessionID: session.ID, Msg: chatMsg{text: "alice: still here"}})
	typeText(t, m, "unsent")
	drop(t, m, session)

	if len(m.sessions) != 3 || m.activeSession() != session || m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("after the drop: %d tabs, screen %v", len(m.sessions), m.CurrentScreen())
	}
	text := screenText(m)
	for _, want := range []string{"still here", "unsent", "Disconnected", "ctrl+r", "Middle ✕"} {
		if !strings.Contains(text, want) {
			t.Fatalf("the dropped server's screen lacks %q:\n%s", want, text)
		}
	}
	if len(dialer.dialled) != 0 {
		t.Fatal("reconnected without being asked")
	}
	if m.connectedTo(sessionServer(session)) {
		t.Fatal("still counts as connected")
	}
	if !slices.Contains(m.serversToRejoin(), sessionServer(session)) {
		t.Fatal("not saved to rejoin")
	}

	// Nothing works until it reconnects, and nothing is lost by trying.
	for _, key := range []tea.Msg{specialKey(tea.KeyEnter), ctrlKey('f'), ctrlKey('b')} {
		m.toasts = nil
		play(t, m, key)
		if m.visibleScreen() != ScreenServerUI || !toasted(m, "Not connected") {
			t.Fatalf("%v: screen %v, toasts %q", key, m.visibleScreen(), toastTexts(m))
		}
	}
	if got := session.serverScreen.chatInput.Value(); got != "unsent" {
		t.Fatalf("the chat line holds %q", got)
	}

	play(t, m, specialKey(tea.KeyEscape))
	if len(m.sessions) != 2 || m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("esc: %d tabs, screen %v, want the tab closed", len(m.sessions), m.CurrentScreen())
	}
}

func TestReconnecting(t *testing.T) {
	m, session, dialer := droppingModel(t)
	play(t, m, SessionMsg{SessionID: session.ID, Msg: chatMsg{text: "alice: still here"}})
	session.privateChats = append(session.privateChats, &privateChat{id: 9})
	session.serverScreen.AddPrivateRoom(9, "aside", nil)
	typeText(t, m, "unsent")
	drop(t, m, session)

	play(t, m, ctrlKey('r'))
	if !slices.Equal(dialer.dialled, []string{"middle.example:5500"}) {
		t.Fatalf("ctrl+r dialled %v", dialer.dialled)
	}
	if m.CurrentScreen() != ScreenServerUI || !strings.Contains(screenText(m), "not accepting connections") ||
		!strings.Contains(screenText(m), "ctrl+r") {
		t.Fatalf("a failed try should say so in the tab:\n%s", screenText(m))
	}

	conn := newQuietConn()
	defer func() { _ = conn.Close() }()
	dialer.conn = conn
	play(t, m, ctrlKey('r'))
	if len(m.sessions) != 3 || m.activeSessionIndex != 1 || m.sessions[1].DisplayName != "Middle" {
		t.Fatalf("reconnected as tab %d of %d", m.activeSessionIndex, len(m.sessions))
	}
	fresh := m.sessions[1]
	if fresh == session || fresh.offline {
		t.Fatal("still on the dead session")
	}
	text := screenText(m)
	if !strings.Contains(text, "still here") || strings.Contains(text, "ctrl+r reconnects") || strings.Contains(text, "✕") {
		t.Fatalf("after reconnecting:\n%s", text)
	}
	if got := fresh.serverScreen.chatInput.Value(); got != "unsent" {
		t.Fatalf("the draft is %q", got)
	}
	if rooms := fresh.serverScreen.rooms; len(rooms) != 2 || !rooms[1].ended || len(fresh.privateChats) != 0 {
		t.Fatal("the private chat should be over, with its room still there to read")
	}
	play(t, m, specialKey(tea.KeyEnter))
	if got := lastTransaction(t, &conn.recordingConn).Type; got != hotline.TranChatSend {
		t.Fatalf("the new connection last carried %v, want the chat line", got)
	}
	drop(t, m, fresh)
	if !m.sessions[1].offline {
		t.Fatal("a second drop was missed")
	}
}

func TestAnEarlierSendsReportLeavesTheNewConnectionAlone(t *testing.T) {
	m, session, dialer := droppingModel(t)
	_ = m.sendRequest(session, "test", hotline.NewTransaction(hotline.TranGetMsgs)) // never finishes
	drop(t, m, session)
	conn := newQuietConn()
	defer func() { _ = conn.Close() }()
	dialer.conn = conn
	play(t, m, ctrlKey('r'))
	fresh := m.sessions[1]
	fresh.outboxSending = true
	_ = m.handleOutboxSent(fresh, outboxSentMsg{client: session.hlClient})
	if !fresh.outboxSending {
		t.Fatal("the old connection's write ended the new one's")
	}
}

func TestClosingATabStopsItsReconnecting(t *testing.T) {
	m, session, dialer := droppingModel(t)
	drop(t, m, session)
	conn := newQuietConn()
	dialer.conn = conn
	_, cmd := m.Update(ctrlKey('r'))
	if !strings.Contains(screenText(m), "Reconnecting") {
		t.Fatalf("no sign of reconnecting:\n%s", screenText(m))
	}
	if _, again := m.Update(ctrlKey('r')); len(runQuick(again)) != 0 {
		t.Fatal("ctrl+r again started another try")
	}
	play(t, m, specialKey(tea.KeyEscape))
	for _, msg := range runQuick(cmd) {
		play(t, m, msg)
	}
	if len(m.sessions) != 2 || !conn.isClosed() {
		t.Fatalf("%d tabs, connection closed %v; want the late connection closed", len(m.sessions), conn.isClosed())
	}
}

func TestDropElsewhere(t *testing.T) {
	m, session, _ := droppingModel(t)
	_ = m.showSession(0)
	drop(t, m, session)
	if m.activeSessionIndex != 0 || m.CurrentScreen() != ScreenServerUI || !toasted(m, "Middle") {
		t.Fatalf("tab %d, screen %v, toasts %q", m.activeSessionIndex, m.CurrentScreen(), toastTexts(m))
	}
	if !strings.Contains(strings.Split(screenText(m), "\n")[0], "Middle ✕") {
		t.Fatalf("tab bar: %s", strings.Split(screenText(m), "\n")[0])
	}
}

func TestDropWithTheServersReason(t *testing.T) {
	m, session, _ := droppingModel(t)
	play(t, m, SessionMsg{SessionID: session.ID, Msg: serverDisconnectMsg{text: "You were kicked."}})
	drop(t, m, session)
	if len(m.sessions) != 3 || m.CurrentScreen() != ScreenModal || m.modalScreen.content != "You were kicked." ||
		!strings.Contains(m.modalScreen.GetTitle(), "Middle") {
		t.Fatalf("%d tabs, screen %v, dialog %#v", len(m.sessions), m.CurrentScreen(), m.modalScreen)
	}
	settleModal(m)
	play(t, m, specialKey(tea.KeyEnter))
	if !strings.Contains(screenText(m), "You were kicked.") {
		t.Fatal("the chat doesn't give the reason")
	}
}

func TestDropBeforeLoginFinishesClosesTheTab(t *testing.T) {
	m, session, _ := droppingModel(t)
	play(t, m, SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: "Terms"}})
	drop(t, m, session)
	if len(m.sessions) != 2 || m.CurrentScreen() != ScreenModal || !strings.Contains(m.modalScreen.content, "Middle") {
		t.Fatalf("%d tabs, screen %v, dialog %#v", len(m.sessions), m.CurrentScreen(), m.modalScreen)
	}
}

func TestDropAtTheAgreementAfterReconnecting(t *testing.T) {
	m, session, dialer := droppingModel(t)
	drop(t, m, session)
	conn := newQuietConn()
	defer func() { _ = conn.Close() }()
	dialer.conn = conn
	play(t, m, ctrlKey('r'))
	play(t, m, SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: "Terms"}})
	drop(t, m, session)
	if len(m.sessions) != 3 || !m.sessions[1].offline || m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("%d tabs, screen %v; want the tab and its chat kept", len(m.sessions), m.CurrentScreen())
	}
}

func TestDropWhilePanelsAndFormsAreOpen(t *testing.T) {
	t.Run("a list still loading", func(t *testing.T) {
		m, session, _ := droppingModel(t)
		play(t, m, ctrlKey('f'))
		drop(t, m, session)
		if m.visibleScreen() != ScreenServerUI {
			t.Fatalf("screen %v is still waiting", m.visibleScreen())
		}
	})
	t.Run("news below the top", func(t *testing.T) {
		m, session, _ := droppingModel(t)
		session.newsScreen = NewNewsScreen(m)
		session.newsScreen.SetPath([]string{"Lounge"})
		session.newsScreen.SetCategories([]newsItem{{name: "General"}})
		m.PushScreen(ScreenNews)
		drop(t, m, session)
		play(t, m, specialKey(tea.KeyEnter))
		if m.visibleScreen() != ScreenNews || !toasted(m, "Not connected") {
			t.Fatalf("enter: screen %v, toasts %q", m.visibleScreen(), toastTexts(m))
		}
		play(t, m, specialKey(tea.KeyEscape))
		if m.visibleScreen() != ScreenServerUI {
			t.Fatal("esc is stuck in the news")
		}
	})
	t.Run("a board post", func(t *testing.T) {
		m, session, dialer := droppingModel(t)
		play(t, m, ctrlKey('b'))
		session.messageBoardScreen.SetContent("posts")
		play(t, m, MessageBoardPostRequestedMsg{})
		typeText(t, m, "hello all")
		drop(t, m, session)
		play(t, m, LegacyNewsPostedMsg{Content: "hello all"})
		if !strings.Contains(screenText(m), "hello all") || !toasted(m, "Not connected") {
			t.Fatalf("the post is gone, toasts %q:\n%s", toastTexts(m), screenText(m))
		}
		conn := newQuietConn()
		defer func() { _ = conn.Close() }()
		dialer.conn = conn
		play(t, m, ctrlKey('r'))
		if m.visibleScreen() != ScreenLegacyNewsPost || !strings.Contains(screenText(m), "hello all") || m.sessions[1].offline {
			t.Fatalf("reconnecting lost the post:\n%s", screenText(m))
		}
	})
}

// A server gives users new IDs when they come back, or gives theirs to
// someone else.
func TestMessagesAfterReconnectingGoToTheSamePerson(t *testing.T) {
	reconnect := func(t *testing.T, m *Model, dialer *testDialer, users ...hotline.User) *recordingConn {
		conn := newQuietConn()
		t.Cleanup(func() { _ = conn.Close() })
		dialer.conn = conn
		play(t, m, ctrlKey('r'))
		play(t, m, SessionMsg{SessionID: "middle", Msg: userListMsg{users: users}})
		return &conn.recordingConn
	}
	sentTo := func(t *testing.T, conn *recordingConn) hotline.ClientID {
		sent := lastOfType(t, conn, hotline.TranSendInstantMsg)
		data := sent.Field(hotline.FieldUserID).Data
		return hotline.ClientID(uint16(data[0])<<8 | uint16(data[1]))
	}
	compose := func(t *testing.T, m *Model, session *ServerSession) {
		play(t, m, ServerComposeMessageMsg{TargetUserID: 5}) // bob
		typeText(t, m, "psst")
		drop(t, m, session)
		play(t, m, specialKey(tea.KeyEnter))
		if m.visibleScreen() != ScreenComposeMessage || !strings.Contains(screenText(m), "psst") || !toasted(m, "Not connected") {
			t.Fatalf("sending while disconnected lost the text:\n%s", screenText(m))
		}
	}
	t.Run("message being written", func(t *testing.T) {
		m, session, dialer := droppingModel(t)
		compose(t, m, session)
		conn := reconnect(t, m, dialer, hotline.User{ID: 5, Name: "mallory"}, hotline.User{ID: 8, Name: "bob"})
		play(t, m, specialKey(tea.KeyEnter))
		if got := sentTo(t, conn); got != 8 {
			t.Fatalf("bob's message went to user %d", got)
		}
	})
	t.Run("they are gone", func(t *testing.T) {
		m, session, dialer := droppingModel(t)
		compose(t, m, session)
		conn := reconnect(t, m, dialer, hotline.User{ID: 5, Name: "mallory"})
		play(t, m, specialKey(tea.KeyEnter))
		if countOfType(t, conn, hotline.TranSendInstantMsg) != 0 || !strings.Contains(screenText(m), "psst") || !toasted(m, "bob isn't") {
			t.Fatalf("toasts %q:\n%s", toastTexts(m), screenText(m))
		}
	})
	t.Run("reply to an earlier message", func(t *testing.T) {
		m, session, dialer := droppingModel(t)
		play(t, m, SessionMsg{SessionID: session.ID, Msg: serverMsgMsg{from: "bob", userID: 5, text: "hi"}})
		drop(t, m, session)
		dialog := m.modalScreen
		m.PopScreen() // reconnect from under the message
		conn := reconnect(t, m, dialer, hotline.User{ID: 5, Name: "mallory"}, hotline.User{ID: 8, Name: "bob"})
		m.modalScreen = dialog
		m.PushScreen(ScreenModal)
		play(t, m, modalButtonMessage(m, ModalTypePrivateMessage, "Reply", session.ID))
		typeText(t, m, "yes")
		play(t, m, specialKey(tea.KeyEnter))
		if got := sentTo(t, conn); got != 8 {
			t.Fatalf("the reply to bob went to user %d", got)
		}
	})
}

func TestQueuedChatComesBackWhenTheConnectionDrops(t *testing.T) {
	m, session, _ := droppingModel(t)
	session.outboxSending = true // an earlier write is stuck
	typeText(t, m, "hello")
	play(t, m, specialKey(tea.KeyEnter))
	if session.serverScreen.chatInput.Value() != "" {
		t.Fatal("the line was not queued")
	}
	drop(t, m, session)
	if got := session.serverScreen.chatInput.Value(); got != "hello" {
		t.Fatalf("the chat line holds %q, want the unsent line back", got)
	}
}

func TestClosingATabLeavesTheNextOneAsItWas(t *testing.T) {
	m, session, _ := droppingModel(t)
	_ = m.showSession(2)
	last := m.sessions[2]
	_, _ = m.Update(SessionMsg{SessionID: last.ID, Msg: userListMsg{users: []hotline.User{{ID: 1, Name: "carol"}}}})
	play(t, m, ServerComposeMessageMsg{TargetUserID: 1})
	typeText(t, m, "half a thought")
	_ = m.showSession(1)
	drop(t, m, session)
	play(t, m, specialKey(tea.KeyEscape))
	if m.activeSession() != last || m.visibleScreen() != ScreenComposeMessage || !strings.Contains(screenText(m), "half a thought") {
		t.Fatalf("the next tab lost its message:\n%s", screenText(m))
	}
}

// What is typed in a private chat stays there when a reconnect ends the chat.
func TestReconnectingKeepsPrivateTextOutOfPublicChat(t *testing.T) {
	m, session, dialer := droppingModel(t)
	chat := hotline.ChatID(9)
	m.openPrivateChat(session, &privateChat{id: chat, subject: "aside"})
	session.serverScreen.SwitchToRoom(chat)
	drop(t, m, session)
	conn := newQuietConn()
	defer func() { _ = conn.Close() }()
	dialer.conn = conn
	_, cmd := m.Update(ctrlKey('r'))
	typeText(t, m, "secret one")
	for _, msg := range runQuick(cmd) {
		play(t, m, msg)
	}
	typeText(t, m, " two")

	fresh := m.sessions[1]
	screen := fresh.serverScreen
	if fresh.offline || !screen.room().isPrivate() || screen.chatInput.Value() != "secret one two" {
		t.Fatalf("offline %v, private %v, input %q", fresh.offline, screen.room().isPrivate(), screen.chatInput.Value())
	}
	if text := screenText(m); !strings.Contains(text, "This chat ended") {
		t.Fatalf("nothing says the chat is over:\n%s", text)
	}
	play(t, m, specialKey(tea.KeyEnter))
	if countOfType(t, &conn.recordingConn, hotline.TranChatSend) != 0 || screen.chatInput.Value() != "secret one two" || !toasted(m, "ended") {
		t.Fatalf("enter sent the text or lost it: input %q, toasts %v", screen.chatInput.Value(), toastTexts(m))
	}

	// The server may give the ID to another chat, which is a room of its own.
	m.openPrivateChat(fresh, &privateChat{id: chat, subject: "new"})
	_ = m.reduceChatMessage(fresh, chatMsg{text: "bob: hi", chatID: chat})
	if len(screen.rooms) != 3 || len(screen.rooms[1].messages) != 0 {
		t.Fatalf("%d rooms, the old one has %v", len(screen.rooms), screen.rooms[1].messages)
	}
	screen.switchRoom(1)
	play(t, m, ctrlKey('x'))
	if len(screen.rooms) != 2 || screen.room().isPrivate() || screen.chatInput.Value() != "" || fresh.findPrivateChat(chat) == nil {
		t.Fatalf("ctrl+x: %d rooms, input %q", len(screen.rooms), screen.chatInput.Value())
	}
}

func TestPrivateTextOfAClosedRoomIsNotPutInAnother(t *testing.T) {
	m, session := newServerUITestModel(t)
	session.serverScreen.restoreFailedChat(hotline.ChatID(7), "secret", "failed")
	if got := session.serverScreen.chatInput.Value(); got != "" {
		t.Fatalf("public input holds %q", got)
	}
	// Sent just as the chat ended: back to its own room.
	m.openPrivateChat(session, &privateChat{id: hotline.ChatID(7)})
	session.privateChats = nil
	session.serverScreen.EndPrivateRooms()
	session.serverScreen.switchRoom(0)
	_ = m.handleServerSendChatMsg(ServerSendChatMsg{ChatID: hotline.ChatID(7), Text: "late"})
	if screen := session.serverScreen; !screen.room().ended || screen.chatInput.Value() != "late" {
		t.Fatalf("ended room on screen %v, input %q", screen.room().ended, screen.chatInput.Value())
	}
}

func TestADropClosesAPreviewStillDownloading(t *testing.T) {
	m, session, _ := droppingModel(t)
	session.quickviewScreen = NewQuickviewScreen(m, 3, "pic.png", 1000) // the server has answered; the file is on its way
	m.PushScreen(ScreenQuickview)
	drop(t, m, session)
	if m.visibleScreen() == ScreenQuickview || session.quickviewScreen != nil {
		t.Fatalf("still loading:\n%s", screenText(m))
	}
}

func TestReconnectingAsksForTheRefusedNewsLevelAgain(t *testing.T) {
	m, session, dialer := droppingModel(t)
	session.newsScreen = NewNewsScreen(m)
	session.newsScreen.SetPath([]string{"General"})
	session.newsScreen.SetArticles(nil)
	session.newsScreen.parentRefused = true
	m.PushScreen(ScreenNews)
	drop(t, m, session)
	conn := newQuietConn()
	defer func() { _ = conn.Close() }()
	dialer.conn = conn
	play(t, m, ctrlKey('r'))
	play(t, m, specialKey(tea.KeyEscape))
	if m.visibleScreen() != ScreenNews || countOfType(t, &conn.recordingConn, hotline.TranGetNewsCatNameList) != 1 {
		t.Fatalf("on screen %v, asked %d times for the level above", m.visibleScreen(),
			countOfType(t, &conn.recordingConn, hotline.TranGetNewsCatNameList))
	}
}

func TestLeavingAChatThatEndsBehindTheDialog(t *testing.T) {
	m, session, dialer := droppingModel(t)
	chat := hotline.ChatID(9)
	m.openPrivateChat(session, &privateChat{id: chat, subject: "aside"})
	session.serverScreen.SwitchToRoom(chat)
	drop(t, m, session)
	conn := newQuietConn()
	defer func() { _ = conn.Close() }()
	dialer.conn = conn
	_, cmd := m.Update(ctrlKey('r'))
	play(t, m, ctrlKey('x'))
	for _, msg := range runQuick(cmd) {
		play(t, m, msg)
	}
	fresh := m.sessions[1]
	if fresh.offline || m.CurrentScreen() != ScreenModal || len(fresh.serverScreen.rooms) != 2 {
		t.Fatalf("offline %v, screen %v, %d rooms", fresh.offline, m.CurrentScreen(), len(fresh.serverScreen.rooms))
	}
	settleModal(m)
	play(t, m, specialKey(tea.KeyEnter)) // Leave is the default
	if len(fresh.serverScreen.rooms) != 1 || m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("%d rooms, screen %v", len(fresh.serverScreen.rooms), m.CurrentScreen())
	}

	// With the ended room off screen, only that one goes.
	m.openPrivateChat(fresh, &privateChat{id: chat})
	fresh.privateChats = nil
	fresh.serverScreen.EndPrivateRooms()
	m.openPrivateChat(fresh, &privateChat{id: hotline.ChatID(10)})
	_ = m.leavePrivateChat(fresh, chat)
	if screen := fresh.serverScreen; len(screen.rooms) != 2 || !screen.ShowsChat(hotline.ChatID(10)) {
		t.Fatalf("%d rooms, chat 10 on screen: %v", len(screen.rooms), screen.ShowsChat(hotline.ChatID(10)))
	}
}

// An ended room on screen isn't the new chat that has its ID.
func TestAMessageInAChatWithAReusedIDIsAnnounced(t *testing.T) {
	m, session := newServerUITestModel(t)
	chat := hotline.ChatID(9)
	m.openPrivateChat(session, &privateChat{id: chat, subject: "old"})
	session.privateChats = nil
	session.serverScreen.EndPrivateRooms()
	m.openPrivateChat(session, &privateChat{id: chat, subject: "new"})
	_ = m.reduceChatMessage(session, chatMsg{text: "bob: here", chatID: chat})
	if len(toastTexts(m)) != 0 {
		t.Fatalf("announced a message on screen: %v", toastTexts(m))
	}
	session.serverScreen.switchRoom(1)
	_ = m.reduceChatMessage(session, chatMsg{text: "bob: hello", chatID: chat})
	if !toasted(m, "bob in new") {
		t.Fatalf("toasts = %v", toastTexts(m))
	}
}

func TestSwitchingRoomsKeepsTheUnreadCount(t *testing.T) {
	m, session := newServerUITestModel(t)
	screen := session.serverScreen
	for range 60 {
		m.addChatMessage(session, "alice: old")
	}
	m.openPrivateChat(session, &privateChat{id: hotline.ChatID(9), subject: "aside"})
	screen.switchRoom(0)
	play(t, m, specialKey(tea.KeyPgUp))
	place := screen.chatViewport.YOffset()
	play(t, m, ctrlKey('o'))
	for range 5 {
		_ = m.reduceChatMessage(session, chatMsg{text: "alice: new"})
	}
	play(t, m, ctrlKey('o'))
	if screen.chatViewport.YOffset() != place || !strings.Contains(screenText(m), "5 new messages") {
		t.Fatalf("at %d, was at %d:\n%s", screen.chatViewport.YOffset(), place, screenText(m))
	}
	// A room left at its latest message is read once it is back on screen.
	play(t, m, specialKey(tea.KeyEscape))
	play(t, m, ctrlKey('o'))
	_ = m.reduceChatMessage(session, chatMsg{text: "alice: newer"})
	play(t, m, ctrlKey('o'))
	if !screen.chatViewport.AtBottom() || screen.publicRoom().unread != 0 {
		t.Fatalf("at bottom %v, unread %d", screen.chatViewport.AtBottom(), screen.publicRoom().unread)
	}
}
