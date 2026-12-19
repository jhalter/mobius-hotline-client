package internal

import (
	"errors"
	"reflect"
	"testing"

	"github.com/jhalter/mobius/hotline"
)

func TestSoundEventsUseExactMappings(t *testing.T) {
	tests := []struct {
		name  string
		event SoundEvent
		run   func(*Model)
	}{
		{
			name:  "chat",
			event: SoundChatMsg,
			run: func(m *Model) {
				session := soundTestSession(m, "chat")
				session.serverScreen = NewServerScreen(m)
				_, _ = m.handleChatMsgfunc(chatMsg{text: "Alice: hello"})
			},
		},
		{
			name:  "user join",
			event: SoundUserJoin,
			run: func(m *Model) {
				session := soundTestSession(m, "join")
				_, _ = m.handleSessionMsg(SessionMsg{SessionID: session.ID, Msg: userChangedMsg{user: hotline.User{ID: [2]byte{0, 1}, Name: "Alice"}}})
			},
		},
		{
			name:  "user leave",
			event: SoundUserLeave,
			run: func(m *Model) {
				session := soundTestSession(m, "leave")
				session.userList = []hotline.User{{ID: [2]byte{0, 1}, Name: "Alice"}}
				_, _ = m.handleSessionMsg(SessionMsg{SessionID: session.ID, Msg: userDeletedMsg{userID: [2]byte{0, 1}}})
			},
		},
		{
			name:  "private server message",
			event: SoundServerMsg,
			run: func(m *Model) {
				soundTestSession(m, "private-message")
				_, _ = m.handleServerMsgMsg(serverMsgMsg{from: "Alice", text: "hello", time: "now"})
			},
		},
		{
			name:  "generic error",
			event: SoundError,
			run: func(m *Model) {
				_, _ = m.handleErrorMsg(errorMsg{text: "boom"})
			},
		},
		{
			name:  "active login",
			event: SoundLoggedIn,
			run: func(m *Model) {
				session := soundTestSession(m, "login")
				session.DisplayName = "Login"
				_, _ = m.handleServerConnectedMsg(serverConnectedMsg{sessionID: session.ID})
			},
		},
		{
			name:  "new news",
			event: SoundNewNews,
			run: func(m *Model) {
				soundTestSession(m, "news")
				_, _ = m.handleNewNewsMsg(newNewsMsg{})
			},
		},
		{
			name:  "completed transfer",
			event: SoundTransferComplete,
			run: func(m *Model) {
				m.taskManager.Add(&Task{ID: "complete", Status: TaskActive})
				_, _ = m.handleTaskStatusMsg(taskStatusMsg{taskID: "complete", status: TaskCompleted})
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m, sound, bell := newRecordingOutputModel(t)
			test.run(m)
			if got := sound.eventSnapshot(); !reflect.DeepEqual(got, []SoundEvent{test.event}) {
				t.Fatalf("sound events = %v, want [%v]", got, test.event)
			}
			if got := bell.calls(); got != 0 {
				t.Fatalf("non-chat bell calls = %d, want 0", got)
			}
		})
	}
}

func TestSoundAndBellSkipMissingInactiveAndFailedPaths(t *testing.T) {
	m, sound, bell := newRecordingOutputModel(t)
	m.prefs.EnableBell = true

	_, _ = m.handleChatMsgfunc(chatMsg{text: "Nobody: missing"})
	_, _ = m.handleServerMsgMsg(serverMsgMsg{from: "Nobody"})
	_, _ = m.handleNewNewsMsg(newNewsMsg{})
	_, _ = m.handleSessionMsg(SessionMsg{SessionID: "missing", Msg: userChangedMsg{user: hotline.User{Name: "Nobody"}}})

	inactive := newTestSession("inactive-login")
	inactive.DisplayName = "Inactive"
	active := newTestSession("active")
	m.sessions = []*ServerSession{inactive, active}
	m.activeSessionIndex = 1
	_, _ = m.handleServerConnectedMsg(serverConnectedMsg{sessionID: inactive.ID})

	active.userList = []hotline.User{{ID: [2]byte{0, 1}, Name: "Same"}}
	_, _ = m.handleSessionMsg(SessionMsg{SessionID: active.ID, Msg: userChangedMsg{user: hotline.User{ID: [2]byte{0, 1}, Name: "Same"}}})
	_, _ = m.handleSessionMsg(SessionMsg{SessionID: active.ID, Msg: userDeletedMsg{userID: [2]byte{9, 9}}})

	m.taskManager.Add(&Task{ID: "failed", Status: TaskActive})
	_, _ = m.handleTaskStatusMsg(taskStatusMsg{taskID: "failed", status: TaskFailed, err: errors.New("disk full")})
	_, _ = m.handleTaskStatusMsg(taskStatusMsg{taskID: "missing", status: TaskCompleted})

	if got := sound.eventSnapshot(); len(got) != 0 {
		t.Fatalf("non-event paths played sounds: %v", got)
	}
	if got := bell.calls(); got != 0 {
		t.Fatalf("non-event paths rang bell %d times", got)
	}
}

