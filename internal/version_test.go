package internal

import (
	"runtime/debug"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestResolveVersion(t *testing.T) {
	built := func(v string) func() (*debug.BuildInfo, bool) {
		return func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{Main: debug.Module{Version: v}}, true
		}
	}
	none := func() (*debug.BuildInfo, bool) { return nil, false }
	tests := []struct {
		name, stamped string
		info          func() (*debug.BuildInfo, bool)
		want          string
	}{
		{"release build", "0.4.1", built("(devel)"), "0.4.1"},
		{"go install", "dev", built("v0.4.1"), "v0.4.1"},
		{"local build", "dev", built("(devel)"), "dev"},
		{"no build info", "", none, "dev"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := ResolveVersion(test.stamped, test.info); got != test.want {
				t.Fatalf("ResolveVersion() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestVersionLabel(t *testing.T) {
	for version, want := range map[string]string{
		"0.4.1":  "Mobius v0.4.1",
		"v0.4.1": "Mobius v0.4.1",
		"dev":    "Mobius dev build",
		"":       "Mobius dev build",
	} {
		if got := versionLabel(version); got != want {
			t.Errorf("versionLabel(%q) = %q, want %q", version, got, want)
		}
	}
}

func TestHomeShowsTheVersion(t *testing.T) {
	old := Version
	Version = "0.4.1"
	t.Cleanup(func() { Version = old })
	screen := &HomeScreen{welcomeBanner: "HOTLINE"}
	screen.SetSize(100, 30)
	plain := ansi.Strip(screen.View().Content)
	if !bottomBorderHas(plain, "─ Mobius v0.4.1 ─") {
		t.Fatalf("home screen's bottom border has no version:\n%s", plain)
	}
	if strings.Contains(plain, "ctrl+") {
		t.Fatalf("home screen still lists shortcuts:\n%s", plain)
	}
}

// bottomBorderHas reports whether the box's bottom border, the last line
// with a ╯ corner, contains text.
func bottomBorderHas(view, text string) bool {
	lines := strings.Split(view, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.Contains(lines[i], "╯") {
			return strings.Contains(lines[i], text)
		}
	}
	return false
}

func TestHomeShowsAnUpdateBesideTheVersion(t *testing.T) {
	old := Version
	Version = "0.4.1"
	t.Cleanup(func() { Version = old })
	for _, size := range fitSizes {
		for _, art := range []string{"HOTLINE", strings.Repeat("█", 70)} {
			screen := &HomeScreen{welcomeBanner: art, latestVersion: "0.5.0"}
			screen.SetSize(size[0], size[1])
			view := screen.View().Content
			if problem := overflow(view, size[0], size[1]); problem != "" {
				t.Fatalf("%dx%d: %s", size[0], size[1], problem)
			}
			if plain := ansi.Strip(view); !bottomBorderHas(plain, "Mobius v0.4.1 · v0.5.0 available ──╯") {
				t.Fatalf("%dx%d: no update in the border:\n%s", size[0], size[1], plain)
			}
		}
	}
}
