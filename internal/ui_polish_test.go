package internal

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// useTheme switches to a theme for one test and switches back afterwards.
func useTheme(t *testing.T, name string) {
	t.Helper()
	previous := style.CurrentTheme.Name
	style.SetTheme(name)
	t.Cleanup(func() { style.SetTheme(previous) })
}

func TestMentionsMatchWholeWordsIgnoringCase(t *testing.T) {
	cases := []struct {
		message, user string
		want          bool
	}{
		{"hey Tester, look", "tester", true},
		{"tester!", "tester", true},
		{"testers unite", "tester", false},
		{"contester", "tester", false},
		{"ping j.doe now", "j.doe", true},
		{"anything", "  ", false},
	}
	for _, c := range cases {
		if got := mentions(c.message, c.user); got != c.want {
			t.Errorf("mentions(%q, %q) = %v, want %v", c.message, c.user, got, c.want)
		}
	}
}

func TestChatClassifiesMentionsBroadcastsAndOwnLines(t *testing.T) {
	m, session := newServerUITestModel(t)
	cases := []struct {
		text string
		want chatKind
	}{
		{"         alice:  hi tester", chatMention},
		{"        tester:  I am tester", chatSpeech}, // your own line
		{"           bob:  hello all", chatSpeech},
		{" <<< Server going down at noon >>>", chatBroadcast},
	}
	for _, c := range cases {
		if got := m.addChatMessage(session, c.text); got != c.want {
			t.Errorf("addChatMessage(%q) = %v, want %v", c.text, got, c.want)
		}
	}
}

func TestMentionGetsGutterBarAndTint(t *testing.T) {
	m, session := newServerUITestModel(t)
	m.now = time.Date(2026, 1, 2, 9, 30, 0, 0, time.UTC)
	m.addChatMessage(session, "alice: morning tester")
	m.addChatMessage(session, "bob: morning all")
	screen := session.serverScreen

	if got := ansi.Strip(screen.chatGutter[0]); got != "09:30▌" {
		t.Fatalf("mention gutter = %q", got)
	}
	if got := ansi.Strip(screen.chatGutter[1]); got != "09:30 " {
		t.Fatalf("plain gutter = %q", got)
	}
	lines := strings.Split(screen.chatContent, "\n")
	if !strings.HasPrefix(lines[0], ansi.Style{}.BackgroundColor(style.MentionBackground).String()) {
		t.Fatalf("mention line is not tinted: %q", lines[0])
	}
	if strings.Contains(lines[1], ansi.Style{}.BackgroundColor(style.MentionBackground).String()) {
		t.Fatalf("plain line is tinted: %q", lines[1])
	}
	if w := ansi.StringWidth(lines[0]); w != screen.chatWrapWidth() {
		t.Fatalf("tinted line is %d wide, want the wrap width %d", w, screen.chatWrapWidth())
	}
}

func TestMentionOutOfViewShowsToastAndRings(t *testing.T) {
	m, active := newServerUITestModel(t)
	bells := 0
	m.bell = func() tea.Cmd { bells++; return nil }
	m.prefs.EnableBell = true
	m.focusReported = true // focused, so ordinary chat doesn't ring

	_ = m.reduceChatMessage(active, chatMsg{text: "alice: plain line"})
	_ = m.reduceChatMessage(active, chatMsg{text: "alice: hi tester"})
	if len(m.toasts) != 0 || bells != 0 {
		t.Fatalf("mention in view made %d toasts and %d bells", len(m.toasts), bells)
	}

	background := newTestSession("bg")
	background.DisplayName = "Other Place"
	background.serverScreen = NewServerScreen(m)
	m.sessions = append(m.sessions, background)
	if cmd := m.reduceChatMessage(background, chatMsg{text: "carol: tester, you there?"}); cmd == nil {
		t.Fatal("mention in a background tab returned no toast command")
	}
	if len(m.toasts) != 1 || m.toasts[0].kind != toastMention ||
		m.toasts[0].text != "carol mentioned you on Other Place" || bells != 1 || !background.hasUnreadActivity {
		t.Fatalf("toasts %#v, bells %d, unread %v", m.toasts, bells, background.hasUnreadActivity)
	}
}

