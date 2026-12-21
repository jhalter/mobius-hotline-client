package internal

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func newScrollbackTestScreen(t *testing.T) *ServerScreen {
	t.Helper()
	screen := NewServerScreen(newTestModel(t))
	screen.SetSize(100, 30)
	for i := 0; i < 60; i++ {
		screen.AddChatMessage(fmt.Sprintf("line %d", i))
	}
	return screen
}

func TestServerScreenFollowsChatAtBottom(t *testing.T) {
	screen := newScrollbackTestScreen(t)

	if screen.scrolledBack() {
		t.Fatal("chat did not follow new messages while at the bottom")
	}
	if screen.keys.JumpToLatest.Enabled() || !screen.keys.Disconnect.Enabled() {
		t.Fatal("esc should mean disconnect while at the bottom")
	}
	if view := ansi.Strip(screen.View().Content); strings.Contains(view, "Jump to latest") {
		t.Fatal("scrollback indicator shown while at the bottom")
	}
}

func TestServerScreenScrollbackIndicator(t *testing.T) {
	screen := newScrollbackTestScreen(t)
	plain := ansi.Strip(screen.View().Content)

	_, _ = screen.handleKeys(specialKey(tea.KeyPgUp))
	if !screen.scrolledBack() {
		t.Fatal("page up did not enter scrollback")
	}
	if !screen.keys.JumpToLatest.Enabled() || screen.keys.Disconnect.Enabled() {
		t.Fatal("esc should mean jump to latest while scrolled back")
	}
	view := ansi.Strip(screen.View().Content)
	if !strings.Contains(view, "Jump to latest (esc)") {
		t.Fatalf("view missing scrollback indicator: %q", view)
	}
	if lipgloss.Height(view) != lipgloss.Height(plain) {
		t.Fatalf("indicator changed view height: %d, want %d", lipgloss.Height(view), lipgloss.Height(plain))
	}
	pane := lipgloss.NewStyle().Width(40).Height(6).Border(lipgloss.RoundedBorder()).Render("chat")
	overlaid := screen.overlayScrollbackIndicator(pane)
	if lipgloss.Width(overlaid) != lipgloss.Width(pane) || lipgloss.Height(overlaid) != lipgloss.Height(pane) {
		t.Fatalf("indicator changed pane size: %dx%d, want %dx%d",
			lipgloss.Width(overlaid), lipgloss.Height(overlaid), lipgloss.Width(pane), lipgloss.Height(pane))
	}
	if tiny := "tiny"; screen.overlayScrollbackIndicator(tiny) != tiny {
		t.Fatal("indicator drawn over a pane too small to hold it")
	}

	offset := screen.chatViewport.YOffset()
	screen.AddChatMessage("new one")
	if got := screen.scrollbackIndicator(); got != "↓ 1 new message (esc)" {
		t.Fatalf("indicator = %q", got)
	}
	screen.AddChatMessage("new two")
	if view := ansi.Strip(screen.View().Content); !strings.Contains(view, "2 new messages (esc)") {
		t.Fatalf("view missing unread count: %q", view)
	}
	if screen.chatViewport.YOffset() != offset {
		t.Fatal("new messages moved the scrollback position")
	}
}

func TestServerScreenEscLeavesScrollbackBeforeDisconnecting(t *testing.T) {
	screen := newScrollbackTestScreen(t)
	_, _ = screen.handleKeys(specialKey(tea.KeyPgUp))
	screen.AddChatMessage("new")

	_, cmd := screen.handleKeys(keyPress("esc"))
	if cmd != nil {
		t.Fatalf("esc in scrollback returned %T, want no command", cmd())
	}
	if screen.scrolledBack() || screen.room().unread != 0 {
		t.Fatalf("esc left scrolledBack=%v unread=%d", screen.scrolledBack(), screen.room().unread)
	}
	if view := ansi.Strip(screen.View().Content); strings.Contains(view, "(esc)") && strings.Contains(view, "new message") {
		t.Fatal("indicator still shown after esc")
	}

	_, cmd = screen.handleKeys(keyPress("esc"))
	if cmd == nil {
		t.Fatal("esc at the bottom did not request disconnect")
	}
	if _, ok := cmd().(ServerDisconnectRequestedMsg); !ok {
		t.Fatalf("esc at the bottom returned %T", cmd())
	}
}

func TestServerScreenScrollingToBottomClearsUnread(t *testing.T) {
	screen := newScrollbackTestScreen(t)
	_, _ = screen.handleKeys(specialKey(tea.KeyPgUp))
	screen.AddChatMessage("new")

	_, _ = screen.handleKeys(specialKey(tea.KeyEnd))
	if screen.scrolledBack() || screen.room().unread != 0 || screen.keys.JumpToLatest.Enabled() {
		t.Fatalf("end left scrolledBack=%v unread=%d", screen.scrolledBack(), screen.room().unread)
	}
}

func TestServerScreenResizeKeepsChatPinnedToBottom(t *testing.T) {
	screen := newScrollbackTestScreen(t)

	screen.SetSize(60, 20)
	if screen.scrolledBack() {
		t.Fatal("shrinking the window pushed the chat into scrollback")
	}
}
