package internal

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/go-hotline"
)

func TestGetUserInfoRoundTrip(t *testing.T) {
	m, collector := newProtocolTestModel(t)
	origin := activateTestSessionScreen(m, "origin", ScreenServerUI)
	origin.serverScreen = NewServerScreen(m)
	m.sessions = append(m.sessions, newTestSession("other"))
	conn := attachRecordingClient(m, origin)
	handlers := handlerRecorder{}
	m.registerHandlers(handlers, origin.ID)

	var access hotline.AccessBitmap
	access.Set(hotline.AccessGetClientInfo)
	target := hotline.ClientID(298)
	_, _ = m.Update(SessionMsg{origin.ID, userAccessMsg{access: access}})
	_, _ = m.Update(SessionMsg{origin.ID, userListMsg{users: []hotline.User{
		{ID: 1, Name: "Alice"}, {ID: target, Name: "Bob"},
	}}})
	_, _ = m.Update(specialKey(tea.KeyTab))
	_, _ = m.Update(specialKey(tea.KeyDown))
	_, cmd := m.Update(keyPress("i"))
	_, _ = m.Update(specialKey(tea.KeyUp)) // Selection changed before the command ran.
	_, send := m.Update(runCommandAs[sessionScreenActionMsg](t, cmd))
	runOutbox(t, m, origin, send)
	requests := conn.transactions(t)
	if len(requests) != 1 || requests[0].Type != hotline.TranGetClientInfoText ||
		!bytes.Equal(requests[0].Field(hotline.FieldUserID).Data, target.Bytes()) {
		t.Fatalf("unexpected user info request: %#v", requests)
	}

	m.switchToSession(1)
	reply := &hotline.Transaction{Type: hotline.TranGetClientInfoText, ID: requests[0].ID, IsReply: true, Fields: []hotline.Field{
		hotline.NewField(hotline.FieldUserName, []byte("Bob\x1b[0m")),
		hotline.NewField(hotline.FieldData, []byte("Name: Ren\x8e\rAccount: bob\r\n\x1b[31mDownloads\x1b[0m\r")),
	}}
	if _, err := handlers[hotline.TranGetClientInfoText](t.Context(), origin.hlClient, reply); err != nil {
		t.Fatal(err)
	}
	msg := onlyMessage(t, collector.all())
	if strings.Contains(fmt.Sprint(msg), "Account") {
		t.Fatal("user info leaked into debug output")
	}
	_, _ = m.Update(msg)
	if m.CurrentScreen() == ScreenModal || !origin.hasUnreadActivity {
		t.Fatal("user info should wait for its originating tab")
	}
	m.switchToSession(0)
	if !m.isShowingDeferredSessionModalForSession(origin.ID) || m.modalScreen.title != "User Info · Bob" ||
		m.modalScreen.content != "Name: René\nAccount: bob\nDownloads" {
		t.Fatalf("unexpected user info modal: %#v", m.modalScreen)
	}
	_, _ = m.Update(completeModal(t, m.modalScreen))
	if m.CurrentScreen() != ScreenServerUI || !origin.serverScreen.focusOnUserList {
		t.Fatal("closing user info should return to the user list")
	}
}

func TestGetUserInfoEmptyReply(t *testing.T) {
	m, collector := newProtocolTestModel(t)
	session := activateTestSessionScreen(m, "empty", ScreenServerUI)
	handle := m.makeSessionHandler(session.ID, m.HandleGetClientInfoText)
	if _, err := handle(t.Context(), nil, &hotline.Transaction{}); err != nil {
		t.Fatal(err)
	}
	_, _ = m.Update(onlyMessage(t, collector.all()))
	if m.modalScreen == nil || m.modalScreen.title != "User Info" || !strings.Contains(m.modalScreen.content, "no user information") {
		t.Fatalf("missing empty report notice: %#v", m.modalScreen)
	}
}

func TestGetUserInfoShortcut(t *testing.T) {
	m := newTestModel(t)
	screen := NewServerScreen(m)
	var access hotline.AccessBitmap
	access.Set(hotline.AccessGetClientInfo)
	screen.SetUserAccess(access)
	hasHint := func() bool { return strings.Contains(ansi.Strip(screen.View().Content), "get info") }
	_, _ = screen.Update(keyPress("i"))
	if hasHint() || screen.chatInput.Value() != "i" {
		t.Fatal("i should be ordinary text in chat")
	}
	_, _ = screen.Update(specialKey(tea.KeyTab))
	if _, cmd := screen.Update(keyPress("i")); cmd != nil {
		t.Fatal("empty user list returned a command")
	}
	screen.SetUserList([]hotline.User{{Name: "Alice"}})
	if !hasHint() {
		t.Fatal("missing Get Info shortcut")
	}
	screen.SetUserAccess(hotline.AccessBitmap{})
	if _, cmd := screen.Update(keyPress("i")); cmd != nil || hasHint() {
		t.Fatal("Get Info remained available after permission was revoked")
	}
}

func TestUserInfoScrollAndResize(t *testing.T) {
	m := newTestModel(t)
	m.width, m.height = 80, 24
	report := "First line\n" + strings.Repeat("Transfer\n", 30) + strings.Repeat("x", 90) + "last"
	s := NewModalScreen(ModalTypeUserInfo, "User Info", report, []string{"Close"}, m)
	s.Init()
	view := func() string { return ansi.Strip(s.View().Content) }
	if got := view(); !strings.Contains(got, "First line") || !strings.Contains(got, "↑/↓ scroll") ||
		!strings.Contains(got, "Close") || lipgloss.Height(got) > 24 {
		t.Fatalf("unexpected first page:\n%s", got)
	}
	_, _ = s.Update(specialKey(tea.KeyDown))
	if strings.Contains(view(), "First line") {
		t.Fatal("down did not scroll the report")
	}
	_, _ = s.Update(specialKey(tea.KeyEnd))
	if !strings.Contains(view(), "last") {
		t.Fatal("end of long transfer name was unreachable")
	}
	s.SetSize(100, 60)
	if got := view(); !strings.Contains(got, "First line") || !strings.Contains(got, "last") || strings.Contains(got, "↑/↓ scroll") {
		t.Fatalf("unexpected resized report:\n%s", got)
	}
}