func TestBroadcastDrawsAsRaisedBanner(t *testing.T) {
	m, session := newServerUITestModel(t)
	m.addChatMessage(session, " <<< Welcome to the server >>>")
	screen := session.serverScreen
	plain := ansi.Strip(screen.chatContent)
	if strings.Contains(plain, "<<<") || !strings.Contains(plain, "✦ SERVER  Welcome to the server") {
		t.Fatalf("broadcast = %q", plain)
	}
	raised := ansi.Style{}.BackgroundColor(style.CurrentTheme.BackgroundRaised).String()
	if !strings.HasPrefix(screen.chatContent, raised) || !strings.HasSuffix(ansi.Strip(screen.chatGutter[0]), "▌") {
		t.Fatalf("broadcast is not drawn as a banner: %q / %q", screen.chatContent, screen.chatGutter[0])
	}
}

func TestDayDividersMarkNewDays(t *testing.T) {
	m, session := newServerUITestModel(t)
	screen := session.serverScreen
	day1 := time.Date(2026, 3, 9, 23, 58, 0, 0, time.UTC)
	m.now = day1
	m.addChatMessage(session, "alice: late night")
	m.addChatMessage(session, "bob: still here")
	m.now = day1.Add(5 * time.Minute)
	m.addChatMessage(session, "alice: past midnight")

	lines := strings.Split(strings.TrimSuffix(ansi.Strip(screen.chatContent), "\n"), "\n")
	if len(lines) != 4 || !strings.Contains(lines[2], " Today ") || !strings.HasPrefix(lines[2], "─") {
		t.Fatalf("chat lines = %q", lines)
	}
	if len(screen.chatGutter) != 4 || strings.TrimSpace(ansi.Strip(screen.chatGutter[2])) != "" {
		t.Fatalf("divider gutter = %q", screen.chatGutter)
	}

	// The next day the same divider reads Yesterday.
	_, _ = m.handleClockTick(clockTickMsg(day1.Add(48 * time.Hour)))
	if !strings.Contains(ansi.Strip(screen.chatContent), " Yesterday ") {
		t.Fatalf("divider not relabeled at midnight: %q", ansi.Strip(screen.chatContent))
	}
	if got := dayLabel(time.Date(2025, 7, 4, 12, 0, 0, 0, time.UTC), day1); got != "Friday, July 4, 2025" {
		t.Fatalf("older day label = %q", got)
	}
}

func TestChatInputUsesTerminalCursor(t *testing.T) {
	m, session := newServerUITestModel(t)
	session.serverScreen.chatInput.SetValue("hi")
	session.serverScreen.chatInput.CursorEnd()

	view := m.View()
	if view.Cursor == nil {
		t.Fatal("focused chat input has no terminal cursor")
	}
	if view.Cursor.Shape != tea.CursorBar || !view.Cursor.Blink {
		t.Fatalf("cursor = %+v, want a blinking bar", view.Cursor)
	}
	row := strings.Split(ansi.Strip(view.Content), "\n")[view.Cursor.Y]
	before := ansi.Cut(row, 0, view.Cursor.X)
	if !strings.HasSuffix(before, "❯ hi") {
		t.Fatalf("cursor at %d,%d sits after %q", view.Cursor.X, view.Cursor.Y, before)
	}

	// Dialogs and the user list take the cursor away.
	session.serverScreen.setFocusOnUserList(true)
	if m.View().Cursor != nil {
		t.Fatal("cursor shown while the user list has focus")
	}
}

