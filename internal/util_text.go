package internal

import (
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// hotlineText turns text from a Hotline server into a string for display.
// Modern servers send UTF-8, but classic clients and servers send Mac Roman.
// Bytes that are not valid UTF-8 must not reach the screen: lipgloss and the
// terminal disagree on how wide they are, which shifts borders and leaves
// stray "�" cells. Text that is valid UTF-8 is kept as it is; anything else is
// decoded as Mac Roman, which maps every byte to a character.
func hotlineText(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	decoded, err := charmap.Macintosh.NewDecoder().Bytes(b)
	if err != nil {
		return strings.ToValidUTF8(string(b), "?")
	}
	return string(decoded)
}