func TestBellRingsOnlyForEnabledChat(t *testing.T) {
	m, _, bell := newRecordingOutputModel(t)
	session := soundTestSession(m, "bell")
	session.serverScreen = NewServerScreen(m)
	m.prefs.EnableBell = true

	_, _ = m.handleChatMsgfunc(chatMsg{text: "Alice: enabled"})
	_, _ = m.handleSessionMsg(SessionMsg{SessionID: session.ID, Msg: userChangedMsg{user: hotline.User{ID: [2]byte{0, 1}, Name: "Alice"}}})
	_, _ = m.handleServerMsgMsg(serverMsgMsg{from: "Alice", text: "private", time: "now"})
	_, _ = m.handleErrorMsg(errorMsg{text: "boom"})
	_, _ = m.handleNewNewsMsg(newNewsMsg{})
	m.taskManager.Add(&Task{ID: "complete", Status: TaskActive})
	_, _ = m.handleTaskStatusMsg(taskStatusMsg{taskID: "complete", status: TaskCompleted})
	if got := bell.calls(); got != 1 {
		t.Fatalf("enabled chat/non-chat bell calls = %d, want 1", got)
	}

	m.prefs.EnableBell = false
	_, _ = m.handleChatMsgfunc(chatMsg{text: "Alice: disabled"})
	if got := bell.calls(); got != 1 {
		t.Fatalf("disabled chat bell calls = %d, want 1", got)
	}
}

func TestSettingsSoundToggleUsesOutputAfterSuccessfulPersistence(t *testing.T) {
	m, sound, _ := newRecordingOutputModel(t)
	m.preferencesWriter = func(string, Settings) error { return nil }
	m.PushScreen(ScreenSettings)
	_, _ = m.handleSettingsSavedMsg(SettingsSavedMsg{Username: "tester", EnableSounds: true})
	finishPreferenceSaves(t, m)
	m.PushScreen(ScreenSettings)
	_, _ = m.handleSettingsSavedMsg(SettingsSavedMsg{Username: "tester", EnableSounds: false})
	finishPreferenceSaves(t, m)
	if got := sound.enabledSnapshot(); !reflect.DeepEqual(got, []bool{true, false}) {
		t.Fatalf("sound enable changes = %v, want [true false]", got)
	}

	failingModel, failingSound, _ := newRecordingOutputModel(t)
	failingModel.preferencesWriter = func(string, Settings) error { return errors.New("save failed") }
	_, _ = failingModel.handleSettingsSavedMsg(SettingsSavedMsg{Username: "changed", EnableSounds: true})
	cmd := finishPreferenceSaves(t, failingModel)
	if cmd == nil || len(failingSound.enabledSnapshot()) != 0 || failingModel.prefs.EnableSounds {
		t.Fatalf("failed save changed sound: cmd=%v enabled=%v prefs=%v", cmd != nil, failingSound.enabledSnapshot(), failingModel.prefs.EnableSounds)
	}
}

func TestSoundAndBellOutputsAreNilSafe(t *testing.T) {
	m := newTestModel(t)
	m.soundPlayer = nil
	m.bell = nil
	m.preferencesWriter = func(string, Settings) error { return nil }
	m.prefs.EnableBell = true
	session := soundTestSession(m, "nil-output")
	session.serverScreen = NewServerScreen(m)

	_, _ = m.handleChatMsgfunc(chatMsg{text: "Alice: hello"})
	_, _ = m.handleSessionMsg(SessionMsg{SessionID: session.ID, Msg: userChangedMsg{user: hotline.User{ID: [2]byte{0, 1}, Name: "Alice"}}})
	_, _ = m.handleServerMsgMsg(serverMsgMsg{from: "Alice", text: "private", time: "now"})
	_, _ = m.handleErrorMsg(errorMsg{text: "boom"})
	_, _ = m.handleNewNewsMsg(newNewsMsg{})
	m.taskManager.Add(&Task{ID: "complete", Status: TaskActive})
	_, _ = m.handleTaskStatusMsg(taskStatusMsg{taskID: "complete", status: TaskCompleted})
	_, _ = m.handleServerConnectedMsg(serverConnectedMsg{sessionID: session.ID})
	_, _ = m.handleSettingsSavedMsg(SettingsSavedMsg{Username: "tester", EnableSounds: true})
}

func newRecordingOutputModel(t *testing.T) (*Model, *recordingSoundOutput, *recordingBell) {
	t.Helper()
	m := newTestModel(t)
	sound := &recordingSoundOutput{}
	bell := &recordingBell{}
	m.soundPlayer = sound
	m.bell = bell.ring
	return m, sound, bell
}

func soundTestSession(m *Model, id string) *ServerSession {
	session := newTestSession(id)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	return session
}