func TestToastsSlideInAndOutWithoutWideningTheView(t *testing.T) {
	m := newTestModel(t)
	_ = m.pushToast(toastInfo, "Sliding in")
	if m.toasts[0].offset <= 0 || !m.toastsAnimating {
		t.Fatalf("new toast starts at offset %v, animating %v", m.toasts[0].offset, m.toastsAnimating)
	}
	for !m.toasts[0].settled() {
		_, _ = m.Update(toastFrameMsg{})
		for _, line := range strings.Split(m.View().Content, "\n") {
			if w := ansi.StringWidth(line); w > m.width {
				t.Fatalf("a sliding toast widened a line to %d", w)
			}
		}
	}
	settleToasts(t, m)
	if m.toasts[0].offset != 0 || !strings.Contains(ansi.Strip(m.View().Content), "Sliding in") {
		t.Fatalf("toast rests at offset %v", m.toasts[0].offset)
	}

	_, _ = m.Update(toastFadeMsg{id: m.toasts[0].id})
	settleToasts(t, m)
	if strings.Contains(ansi.Strip(m.View().Content), "Sliding in") {
		t.Fatal("faded toast is still on screen")
	}
}

func TestConnectingChecklistAdvances(t *testing.T) {
	m := newTestModel(t)
	m.NavigateTo(ScreenJoinServer)
	_ = m.handleJoinServerConnectMsg(JoinServerConnectMsg{Name: "Spot", Addr: "spot:5600", TLS: true})
	view := ansi.Strip(m.loadingScreen.View().Content)
	if !strings.Contains(view, "Connecting") || !strings.Contains(view, "Reach Spot over TLS") ||
		!strings.Contains(view, "○  Log in as tester") {
		t.Fatalf("checklist = %q", view)
	}

	m.loadingScreen.CompleteStep()
	view = ansi.Strip(m.loadingScreen.View().Content)
	if !strings.Contains(view, "✓  Reach Spot over TLS") || strings.Contains(view, "○") {
		t.Fatalf("checklist after the first step = %q", view)
	}
}

func TestErrorDialogUsesErrorColorsAndOneIcon(t *testing.T) {
	m := newTestModel(t)
	for _, title := range []string{"Connection Error", "✖ Error"} {
		view := ansi.Strip(NewModalScreen(ModalTypeError, title, "it broke", nil, m).View().Content)
		if strings.Count(view, "✖") != 1 {
			t.Fatalf("error dialog %q = %q", title, view)
		}
	}
}

func TestThemesSwitchAndRestyleOpenScreens(t *testing.T) {
	useTheme(t, "Hotline")
	if !style.SetTheme("platinum") || style.CurrentTheme.Name != "Platinum" || style.CurrentTheme.Dark {
		t.Fatal("Platinum theme not selected by name")
	}
	if style.SetTheme("no such theme") || style.CurrentTheme.Name != "Hotline" {
		t.Fatal("unknown theme did not fall back to Hotline")
	}

	m, session := newServerUITestModel(t)
	m.preferencesWriter = func(string, Settings) error { return nil }
	m.PushScreen(ScreenSettings)
	_, _ = m.handleSettingsSavedMsg(SettingsSavedMsg{Username: "tester", Theme: "Catppuccin"})
	finishPreferenceSaves(t, m)
	if m.prefs.Theme != "Catppuccin" || style.CurrentTheme.Name != "Catppuccin" {
		t.Fatalf("saved theme %q, current %q", m.prefs.Theme, style.CurrentTheme.Name)
	}
	if got := session.serverScreen.chatInput.Styles().Cursor.Color; got != style.CatppuccinTheme.Highlight {
		t.Fatalf("chat cursor color %v was not restyled", got)
	}
	if session.serverScreen.help.Styles.ShortKey.GetForeground() != style.CatppuccinTheme.Accent {
		t.Fatal("server help was not restyled")
	}

	// Saving without a theme keeps the current one.
	m.PushScreen(ScreenSettings)
	_, _ = m.handleSettingsSavedMsg(SettingsSavedMsg{Username: "tester"})
	finishPreferenceSaves(t, m)
	if m.prefs.Theme != "Catppuccin" {
		t.Fatalf("theme changed to %q", m.prefs.Theme)
	}
}

func TestEveryThemeRendersTheServerScreen(t *testing.T) {
	for _, name := range style.ThemeNames() {
		t.Run(name, func(t *testing.T) {
			useTheme(t, name)
			m, session := newServerUITestModel(t)
			session.serverScreen.SetSize(m.width, m.height-m.TabBarHeight())
			m.addChatMessage(session, "alice: hello tester")
			view := m.View()
			if lipgloss.Width(view.Content) > m.width || !strings.Contains(ansi.Strip(view.Content), "alice:") {
				t.Fatalf("%s server screen did not render", name)
			}
		})
	}
}

