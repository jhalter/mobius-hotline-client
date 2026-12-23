package internal

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

// enterChat submits a line typed in the chat input and returns the command
// that follows from what it asked for.
func enterChat(t *testing.T, m *Model, session *ServerSession, line string) tea.Cmd {
	t.Helper()
	session.serverScreen.chatInput.SetValue(line)
	_, cmd := m.Update(specialKey(tea.KeyEnter))
	if cmd == nil {
		return nil
	}
	_, cmd = m.Update(cmd())
	return cmd
}

func TestCutChatCommand(t *testing.T) {
	for line, want := range map[string][2]string{
		"/me waves":            {"/me", "waves"},
		"  /ME  waves a lot  ": {"/me", "waves a lot"},
		"/me":                  {"/me", ""},
		"/nick New Name":       {"/nick", "New Name"},
		"/menu":                {},
		"/nickname x":          {},
		"say /me waves":        {},
		"hello":                {},
	} {
		if command, arg := cutChatCommand(line); command != want[0] || arg != want[1] {
			t.Errorf("%q = %q, %q", line, command, arg)
		}
	}
}

func TestMeSendsAnAction(t *testing.T) {
	m, session, conn := newPrivateChatTestModel(t)
	joinTestChat(t, m, session)

	session.serverScreen.switchRoom(0)
	runOutbox(t, m, session, enterChat(t, m, session, "/me waves"))
	runOutbox(t, m, session, enterChat(t, m, session, "/shrug"))
	session.serverScreen.SwitchToRoom(testChat)
	runOutbox(t, m, session, enterChat(t, m, session, "/me whispers"))

	sent := sentOfType(t, conn, hotline.TranChatSend)
	if len(sent) != 3 {
		t.Fatalf("sent %d messages, want 3", len(sent))
	}
	for i, want := range []struct {
		text    string
		options []byte
		chat    []byte
	}{
		{"waves", []byte{0, 1}, nil},
		{"/shrug", nil, nil},
		{"whispers", []byte{0, 1}, testChat.Bytes()},
	} {
		if got := string(sent[i].Field(hotline.FieldData).Data); got != want.text {
			t.Errorf("message %d is %q, want %q", i, got, want.text)
		}
		if got := sent[i].Field(hotline.FieldChatOptions).Data; !bytes.Equal(got, want.options) {
			t.Errorf("message %d has chat options % x, want % x", i, got, want.options)
		}
		if got := sent[i].Field(hotline.FieldChatID).Data; !bytes.Equal(got, want.chat) {
			t.Errorf("message %d has chat ID % x, want % x", i, got, want.chat)
		}
	}
}

func TestAnUnsentActionGoesBackAsTyped(t *testing.T) {
	msg := ServerSendChatMsg{Text: "waves", Action: true}

	m, session, _ := newPrivateChatTestModel(t)
	session.offline = true
	_, _ = m.Update(msg)
	if got := session.serverScreen.chatInput.Value(); got != "/me waves" {
		t.Fatalf("offline: input %q", got)
	}

	m, session, _ = newPrivateChatTestModel(t)
	session.hlClient = loggedInClient(m, failingTransactionConn{})
	for _, result := range runOutbox(t, m, session, m.handleServerSendChatMsg(msg)) {
		_, _ = m.Update(result)
	}
	if got := session.serverScreen.chatInput.Value(); got != "/me waves" || session.serverScreen.chatError == "" {
		t.Fatalf("failed: input %q, error %q", got, session.serverScreen.chatError)
	}
}

func TestCommandsWithNothingAfterThemStayInTheInput(t *testing.T) {
	m, session, conn := newPrivateChatTestModel(t)
	writes := recordPreferenceWrites(m)
	for _, line := range []string{"/me", "/nick "} {
		if cmd := enterChat(t, m, session, line); cmd != nil {
			t.Fatalf("%q did something", line)
		}
		command, _ := cutChatCommand(line)
		if got := session.serverScreen.chatInput.Value(); got != line || !strings.Contains(screenText(m), "after "+command) {
			t.Fatalf("%q: input %q, screen:\n%s", line, got, screenText(m))
		}
	}
	if len(conn.transactions(t)) != 0 || len(*writes) != 0 {
		t.Fatal("an empty command was sent or saved")
	}
	_ = enterChat(t, m, session, "/me waves")
	if session.serverScreen.chatError != "" {
		t.Fatalf("error %q outlived the next message", session.serverScreen.chatError)
	}
}

func TestNickChangesTheNameEverywhere(t *testing.T) {
	m, session, conn := newPrivateChatTestModel(t)
	writes := recordPreferenceWrites(m)
	m.prefs.Username, m.prefs.IconID = "me", 128

	_ = enterChat(t, m, session, "/nick  New Name ")
	runSends(t, m, session, finishPreferenceSaves(t, m))

	if len(*writes) != 1 || (*writes)[0].Username != "New Name" || (*writes)[0].IconID != 128 || m.prefs.Username != "New Name" {
		t.Fatalf("saved %#v, now %q", *writes, m.prefs.Username)
	}
	sent := sentOfType(t, conn, hotline.TranSetClientUserInfo)
	if len(sent) != 1 || string(sent[0].Field(hotline.FieldUserName).Data) != "New Name" ||
		!bytes.Equal(sent[0].Field(hotline.FieldUserIconID).Data, []byte{0, 1}) {
		t.Fatalf("server told %#v", sent)
	}
	if session.loginName != "New Name" || session.serverScreen.chatInput.Value() != "" || !toasted(m, "New Name") {
		t.Fatalf("session name %q, input %q, toasts %v", session.loginName, session.serverScreen.chatInput.Value(), toastTexts(m))
	}
	if len(sentOfType(t, conn, hotline.TranChatSend)) != 0 {
		t.Fatal("the command was sent as chat")
	}

	// The same name again changes nothing, and says so.
	_ = enterChat(t, m, session, "/nick New Name")
	runSends(t, m, session, finishPreferenceSaves(t, m))
	if len(*writes) != 1 || len(sentOfType(t, conn, hotline.TranSetClientUserInfo)) != 1 || !toasted(m, "already") {
		t.Fatal("an unchanged name was saved or sent again")
	}
}

func TestNickKeepsTheOldNameWhenSavingFails(t *testing.T) {
	m, session, conn := newPrivateChatTestModel(t)
	m.prefs.Username = "me"
	m.preferencesWriter = func(string, Settings) error { return errors.New("disk full") }
	_ = enterChat(t, m, session, "/nick other")
	runSends(t, m, session, finishPreferenceSaves(t, m))
	if m.prefs.Username != "me" || session.loginName != "me" || len(conn.transactions(t)) != 0 {
		t.Fatalf("name %q, session %q", m.prefs.Username, session.loginName)
	}
}

func TestAnActionHasNoSpeaker(t *testing.T) {
	m := newTestModel(t)
	m.prefs.Username = "me"
	line := "*** me thinks: me too"
	if speaker, message := splitChatSpeaker(line); speaker != "" || message != line {
		t.Fatalf("speaker %q, message %q", speaker, message)
	}
	if kind := m.classifyChat(line); kind != chatSpeech {
		t.Fatalf("our own action is kind %v", kind)
	}
	if got := renderChatEntry(line, chatSpeech); got != line {
		t.Fatalf("drawn as %q", got)
	}
}
