package style

import (
	"image/color"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestGradientKeepsTextAndGraphemes(t *testing.T) {
	if got := Gradient(lipgloss.NewStyle(), "", color.Black, color.White); got != "" {
		t.Fatalf("empty gradient = %q", got)
	}
	for _, text := range []string{"A", "Hotline", "A界👍🏽"} {
		got := Gradient(lipgloss.NewStyle(), text, color.Black, color.White)
		if ansi.Strip(got) != text {
			t.Fatalf("Gradient(%q) text = %q", text, ansi.Strip(got))
		}
	}
	if got := ansi.Strip(GradientTitle("Files")); got != "Files" {
		t.Fatalf("GradientTitle text = %q", got)
	}
}

func TestHotlineBannerPreservesLayoutAndSweepsGlint(t *testing.T) {
	art := " /\\ \n/__\\\n▒▒▒▒"
	glinted := 0
	for phase := range 200 {
		got := HotlineBanner(art, phase)
		if ansi.Strip(got) != art {
			t.Fatalf("phase %d changed the art: %q", phase, ansi.Strip(got))
		}
		if got != HotlineBanner(art, 0) {
			glinted++
		}
	}
	// The glint passes, then rests off the art for a while.
	if glinted == 0 || glinted == 199 {
		t.Fatalf("%d of 199 frames differ from the resting frame", glinted)
	}
}

func TestCometBorderRunsAroundTheBox(t *testing.T) {
	same := func(a, b color.Color) bool {
		ar, ag, ab, _ := a.RGBA()
		br, bg, bb, _ := b.RGBA()
		return ar>>8 == br>>8 && ag>>8 == bg>>8 && ab>>8 == bb>>8
	}
	for _, size := range [][2]int{{20, 5}, {70, 25}} {
		colors := CometBorder(size[0], size[1], 0)
		n := len(colors)
		if n != (size[0]+size[1]+2)*2 {
			t.Fatalf("got %d colors, want one per border cell", n)
		}
		// The cell just ahead of each head is at rest.
		head, resting := colors[0], colors[1]
		if same(head, resting) || !same(colors[n/2], head) || !same(colors[n/2+1], resting) {
			t.Fatal("comet heads are not half a lap apart, trailing backwards")
		}
		// A quarter of the way through the lap, the heads have gone a
		// quarter of the way round, whatever the box's size.
		moved := CometBorder(size[0], size[1], cometLap/4)
		at := (cometLap / 4) * n / cometLap
		if !same(moved[at], head) || same(moved[0], head) {
			t.Fatalf("%v box: heads not a quarter lap on", size)
		}
		if lap := CometBorder(size[0], size[1], cometLap); !same(lap[0], head) {
			t.Fatal("comets are not back at the start after a lap")
		}
	}
}

func TestNickColorIsStable(t *testing.T) {
	if NickColor("alice") != NickColor(" alice ") {
		t.Fatal("nick color depends on surrounding whitespace")
	}
	seen := map[color.Color]bool{}
	for _, name := range []string{"alice", "bob", "carol", "dave", "erin", "frank"} {
		seen[NickColor(name)] = true
	}
	if len(seen) < 2 {
		t.Fatal("nick colors are not spread across the palette")
	}
}

func TestBackdropAndDialogRendering(t *testing.T) {
	styled := lipgloss.NewStyle().Bold(true).Render("hello") + "\nworld"
	backdrop := Backdrop(styled, 8)
	if got := ansi.Strip(backdrop); got != "hello   \nworld   " {
		t.Fatalf("Backdrop text = %q, want each line filled to the width", got)
	}
	if !strings.Contains(backdrop, "48;2;") {
		t.Fatal("Backdrop has no background color")
	}
	dialog := ansi.Strip(RenderDialog("Title", "Body"))
	if !strings.Contains(dialog, "Title") || !strings.Contains(dialog, "Body") || !strings.Contains(dialog, "╭") {
		t.Fatalf("RenderDialog = %q", dialog)
	}
	view := ansi.Strip(RenderSubscreen(40, 10, "Title", "Body"))
	if !strings.Contains(view, "Title") || !strings.Contains(view, "Body") {
		t.Fatalf("RenderSubscreen omitted content: %q", view)
	}
	if NewHelp().Width() != 0 {
		t.Fatal("new help has a width")
	}
}

// greensIn returns the green channel of every true-color foreground in s.
func greensIn(s string) []int {
	var greens []int
	for _, m := range regexp.MustCompile(`38;2;(\d+);(\d+);(\d+)`).FindAllStringSubmatch(s, -1) {
		g, _ := strconv.Atoi(m[2])
		greens = append(greens, g)
	}
	return greens
}

// x/ansi writes a 16-bit channel below 256 as if it were 8-bit, so a blend
// with a nearly-zero channel showed stray bright values: fading from deep
// red toward a red with a little green turned the first cells olive. Gradient
// borders and blends round to 8 bits first, so no green above the stops'
// can appear.
func TestGradientsHaveNoStrayChannels(t *testing.T) {
	deep, red := lipgloss.Color("#C4001A"), lipgloss.Color("#E8202A") // green 0 and 32
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder())
	for _, size := range []int{5, 40, 120} {
		content := strings.Repeat(strings.Repeat("x", size)+"\n", size/3+1)
		greens := greensIn(RenderGradientBorder(box, content, deep, red, deep))
		if len(greens) == 0 {
			t.Fatal("no gradient colors rendered")
		}
		for _, g := range greens {
			if g > 32 {
				t.Fatalf("size %d: gradient between greens 0 and 32 emitted green %d", size, g)
			}
		}
	}
	for _, c := range Blend(300, deep, red) {
		if _, g, _, _ := c.RGBA(); g>>8 > 32 {
			t.Fatalf("Blend produced a stray green channel: %v", c)
		}
	}
}

