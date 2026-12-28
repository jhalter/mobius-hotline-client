package internal

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/unicode/norm"
)

// textEncoding is how a session sends text to its server. Nothing in the
// protocol says which one a server or its users read.
type textEncoding bool

const (
	// sendMacRoman is what the original servers and clients read, and
	// Mobius too, by default.
	sendMacRoman textEncoding = false
	// sendUTF8 is for servers whose users all have clients that read it.
	sendUTF8 textEncoding = true
)

// encode returns text as it is sent to a server. Text with a character that
// Mac Roman lacks, such as an emoji, is sent as UTF-8 all the same, for the
// clients that can show it. Names the server gave us must go back to it in
// its own bytes, so they never pass through here.
func (e textEncoding) encode(text string) []byte {
	if e == sendUTF8 {
		return []byte(text)
	}
	// macOS can store an accent apart from its letter, which Mac Roman can't.
	encoded, err := charmap.Macintosh.NewEncoder().String(norm.NFC.String(text))
	if err != nil {
		return []byte(text)
	}
	return []byte(encoded)
}

// hotlineText turns text from a Hotline server into a string for display:
// it decodes it (see decodeHotlineText) and removes anything the terminal
// would act on rather than print (see terminalSafeText). Text from a server,
// or from another user on it, must never reach the terminal as escape
// sequences.
func hotlineText(b []byte) string {
	return terminalSafeText(decodeHotlineText(b))
}

// decodeHotlineText turns bytes from a Hotline server into valid UTF-8.
// Modern servers send UTF-8, but classic clients and servers send Mac Roman.
// Bytes that are not valid UTF-8 must not reach the screen: lipgloss and the
// terminal disagree on how wide they are, which shifts borders and leaves
// stray "�" cells. Text that is valid UTF-8 is kept as it is; anything else is
// decoded as Mac Roman, which maps every byte to a character.
//
// The result can still hold control characters and escape sequences; use
// hotlineText for anything shown on screen.
func decodeHotlineText(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	decoded, err := charmap.Macintosh.NewDecoder().Bytes(b)
	if err != nil {
		return strings.ToValidUTF8(string(b), "?")
	}
	return string(decoded)
}

// terminalSafeText removes from s every escape sequence (CSI, OSC, DCS, APC,
// PM, SOS and the rest) and every control character other than tab, line
// feed and carriage return, including the 8-bit C1 controls that some
// terminals treat as escape sequence introducers. What remains prints as
// text. s must be valid UTF-8.
func terminalSafeText(s string) string {
	if !needsTerminalSanitizing(s) {
		return s
	}
	s = ansi.Strip(s)
	return strings.Map(func(r rune) rune {
		if isUnsafeControl(r) {
			return -1
		}
		return r
	}, s)
}

// singleLineText is terminalSafeText for text that must stay on one line,
// such as a tab label or the window title: line breaks and tabs become
// spaces.
func singleLineText(s string) string {
	return joinLines(terminalSafeText(s))
}

// joinLines turns the line breaks and tabs of s into spaces. Unlike
// singleLineText it leaves escape sequences alone, so it suits text that is
// already styled.
func joinLines(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '\t', '\n', '\r':
			return ' '
		}
		return r
	}, s)
}

func needsTerminalSanitizing(s string) bool {
	for _, r := range s {
		if isUnsafeControl(r) || r == ansi.ESC {
			return true
		}
	}
	return false
}

// isUnsafeControl reports whether r is a C0 control other than tab, line
// feed and carriage return, DEL, or a C1 control.
func isUnsafeControl(r rune) bool {
	switch {
	case r == '\t' || r == '\n' || r == '\r':
		return false
	case r < 0x20, r == 0x7f:
		return true
	case r >= 0x80 && r <= 0x9f:
		return true
	}
	return false
}