func TestComposeTitleSitsAtTheTopAndCounterNearsTheLimit(t *testing.T) {
	m := newTestModel(t)
	m.width, m.height = 90, 24
	screen, _ := NewComposeMessageScreen([2]byte{0, 1}, "Halcyon", "", m)
	lines := strings.Split(ansi.Strip(screen.View().Content), "\n")
	for i, line := range lines {
		if strings.Contains(line, "╭") {
			if !strings.Contains(line, "╭─ Message to Halcyon ─") {
				t.Fatalf("title is not set into the top border: %q", line)
			}
			if !strings.Contains(lines[i+1], "Write a message") {
				t.Fatalf("the message box is not on the first row inside the border: %q", lines[i+1])
			}
			break
		}
	}

	counter := func() string {
		return ansi.Strip(screen.View().Content)
	}
	screen.message = strings.Repeat("a", messageCountFrom-1)
	if strings.Contains(counter(), "/1000") {
		t.Fatal("counter shown well before the limit")
	}
	screen.message = strings.Repeat("é", messageCountFrom)
	if !strings.Contains(counter(), "900/1000") {
		t.Fatal("counter missing near the limit")
	}
	screen.message = strings.Repeat("a", messageCharLimit)
	if !strings.Contains(screen.charCounter(), ansi.Style{}.ForegroundColor(style.CurrentTheme.Error).String()) {
		t.Fatalf("counter at the limit is not in the error color: %q", screen.charCounter())
	}

	if untitled, _ := NewComposeMessageScreen([2]byte{0, 1}, "", "", m); untitled.title() != "New Message" {
		t.Fatalf("title without a name = %q", untitled.title())
	}
}

func TestComposeCounterFollowsTyping(t *testing.T) {
	m := newTestModel(t)
	screen, _ := NewComposeMessageScreen([2]byte{0, 1}, "Halcyon", "", m)
	_, _ = screen.Update(tea.PasteMsg{Content: strings.Repeat("x", 950)})
	if screen.message != strings.Repeat("x", 950) || !strings.Contains(ansi.Strip(screen.charCounter()), "950/1000") {
		t.Fatalf("message %d long, counter %q", len(screen.message), ansi.Strip(screen.charCounter()))
	}
}

func TestSettingsToggleButtonsLineUp(t *testing.T) {
	m := newTestModel(t)
	// Room for the whole form, whose last toggle used to be cut off.
	m.width, m.height = 100, 50
	screen, _ := NewSettingsScreen(m.prefs, m)
	var columns []int
	for _, line := range strings.Split(ansi.Strip(screen.form.View()), "\n") {
		if fields := strings.Fields(line); len(fields) == 2 && fields[0] == "On" && fields[1] == "Off" {
			columns = append(columns, strings.Index(line, "On"))
		}
	}
	if len(columns) != 4 {
		t.Fatalf("found %d rows of On/Off buttons, want 4:\n%s", len(columns), ansi.Strip(screen.form.View()))
	}
	for _, column := range columns {
		if column != columns[0] {
			t.Fatalf("toggle buttons start at columns %v, want one column", columns)
		}
	}
}

func TestEmptyNewsSaysNoItemsOnce(t *testing.T) {
	m := newTestModel(t)
	screen := NewNewsScreen(m)
	if n := strings.Count(ansi.Strip(screen.View().Content), "No items"); n != 1 {
		t.Fatalf("empty news says No items %d times", n)
	}
	screen.SetCategories(nil)
	if n := strings.Count(ansi.Strip(screen.View().Content), "No items"); n != 1 {
		t.Fatalf("news with no categories says No items %d times", n)
	}
	// A filled list is a table: its column header replaces the item count.
	screen.SetCategories([]newsItem{{name: "General"}})
	view := ansi.Strip(screen.View().Content)
	if !strings.Contains(view, "Name") || !strings.Contains(view, "Kind") || !strings.Contains(view, "Category") {
		t.Fatalf("news with a category does not show it as a table:\n%s", view)
	}
}