func TestTintKeepsBackgroundAfterResets(t *testing.T) {
	bg := lipgloss.Color("#223344")
	on := ansi.Style{}.BackgroundColor(bg).String()
	line := lipgloss.NewStyle().Bold(true).Render("alice:") + " hi"
	got := Tint(line, bg, 12)
	if ansi.Strip(got) != "alice: hi   " {
		t.Fatalf("tinted text = %q", ansi.Strip(got))
	}
	if !strings.HasPrefix(got, on) || !strings.Contains(got, "\x1b[m"+on+" hi") {
		t.Fatalf("background not restored after the reset: %q", got)
	}
}

func TestSubscreenTitleSitsInTheTopBorder(t *testing.T) {
	panel := RenderSubscreen(80, 24, "Files › Music", "one\ntwo")
	lines := strings.Split(ansi.Strip(panel), "\n")
	if !strings.HasPrefix(lines[0], "╭─ Files › Music ─") || !strings.HasSuffix(lines[0], "─╮") {
		t.Fatalf("top border = %q, want the title set into it", lines[0])
	}
	// The padding row comes next, then the content: no title row inside.
	if strings.TrimSpace(strings.Trim(lines[1], "│")) != "" || !strings.Contains(lines[2], "one") {
		t.Fatalf("panel rows = %q", lines[:3])
	}
	for i, line := range lines {
		if ansi.StringWidth(line) != ansi.StringWidth(lines[0]) {
			t.Fatalf("row %d is %d wide, want %d: %q", i, ansi.StringWidth(line), ansi.StringWidth(lines[0]), line)
		}
	}

	// Content narrower than the title widens the panel to hold it.
	narrow := strings.Split(ansi.Strip(RenderSubscreen(80, 24, "A Longer Title", "x")), "\n")
	if !strings.Contains(narrow[0], "─ A Longer Title ─") {
		t.Fatalf("narrow panel's top border = %q", narrow[0])
	}

	// A title too long for the window is cut short and keeps the corner.
	long := strings.Split(ansi.Strip(RenderSubscreen(30, 24, strings.Repeat("Title ", 20), "x")), "\n")
	if !strings.Contains(long[0], "…") || !strings.HasSuffix(long[0], "─╮") || ansi.StringWidth(long[0]) > 30 {
		t.Fatalf("long title's top border = %q", long[0])
	}
}

func TestDialogTitleSitsInTheTopBorder(t *testing.T) {
	for name, c := range map[string]struct {
		dialog, title string
	}{
		"dialog":            {RenderDialog("Quick Menu", "a line wider than the title"), "Quick Menu"},
		"error":             {RenderErrorDialog("Connection Error", "a line wider than the title"), "✖ Connection Error"},
		"title is wider":    {RenderDialog("A Much Longer Title", "x"), "A Much Longer Title"},
		"name with a break": {RenderDialog("Private Message from a\nb\tc", "x"), "Private Message from a b c"},
	} {
		lines := strings.Split(ansi.Strip(c.dialog), "\n")
		if !strings.HasPrefix(lines[0], "╭─ "+c.title+" ─") || !strings.HasSuffix(lines[0], "─╮") {
			t.Errorf("%s: top border = %q, want the title set into it", name, lines[0])
		}
		// The border, a row of padding, the content, then the same again.
		if len(lines) != 5 {
			t.Errorf("%s: %d rows, want no title row inside", name, len(lines))
		}
		for i, line := range lines {
			if ansi.StringWidth(line) != ansi.StringWidth(lines[0]) {
				t.Errorf("%s: row %d is %d wide, want %d: %q", name, i, ansi.StringWidth(line), ansi.StringWidth(lines[0]), line)
			}
		}
	}
	if top, _, _ := strings.Cut(ansi.Strip(RenderDialog("", "Body")), "\n"); strings.Trim(top, "╭─╮") != "" {
		t.Errorf("a dialog without a title has top border %q", top)
	}
}

func TestSetBorderTitleLeavesABoxTooNarrowAlone(t *testing.T) {
	box := "╭────╮\n│ x  │\n╰────╯"
	if got := SetBorderTitle(box, "Title", CurrentTheme.BackgroundBackdrop); got != box {
		t.Fatalf("narrow box changed to %q", got)
	}
}

// Dialogs are drawn over the backdrop. Their border cells must take its
// color: left unset, they show the terminal's background, which the app sets
// to the panel color, and that draws a light ring around the dialog.
func TestDialogBorderSitsOnTheBackdrop(t *testing.T) {
	// The bare parameters, such as "48;2;20;17;19", since a cell's colors
	// can share one sequence.
	backdrop := ansi.Style{}.BackgroundColor(CurrentTheme.BackgroundBackdrop).String()
	backdrop = strings.TrimSuffix(strings.TrimPrefix(backdrop, "\x1b["), "m")
	for name, dialog := range map[string]string{
		"dialog":       RenderDialog("Title", "Body"),
		"error dialog": RenderErrorDialog("Failed", "Body"),
	} {
		lines := strings.Split(dialog, "\n")
		for i, line := range []string{lines[0], lines[len(lines)-1]} {
			if !strings.Contains(line, backdrop) {
				t.Fatalf("%s border row %d has no backdrop background: %q", name, i, line)
			}
		}
	}
}

// Powerline shapes, such as rounded tab ends, take the color of what they
// end; a backdrop has no colors, so it leaves them out.
func TestBackdropBlanksPowerlineShapes(t *testing.T) {
	got := ansi.Strip(Backdrop("\ue0b6 F1 Server \ue0b4|", 14))
	if got != "  F1 Server  |" {
		t.Fatalf("Backdrop = %q", got)
	}
}
