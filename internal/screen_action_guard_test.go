package internal

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
)

type screenActionGuardTestMsg struct{}

func TestExistingScreenActionMessagesAreScopedAndRegistered(t *testing.T) {
	actions := []struct {
		screen Screen
		msg    tea.Msg
	}{
		{ScreenSettings, SettingsSavedMsg{}},
		{ScreenSettings, SettingsCancelledMsg{}},
		{ScreenAccounts, AccountEditRequestMsg{}},
		{ScreenAccounts, AccountNewRequestMsg{}},
		{ScreenAccountEdit, AccountEditCancelledMsg{}},
		{ScreenAccountEdit, AccountsSaveMsg{}},
		{ScreenAccountEdit, AccountsDeleteMsg{}},
		{ScreenModal, ModalButtonClickedMsg{}},
		{ScreenModal, ModalCancelledMsg{}},
		{ScreenLoading, LoadingCancelledMsg{}},
	}

	for _, action := range actions {
		t.Run(reflect.TypeOf(action.msg).Name(), func(t *testing.T) {
			m := newTestModel(t)
			if handler := m.msgHandlers[reflect.TypeOf(action.msg)]; handler == nil {
				t.Fatalf("%T is not registered", action.msg)
			}
			m.NavigateTo(ScreenHome)
			beforeHistory := append([]Screen(nil), m.screenHistory...)
			beforePreferences := cloneSettings(m.prefs)
			_, cmd := m.Update(action.msg)
			if cmd != nil || !reflect.DeepEqual(m.screenHistory, beforeHistory) || !reflect.DeepEqual(*m.prefs, beforePreferences) {
				t.Fatalf("stale %T owned by screen %v mutated state or returned a command", action.msg, action.screen)
			}
		})
	}
}

func TestScreenActionGuardUsesVisibleActiveSessionScreen(t *testing.T) {
	m := newTestModel(t)
	first := newTestSession("guard-first")
	second := newTestSession("guard-second")
	first.screenHistory = []Screen{ScreenNews}
	second.screenHistory = []Screen{ScreenFiles}
	m.sessions = []*ServerSession{first, second}
	m.activeSessionIndex = 1
	// Root history only indicates that a session-owned screen is visible. The
	// active session selects which specific screen is actually displayed.
	m.screenHistory = []Screen{ScreenNews}

	called := false
	m.registerScreenActionHandler(ScreenFiles, screenActionGuardTestMsg{}, func(tea.Msg) (tea.Model, tea.Cmd) {
		called = true
		return m, nil
	})
	_, _ = m.Update(screenActionGuardTestMsg{})
	if !called {
		t.Fatal("visible active-session action was rejected by stale root history")
	}

	called = false
	m.switchToSession(0)
	_, _ = m.Update(screenActionGuardTestMsg{})
	if called {
		t.Fatal("hidden-session action ran after switching active sessions")
	}

	m.PushScreen(ScreenModal)
	m.switchToSession(1)
	_, _ = m.Update(screenActionGuardTestMsg{})
	if called {
		t.Fatal("session action ran while a global overlay was visible")
	}
}

func TestSessionScreenCancellationSynchronizesMismatchedHistories(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("pop-mismatch")
	session.screenHistory = []Screen{ScreenServerUI, ScreenNews}
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.screenHistory = []Screen{ScreenServerUI}

	_, cmd := m.Update(NewsCancelledMsg{})
	if cmd != nil {
		t.Fatal("news cancellation returned a command")
	}
	if m.CurrentScreen() != ScreenServerUI || session.CurrentScreen() != ScreenServerUI {
		t.Fatalf("cancellation desynchronized histories: root=%v session=%v", m.screenHistory, session.screenHistory)
	}
}

func TestSessionScreenActionCannotCrossSameScreenSessions(t *testing.T) {
	m := newTestModel(t)
	first := newTestSession("scope-first")
	second := newTestSession("scope-second")
	firstConn := attachRecordingClient(m, first)
	secondConn := attachRecordingClient(m, second)
	first.serverScreen = NewServerScreen(m)
	second.serverScreen = NewServerScreen(m)
	m.sessions = []*ServerSession{first, second}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)

	_, cmd := m.Update(ctrlKey('b'))
	if cmd == nil {
		t.Fatal("server screen did not emit a scoped action command")
	}
	m.switchToSession(1)
	_, resultCmd := m.Update(cmd())
	if resultCmd != nil {
		t.Fatal("cross-session action returned a command")
	}
	if firstConn.buffer.Len() != 0 || secondConn.buffer.Len() != 0 {
		t.Fatalf("cross-session action wrote network data: first=%d second=%d", firstConn.buffer.Len(), secondConn.buffer.Len())
	}
}
