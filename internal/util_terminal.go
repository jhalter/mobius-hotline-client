package internal

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// preferredImageProtocol picks the image protocol where Bubble Tea's own
// choice draws worse, reading the environment through getenv; ok is false
// to leave the choice to Bubble Tea.
//
// In iTerm2, Bubble Tea uses iTerm2's own inline images. Those can't be
// reused, so every frame of an animated server banner is a new picture
// drawn over cleared cells, and iTerm2 now and then shows the cleared cells
// for a moment: the banner flickers. iTerm2 3.7 and later also support the
// Kitty graphics protocol with Unicode placeholders, where the banner's cells
// stay in place and only the picture behind them changes, without the
// flicker. Inside tmux the choice is left to Bubble Tea, which knows how to
// get pictures through it.
func preferredImageProtocol(getenv func(string) string) (protocol tea.ImageProtocol, ok bool) {
	if getenv("TMUX") != "" {
		return tea.ImageProtocolAuto, false
	}
	// TERM_PROGRAM is set locally; LC_TERMINAL also gets through SSH.
	version := ""
	switch {
	case getenv("TERM_PROGRAM") == "iTerm.app":
		version = getenv("TERM_PROGRAM_VERSION")
	case getenv("LC_TERMINAL") == "iTerm2":
		version = getenv("LC_TERMINAL_VERSION")
	default:
		return tea.ImageProtocolAuto, false
	}
	if !versionAtLeast(version, 3, 7) {
		return tea.ImageProtocolAuto, false
	}
	return tea.ImageProtocolKitty, true
}

// versionAtLeast reports whether a version such as "3.7.9" is at least
// major.minor. A version that can't be read is not.
func versionAtLeast(version string, major, minor int) bool {
	parts := strings.SplitN(version, ".", 3)
	if len(parts) < 2 {
		return false
	}
	minorDigits := parts[1] // "7", or "7beta2" for a beta
	if i := strings.IndexFunc(minorDigits, func(r rune) bool { return r < '0' || r > '9' }); i >= 0 {
		minorDigits = minorDigits[:i]
	}
	gotMajor, err1 := strconv.Atoi(parts[0])
	gotMinor, err2 := strconv.Atoi(minorDigits)
	if err1 != nil || err2 != nil {
		return false
	}
	return gotMajor > major || gotMajor == major && gotMinor >= minor
}

// drawsPowerlineGlyphs reports whether the terminal is sure to draw the
// rounded Powerline glyphs (U+E0B4 and U+E0B6), reading the environment
// through getenv. They're in no standard font, so elsewhere they would show
// as empty boxes unless the user's font happens to be a Nerd Font. Ghostty
// draws them itself; kitty and WezTerm fall back to a Nerd Font they bundle.
// TERM also gets through SSH; inside tmux, which sets its own TERM and
// TERM_PROGRAM, the terminal outside can't be told.
func drawsPowerlineGlyphs(getenv func(string) string) bool {
	switch getenv("TERM_PROGRAM") {
	case "ghostty", "WezTerm":
		return true
	}
	switch getenv("TERM") {
	case "xterm-ghostty", "xterm-kitty":
		return true
	}
	return false
}
