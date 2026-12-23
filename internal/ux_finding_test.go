package internal

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

// toasted reports whether a toast on screen contains text.
func toasted(m *Model, text string) bool {
	return slices.ContainsFunc(toastTexts(m), func(toast string) bool { return strings.Contains(toast, text) })
}

func TestEnterConnectsAtOnce(t *testing.T) {
	refuse := func(m *Model) *rejoinDialer {
		d := &rejoinDialer{}
		m.networkDial = d.dial
		return d
	}
	bookmarks := func(m *Model) {
		m.prefs.Bookmarks = []Bookmark{{Name: "Spot", Addr: "spot.example:5500", Login: "me", Password: "pw"}}
		play(t, m, HomeBookmarksMsg{})
	}
	tracker := func(m *Model) {
		m.trackerScreen = NewTrackerScreen([]hotline.ServerRecord{{Name: "Tracked", IP: netip.AddrFrom4([4]byte{10, 0, 0, 1}), Port: 5500}}, m)
		m.PushScreen(ScreenTracker)
	}
	for name, tc := range map[string]struct {
		open   func(*Model)
		screen Screen
		addr   string
	}{
		"bookmarks": {bookmarks, ScreenBookmarks, "spot.example:5500"},
		"tracker":   {tracker, ScreenTracker, "10.0.0.1:5500"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newTestModel(t)
			dialer := refuse(m)
			tc.open(m)
			play(t, m, specialKey(tea.KeyEnter))
			if got := dialer.dialled(); !slices.Equal(got, []string{tc.addr}) {
				t.Fatalf("enter dialled %v, want %s", got, tc.addr)
			}
			// The connection failed: its error is over the list.
			if m.CurrentScreen() != ScreenModal || m.PreviousScreen() != tc.screen {
				t.Fatalf("after a failure: history %v, want the error over %v", m.screenHistory, tc.screen)
			}
			settleModal(m)
			play(t, m, specialKey(tea.KeyEnter))

			play(t, m, keyPress("o"))
			if m.CurrentScreen() != ScreenJoinServer || m.joinServerScreen.server != tc.addr {
				t.Fatalf("o opened %v, want the form filled in", m.CurrentScreen())
			}
			play(t, m, specialKey(tea.KeyEscape))
			if m.CurrentScreen() != tc.screen {
				t.Fatalf("esc from the form went to %v", m.CurrentScreen())
			}
		})
	}
}

func TestTabMarks(t *testing.T) {
	other := func(m *Model) *ServerSession { return m.sessions[1] }
	bar := func(m *Model) string { return strings.Split(screenText(m), "\n")[0] }
	m := twoServers(t)
	quiet := bar(m)
	for _, msg := range []tea.Msg{
		userChangedMsg{user: hotline.User{ID: 9, Name: "carol"}},
		userDeletedMsg{userID: 9},
	} {
		play(t, m, SessionMsg{SessionID: other(m).ID, Msg: msg})
		if bar(m) != quiet {
			t.Fatalf("%T marked the tab: %s", msg, bar(m))
		}
	}
	play(t, m, SessionMsg{SessionID: other(m).ID, Msg: chatMsg{text: "carol: hello"}})
	chatty := bar(m)
	marks := map[string]string{"": quiet, "chat": chatty}
	for name, msg := range map[string]tea.Msg{
		"mention": chatMsg{text: "carol: hey tester"},
		"message": serverMsgMsg{from: "carol", text: "psst"},
	} {
		m := twoServers(t)
		play(t, m, SessionMsg{SessionID: other(m).ID, Msg: msg})
		// Ordinary chat after it doesn't hide it.
		play(t, m, SessionMsg{SessionID: other(m).ID, Msg: chatMsg{text: "carol: hello"}})
		if got := bar(m); got == quiet || got == chatty {
			t.Fatalf("a %s is marked like %v: %s", name, marks, got)
		}
		_ = m.switchToSession(1)
		_ = m.switchToSession(0)
		if bar(m) != quiet {
			t.Fatalf("visiting the tab kept its mark: %s", bar(m))
		}
	}
}

func TestQuickMenuReachesTransfersAndLogs(t *testing.T) {
	for label, screen := range map[string]Screen{"Transfers": ScreenTasks, "Logs": ScreenLogs} {
		m := twoServers(t)
		play(t, m, ctrlKey('k'))
		at := slices.IndexFunc(quickMenuItems, func(item struct {
			hotkey, label string
			msg           tea.Msg
		}) bool {
			return strings.Contains(item.label, label)
		})
		if at < 0 {
			t.Fatalf("the quick menu has no %s", label)
		}
		play(t, m, keyPress(quickMenuItems[at].hotkey))
		if m.CurrentScreen() != screen {
			t.Fatalf("%s opened %v", label, m.CurrentScreen())
		}
		play(t, m, specialKey(tea.KeyEscape))
		if m.CurrentScreen() != ScreenServerUI {
			t.Fatalf("esc from %s went to %v", label, m.CurrentScreen())
		}
	}
}

func TestServerHelpShowsTheMenuAndTransfers(t *testing.T) {
	m, session := newServerUITestModel(t)
	m.width = 140
	session.serverScreen.SetSize(140, 30)
	help := session.serverScreen.help.View(session.serverScreen.keys)
	if !strings.Contains(help, "ctrl+k") || !strings.Contains(help, "ctrl+t") {
		t.Fatalf("help = %q", help)
	}
}

func TestHomeSaysWhenThereIsNoName(t *testing.T) {
	m := newTestModel(t)
	m.homeScreen = NewHomeScreen(m)
	const note = "appear as"
	if strings.Contains(screenText(m), note) {
		t.Fatal("home asks for a name that is set")
	}
	for _, name := range []string{"", "unnamed"} {
		m.prefs.Username = name
		if !strings.Contains(screenText(m), note) {
			t.Fatalf("home doesn't mention the name %q", name)
		}
	}
}
