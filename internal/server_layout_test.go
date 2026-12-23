package internal

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// serverLayoutModel is a server screen laid out in a width × height window,
// as the program lays it out.
func serverLayoutModel(t *testing.T, width, height int) (*Model, *ServerSession) {
	t.Helper()
	m, session := newServerUITestModel(t)
	m.imageCellsKnown = false // no banner
	_, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return m, session
}

// rows is the window as plain text, one string per row.
func rows(m *Model) []string {
	return strings.Split(ansi.Strip(m.View().Content), "\n")
}

func TestServerScreenFillsTheWindowWithAlignedColumns(t *testing.T) {
	for _, withTransfer := range []bool{false, true} {
		m, session := serverLayoutModel(t, 110, 30)
		if withTransfer {
			m.taskManager.Add(&Task{ID: "a", FileName: "song.mp3", Status: TaskActive, TotalBytes: 10, TransferredBytes: 5})
			m.taskProgress["a"] = newTaskProgress(20)
		}
		for _, failed := range []bool{false, true} {
			if failed {
				session.serverScreen.restoreFailedChat(hotline.ChatID(0), "hi", "send failed")
			}
			lines := rows(m)
			if len(lines) != 30 {
				t.Fatalf("transfer %v, error %v: %d rows in a 30-row window", withTransfer, failed, len(lines))
			}
			// The rows above the help line hold both columns: every one is
			// full width, and the last ends both panes together.
			chrome := 1 // the help line
			if failed {
				chrome = 2 // the error line sits under both columns
			}
			last := lines[len(lines)-chrome-1]
			if !strings.HasPrefix(last, "╰") || !strings.HasSuffix(last, "╯╰"+strings.Repeat("─", session.serverScreen.userPaneWidth())+"╯") {
				t.Fatalf("transfer %v, error %v: columns end on different rows: %q", withTransfer, failed, last)
			}
			for i, line := range lines[1 : len(lines)-chrome] {
				if w := ansi.StringWidth(line); w != 110 {
					t.Fatalf("transfer %v, error %v: row %d is %d wide: %q", withTransfer, failed, i+1, w, line)
				}
			}
			if got := strings.Contains(strings.Join(lines, "\n"), "Transfers"); got != withTransfer {
				t.Fatalf("transfers box shown = %v with transfer %v", got, withTransfer)
			}
		}
	}
}

func TestChatSitsAtTheBottomOfItsPane(t *testing.T) {
	m, session := serverLayoutModel(t, 100, 30)
	m.addChatMessage(session, "alice: first")
	m.addChatMessage(session, "bob: second")
	lines := rows(m)
	at := map[string]int{}
	for i, line := range lines {
		for _, text := range []string{"alice: first", "bob: second", "Send a message"} {
			if strings.Contains(line, text) {
				at[text] = i
			}
		}
	}
	// The latest message sits over a blank line, the pane's bottom border and
	// the input box's top border.
	if at["alice: first"] != at["bob: second"]-1 || at["Send a message"]-at["bob: second"] != 4 {
		t.Fatalf("chat rows %v:\n%s", at, strings.Join(lines, "\n"))
	}
	if !session.serverScreen.chatViewport.AtBottom() {
		t.Fatal("padded chat is not at the bottom")
	}
}

func TestUserPaneWidensInWideWindows(t *testing.T) {
	for _, c := range []struct{ window, pane int }{{80, 25}, {120, 30}, {200, 36}} {
		if got := userPaneWidthFor(c.window); got != c.pane {
			t.Fatalf("user pane in a %d-column window is %d wide, want %d", c.window, got, c.pane)
		}
	}
	m, session := serverLayoutModel(t, 120, 30)
	name := "Halcyon (Mobius Client)"
	session.serverScreen.SetUserList([]hotline.User{{ID: 1, Name: name, Flags: 0}})
	if view := strings.Join(rows(m), "\n"); !strings.Contains(view, name) {
		t.Fatalf("%q was cut short:\n%s", name, view)
	}
}

// hueSat is the hue in degrees and saturation of c.
func hueSat(c color.Color) (hue, sat float64) {
	r, g, b, _ := c.RGBA()
	rf, gf, bf := float64(r)/0xffff, float64(g)/0xffff, float64(b)/0xffff
	hi, lo := max(rf, gf, bf), min(rf, gf, bf)
	if hi == 0 || hi == lo {
		return 0, 0
	}
	d := hi - lo
	switch hi {
	case rf:
		hue = 60 * (gf - bf) / d
	case gf:
		hue = 60 * ((bf-rf)/d + 2)
	default:
		hue = 60 * ((rf-gf)/d + 4)
	}
	if hue < 0 {
		hue += 360
	}
	return hue, d / hi
}

func isRed(c color.Color) bool {
	hue, sat := hueSat(c)
	return sat > 0.35 && (hue >= 340 || hue <= 15)
}

func TestAdminsAreBoldRedAndOtherUsersAreNotRed(t *testing.T) {
	for _, theme := range style.Themes {
		t.Run(theme.Name, func(t *testing.T) {
			useTheme(t, theme.Name)
			admin := userNameStyle(hotline.User{Name: "boss", Flags: hotline.UserFlagAdmin})
			if !isRed(admin.GetForeground()) || !admin.GetBold() {
				t.Fatalf("admin name is %v, bold %v", admin.GetForeground(), admin.GetBold())
			}
			for _, nick := range style.CurrentTheme.NickColors {
				if isRed(nick) {
					t.Fatalf("nick color %v is red, the admin color", nick)
				}
			}
			user := userNameStyle(hotline.User{Name: "pal", Flags: 0})
			if fg := user.GetForeground(); isRed(fg) || fg == (lipgloss.NoColor{}) {
				t.Fatalf("user name is %v", user.GetForeground())
			}
			other := userNameStyle(hotline.User{Name: "someone else", Flags: 0})
			if other.GetForeground() != user.GetForeground() {
				t.Fatalf("users have different colors: %v and %v", user.GetForeground(), other.GetForeground())
			}
			away := userNameStyle(hotline.User{Name: "pal", Flags: hotline.UserFlagAway})
			awayAdmin := userNameStyle(hotline.User{Name: "boss", Flags: hotline.UserFlagAdmin | hotline.UserFlagAway})
			if user.GetFaint() || admin.GetFaint() || !away.GetFaint() || !awayAdmin.GetFaint() || !isRed(awayAdmin.GetForeground()) {
				t.Fatal("only away users should be dimmed, and an away admin should stay red")
			}
		})
	}
}

// The flag bits are the protocol's: a server sends 1 for away and 2 for admin.
func TestUserNameStyleReadsTheWireFlagBits(t *testing.T) {
	for _, tt := range []struct {
		name        string
		flags       uint16
		away, admin bool
	}{
		{"no flags", 0, false, false},
		{"away", 1, true, false},
		{"admin", 2, false, true},
		{"away admin", 3, true, true},
		{"refuses private messages", 4, false, false},
		{"refuses private chat", 8, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := userNameStyle(hotline.User{Name: "pal", Flags: hotline.UserFlags(tt.flags)})
			admin := got.GetForeground() == style.AdminUserStyle.GetForeground()
			if got.GetFaint() != tt.away || admin != tt.admin {
				t.Fatalf("flags %d: dimmed %v, admin color %v; want %v, %v", tt.flags, got.GetFaint(), admin, tt.away, tt.admin)
			}
		})
	}
}
