package internal

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func homeCmdMsg(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	if cmd == nil {
		return nil
	}
	return cmd()
}

func TestHomeMenuArrowsAndEnter(t *testing.T) {
	screen := &HomeScreen{welcomeBanner: "HOTLINE"}
	screen.SetSize(100, 30)
	press := func(code rune) tea.Msg {
		_, cmd := screen.Update(tea.KeyPressMsg{Code: code})
		return homeCmdMsg(t, cmd)
	}
	if msg := press(tea.KeyEnter); !reflect.DeepEqual(msg, HomeJoinServerMsg{}) {
		t.Fatalf("enter on the first entry = %#v", msg)
	}
	press(tea.KeyDown)
	press(tea.KeyDown)
	if msg := press(tea.KeyEnter); !reflect.DeepEqual(msg, HomeTrackerMsg{}) {
		t.Fatalf("enter after two downs = %#v", msg)
	}
	press(tea.KeyUp)
	press(tea.KeyUp)
	press(tea.KeyUp)
	if msg := press(tea.KeyEnter); !reflect.DeepEqual(msg, HomeQuitMsg{}) {
		t.Fatalf("up from the top did not wrap to Quit: %#v", msg)
	}
	if line := homeLineWith(t, screen, "Quit"); !strings.Contains(line, "❯") {
		t.Fatalf("cursor is not on Quit: %q", line)
	}
	// Hotkeys still act straight away and move the cursor.
	_, cmd := screen.Update(tea.KeyPressMsg{Code: 'b', Text: "b"})
	if msg := homeCmdMsg(t, cmd); !reflect.DeepEqual(msg, HomeBookmarksMsg{}) || screen.selected != 1 {
		t.Fatalf("b = %#v, cursor %d", msg, screen.selected)
	}
}

func homeLineWith(t *testing.T, screen *HomeScreen, label string) string {
	t.Helper()
	for _, line := range strings.Split(ansi.Strip(screen.View().Content), "\n") {
		if strings.Contains(line, label) {
			return line
		}
	}
	t.Fatalf("no %q on the home screen", label)
	return ""
}

func TestHomeMenuClicks(t *testing.T) {
	m := newTestModel(t)
	m.welcomeBanner = "HOTLINE"
	m.homeScreen = NewHomeScreen(m)
	m.homeScreen.SetSize(m.width, m.height)
	lines := strings.Split(ansi.Strip(m.View().Content), "\n")
	for i, entry := range homeMenuEntries {
		for y, line := range lines {
			at := strings.Index(line, entry.label)
			if at < 0 {
				continue
			}
			// Click the keycap, left of the label.
			x := ansi.StringWidth(line[:at]) - 4
			_, cmd := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			if msg := homeCmdMsg(t, cmd); !reflect.DeepEqual(msg, entry.msg) || m.homeScreen.selected != i {
				t.Fatalf("clicking %s = %#v, cursor %d", entry.label, msg, m.homeScreen.selected)
			}
			// Far off to the side of the row does nothing.
			if _, cmd := m.Update(tea.MouseClickMsg{X: 0, Y: y, Button: tea.MouseLeft}); cmd != nil {
				t.Fatalf("a click at the window's edge on %s's row did something", entry.label)
			}
		}
	}
	// A right click does nothing.
	y := 0
	for row, line := range lines {
		if strings.Contains(line, "Settings") {
			y = row
		}
	}
	if _, cmd := m.Update(tea.MouseClickMsg{X: m.width / 2, Y: y, Button: tea.MouseRight}); cmd != nil {
		t.Fatal("a right click chose an entry")
	}
}
