package internal

import (
	"reflect"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// twoServers is a model on the first of two servers.
func twoServers(t *testing.T) *Model {
	t.Helper()
	m, _ := newServerUITestModel(t)
	other := newTestSession("other")
	other.DisplayName = "Other"
	other.serverScreen = NewServerScreen(m)
	m.sessions = append(m.sessions, other)
	return m
}

func TestLeavingGlobalScreensReturnsToTheServer(t *testing.T) {
	opened := map[string]func(*testing.T, *Model){
		"bookmarks": func(t *testing.T, m *Model) { play(t, m, keyPress("b")) },
		"join":      func(t *testing.T, m *Model) { play(t, m, keyPress("j")) },
		"settings":  func(t *testing.T, m *Model) { play(t, m, keyPress("s")) },
		"tracker": func(t *testing.T, m *Model) {
			_, _ = m.Update(QuickMenuTrackerMsg{})
			_, _ = m.Update(trackerFetchResultMsg{attemptID: m.loadingScreen.attemptID, msg: trackerListMsg{}})
		},
	}
	for name, open := range opened {
		t.Run(name, func(t *testing.T) {
			m := twoServers(t)
			play(t, m, ctrlKey('k'))
			open(t, m)
			if isServerScreen(m.CurrentScreen()) || m.CurrentScreen() == ScreenQuickMenu {
				t.Fatalf("screen = %v, want the menu's destination", m.CurrentScreen())
			}
			play(t, m, specialKey(tea.KeyEscape))
			if m.CurrentScreen() != ScreenServerUI {
				t.Fatalf("esc went to %v, want the server", m.CurrentScreen())
			}
		})
	}
}

func TestBookmarkFormReturnsToTheBookmarks(t *testing.T) {
	for _, key := range []string{"e", "n"} {
		for _, finish := range []rune{tea.KeyEnter, tea.KeyEscape} {
			m := twoServers(t)
			m.preferencesWriter = func(string, Settings) error { return nil }
			m.prefs.Bookmarks = []Bookmark{{Name: "Spot", Addr: "spot.example:5500", Login: "guest"}}
			play(t, m, ctrlKey('k'))
			play(t, m, keyPress("b"))
			play(t, m, keyPress(key))
			if m.CurrentScreen() != ScreenJoinServer {
				t.Fatalf("%s opened %v, want the form", key, m.CurrentScreen())
			}
			if key == "n" {
				m.joinServerScreen.server = "new.example:5500"
			}
			play(t, m, specialKey(finish))
			if m.CurrentScreen() != ScreenBookmarks {
				t.Fatalf("%s then %v went to %v, want the bookmarks", key, finish, m.CurrentScreen())
			}
			play(t, m, specialKey(tea.KeyEscape))
			if m.CurrentScreen() != ScreenServerUI {
				t.Fatalf("esc from the bookmarks went to %v, want the server", m.CurrentScreen())
			}
		}
	}
}

func TestTabKeysShowTheServer(t *testing.T) {
	for _, screen := range []Screen{ScreenHome, ScreenBookmarks, ScreenTracker} {
		m := twoServers(t)
		m.homeScreen = NewHomeScreen(m)
		m.bookmarkScreen = NewBookmarkScreen(nil, m)
		m.trackerScreen = NewTrackerScreen(nil, m)
		m.NavigateTo(screen)
		play(t, m, specialKey(tea.KeyF2))
		if m.activeSessionIndex != 1 || m.CurrentScreen() != ScreenServerUI {
			t.Fatalf("F2 on %v: tab %d, screen %v, want the second server", screen, m.activeSessionIndex, m.CurrentScreen())
		}
	}
	// The key for the tab already chosen shows it too.
	m := twoServers(t)
	m.homeScreen = NewHomeScreen(m)
	m.NavigateTo(ScreenHome)
	play(t, m, specialKey(tea.KeyF1))
	if m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("F1 on home stayed on %v", m.CurrentScreen())
	}
}

func TestTabKeysKeepFormsBeingFilledIn(t *testing.T) {
	for _, open := range []func(*Model) tea.Cmd{(*Model).handleHomeJoinServerMsg, (*Model).handleHomeSettingsMsg} {
		m := twoServers(t)
		open(m)
		history := slices.Clone(m.screenHistory)
		play(t, m, specialKey(tea.KeyF2))
		if m.activeSessionIndex != 0 || !reflect.DeepEqual(m.screenHistory, history) {
			t.Fatalf("F2 in a form: tab %d, history %v, want no change from %v", m.activeSessionIndex, m.screenHistory, history)
		}
	}
}

func TestGlobalKeysCloseWhatTheyOpened(t *testing.T) {
	for key, screen := range map[rune]Screen{'k': ScreenQuickMenu, 'l': ScreenLogs} {
		m := twoServers(t)
		play(t, m, ctrlKey(key))
		if m.CurrentScreen() != screen {
			t.Fatalf("ctrl+%c opened %v", key, m.CurrentScreen())
		}
		play(t, m, ctrlKey(key))
		if m.CurrentScreen() != ScreenServerUI || slices.Contains(m.screenHistory, screen) {
			t.Fatalf("ctrl+%c again left history %v, want the server", key, m.screenHistory)
		}
	}
}

func TestErrorsElsewhereKeepTheConnectingScreen(t *testing.T) {
	for name, send := range map[string]func(*Model) tea.Msg{
		"app error": func(*Model) tea.Msg { return errorMsg{text: "Server connection closed."} },
		"session error": func(m *Model) tea.Msg {
			return SessionMsg{SessionID: m.activeSession().ID, Msg: errorMsg{text: "No."}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := twoServers(t)
			attemptID, _ := m.startConnectAttempt()
			screen, cmd := NewConnectingScreen("Third", "tester", false, m)
			m.showConnectAttemptScreen(attemptID, screen, cmd)

			_, _ = m.Update(send(m))
			if m.CurrentScreen() != ScreenModal {
				t.Fatalf("screen = %v, want the error", m.CurrentScreen())
			}
			settleModal(m)
			play(t, m, specialKey(tea.KeyEscape))
			if m.CurrentScreen() != ScreenLoading {
				t.Fatalf("after the error: %v, want the connection still shown", m.CurrentScreen())
			}
			play(t, m, specialKey(tea.KeyEscape))
			if len(m.connectAttempts) != 0 || m.CurrentScreen() != ScreenServerUI {
				t.Fatalf("esc left %d attempts on screen %v", len(m.connectAttempts), m.CurrentScreen())
			}
		})
	}
}
