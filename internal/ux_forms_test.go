package internal

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// play updates the model with msg, then with the messages its commands
// produce at once, as the running program would. Commands that wait, such as
// spinner ticks and cursor blinks, are left out.
func play(t *testing.T, m *Model, msg tea.Msg) {
	t.Helper()
	pending := []tea.Msg{msg}
	for steps := 0; len(pending) > 0; steps++ {
		if steps > 200 {
			t.Fatalf("messages kept coming; next is %T", pending[0])
		}
		next := pending[0]
		pending = pending[1:]
		_, cmd := m.Update(next)
		for _, msg := range runQuick(cmd) {
			if _, tick := msg.(spinner.TickMsg); !tick {
				pending = append(pending, msg)
			}
		}
	}
}

func screenText(m *Model) string { return ansi.Strip(m.View().Content) }

// openJoinForm opens the Join form from home for the given server.
func openJoinForm(t *testing.T, m *Model, addr string) {
	t.Helper()
	m.width, m.height = 100, 30
	m.NavigateTo(ScreenHome)
	play(t, m, HomeJoinServerMsg{})
	play(t, m, tea.PasteMsg{Content: addr})
}

func TestJoinFormSurvivesAFailedConnection(t *testing.T) {
	m := newTestModel(t)
	dials := 0
	m.networkDial = func(context.Context, string, string) (net.Conn, error) {
		dials++
		return nil, errors.New("connection refused")
	}
	openJoinForm(t, m, "example.org:5500")

	play(t, m, specialKey(tea.KeyEnter))
	if dials != 1 || m.CurrentScreen() != ScreenModal {
		t.Fatalf("after enter: %d dials, screen %v, want one failure", dials, m.CurrentScreen())
	}
	settleModal(m)
	play(t, m, specialKey(tea.KeyEscape))
	if m.CurrentScreen() != ScreenJoinServer {
		t.Fatalf("after the error: screen %v, want the form", m.CurrentScreen())
	}
	if text := screenText(m); !strings.Contains(text, "example.org:5500") || !strings.Contains(text, "Login") {
		t.Fatalf("the form came back without its fields:\n%s", text)
	}

	// A tick left over from the connecting screen must not connect again.
	play(t, m, spinner.TickMsg{})
	play(t, m, keyPress("x"))
	if dials != 1 {
		t.Fatalf("the form connected again by itself: %d dials", dials)
	}
	if m.joinServerScreen.server != "example.org:5500x" {
		t.Fatalf("server field = %q, want typing to work", m.joinServerScreen.server)
	}
	play(t, m, specialKey(tea.KeyEnter))
	if dials != 2 {
		t.Fatalf("enter did not connect again: %d dials", dials)
	}
}

func TestCancellingAConnectionDoesNotReconnect(t *testing.T) {
	m := newTestModel(t)
	dials := make(chan struct{}, 10)
	m.networkDial = func(ctx context.Context, _, _ string) (net.Conn, error) {
		dials <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	openJoinForm(t, m, "example.org:5500")
	play(t, m, specialKey(tea.KeyEnter))
	if m.CurrentScreen() != ScreenLoading {
		t.Fatalf("screen = %v, want the connecting screen", m.CurrentScreen())
	}
	play(t, m, specialKey(tea.KeyEscape))
	play(t, m, spinner.TickMsg{})
	if m.CurrentScreen() != ScreenJoinServer || len(m.connectAttempts) != 0 || len(dials) != 1 {
		t.Fatalf("after esc: screen %v, %d attempts, %d dials, want the form and no new attempt",
			m.CurrentScreen(), len(m.connectAttempts), len(dials))
	}
	if !strings.Contains(screenText(m), "example.org:5500") {
		t.Fatalf("the form came back blank:\n%s", screenText(m))
	}
}

func TestJoinFormAsksForAServer(t *testing.T) {
	m := newTestModel(t)
	m.networkDial = func(context.Context, string, string) (net.Conn, error) {
		t.Error("connected without a server")
		return nil, errors.New("refused")
	}
	openJoinForm(t, m, "  ")
	play(t, m, specialKey(tea.KeyEnter))
	if m.CurrentScreen() != ScreenJoinServer || !strings.Contains(screenText(m), "enter a server address") {
		t.Fatalf("screen %v:\n%s", m.CurrentScreen(), screenText(m))
	}
	// A bookmark form starts on the name, and goes to the server to say so.
	m.NavigateTo(ScreenBookmarks)
	play(t, m, BookmarkCreateMsg{})
	play(t, m, tea.PasteMsg{Content: "Spot"})
	play(t, m, specialKey(tea.KeyEnter))
	if m.CurrentScreen() != ScreenJoinServer || !strings.Contains(screenText(m), "enter a server address") {
		t.Fatalf("bookmark without a server: screen %v:\n%s", m.CurrentScreen(), screenText(m))
	}
	play(t, m, tea.PasteMsg{Content: "spot.example"})
	if s := m.joinServerScreen; s.name != "Spot" || s.server != "spot.example" {
		t.Fatalf("name %q, server %q, want typing to go to the server", s.name, s.server)
	}
}

func TestRetryingAConnectionSavesOneBookmark(t *testing.T) {
	m := newTestModel(t)
	m.prefs.Bookmarks = nil
	m.preferencesWriter = func(string, Settings) error { return nil }
	m.networkDial = func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("connection refused")
	}
	openJoinForm(t, m, "example.org:5500")
	m.joinServerScreen.saveBookmark = true
	for range 2 {
		play(t, m, specialKey(tea.KeyEnter))
		play(t, m, specialKey(tea.KeyEscape))
	}
	if len(m.prefs.Bookmarks) != 1 {
		t.Fatalf("bookmarks = %#v, want one", m.prefs.Bookmarks)
	}
}

func TestFormsSurviveAFailedSave(t *testing.T) {
	failSaves := func(m *Model) {
		m.width, m.height = 100, 50
		m.preferencesWriter = func(string, Settings) error { return errors.New("disk full") }
	}
	t.Run("settings", func(t *testing.T) {
		m := newTestModel(t)
		failSaves(m)
		play(t, m, HomeSettingsMsg{})
		play(t, m, tea.PasteMsg{Content: "carol"})
		play(t, m, specialKey(tea.KeyEnter))
		if m.CurrentScreen() != ScreenModal {
			t.Fatalf("screen = %v, want the error", m.CurrentScreen())
		}
		settleModal(m)
		play(t, m, specialKey(tea.KeyEscape))
		if text := screenText(m); m.CurrentScreen() != ScreenSettings || !strings.Contains(text, "carol") {
			t.Fatalf("settings after a failed save, screen %v:\n%s", m.CurrentScreen(), text)
		}
	})
	t.Run("bookmark", func(t *testing.T) {
		m := newTestModel(t)
		failSaves(m)
		m.prefs.Bookmarks = []Bookmark{{Name: "Spot", Addr: "spot.example:5500", Login: "guest"}}
		play(t, m, HomeBookmarksMsg{})
		play(t, m, keyPress("e"))
		play(t, m, specialKey(tea.KeyEnter))
		settleModal(m)
		play(t, m, specialKey(tea.KeyEscape))
		if text := screenText(m); m.CurrentScreen() != ScreenJoinServer || !strings.Contains(text, m.prefs.Bookmarks[0].Addr) {
			t.Fatalf("bookmark form after a failed save, screen %v:\n%s", m.CurrentScreen(), text)
		}
	})
}

func TestCtrlCDoesNotBreakForms(t *testing.T) {
	t.Run("agreement", func(t *testing.T) {
		m, session := newServerUITestModel(t)
		attachRecordingClient(m, session)
		play(t, m, SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: "Be nice."}})
		play(t, m, ctrlKey('c'))
		if text := screenText(m); !strings.Contains(text, "Agree") || !strings.Contains(text, "Disagree") {
			t.Fatalf("the agreement lost its buttons:\n%s", text)
		}
		settleModal(m)
		play(t, m, specialKey(tea.KeyEnter))
		if !session.agreementSubmitting {
			t.Fatal("Agree no longer works")
		}
	})
	forms := map[string]func(*Model, *ServerSession){
		"join":     func(m *Model, _ *ServerSession) { m.handleHomeJoinServerMsg() },
		"settings": func(m *Model, _ *ServerSession) { m.handleHomeSettingsMsg() },
		"compose": func(m *Model, s *ServerSession) {
			s.composeMessageScreen, _ = NewComposeMessageScreen(1, "alice", "", m)
			m.PushScreen(ScreenComposeMessage)
		},
		"article": func(m *Model, s *ServerSession) {
			s.newsArticlePostScreen, _ = NewNewsArticlePostScreen(nil, 0, "", m)
			m.PushScreen(ScreenNewsArticlePost)
		},
		"board post": func(m *Model, s *ServerSession) {
			s.legacyNewsPostScreen, _ = NewLegacyNewsPostScreen(m)
			m.PushScreen(ScreenLegacyNewsPost)
		},
		"bundle": func(m *Model, s *ServerSession) {
			s.newsBundleFormScreen, _ = NewNewsBundleFormScreen(nil, m)
			m.PushScreen(ScreenNewsBundleForm)
		},
		"category": func(m *Model, s *ServerSession) {
			s.newsCategoryFormScreen, _ = NewNewsCategoryFormScreen(nil, m)
			m.PushScreen(ScreenNewsCategoryForm)
		},
		"account": func(m *Model, s *ServerSession) {
			s.accountEditScreen, _ = NewAccountEditScreen(nil, s.userAccess, m)
			m.PushScreen(ScreenAccountEdit)
		},
		"chat subject": func(m *Model, s *ServerSession) {
			s.chatSubjectScreen, _ = NewChatSubjectScreen(1, "", m)
			m.PushScreen(ScreenChatSubject)
		},
	}
	for name, open := range forms {
		t.Run(name, func(t *testing.T) {
			m, session := newServerUITestModel(t)
			open(m, session)
			before, screen := screenText(m), m.visibleScreen()
			play(t, m, ctrlKey('c'))
			if m.visibleScreen() != screen {
				t.Fatalf("ctrl+c moved to screen %v", m.visibleScreen())
			}
			if len(m.toasts) != 1 || m.toasts[0].text != "ctrl+q quits" {
				t.Fatalf("toasts = %#v, want how to quit", m.toasts)
			}
			m.toasts = nil
			if after := screenText(m); after != before {
				t.Fatalf("ctrl+c changed the form:\n%s", after)
			}
		})
	}
}
