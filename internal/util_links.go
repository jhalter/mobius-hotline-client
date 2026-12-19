package internal

import (
	"regexp"

	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// urlPattern matches web links in chat and news text.
var urlPattern = regexp.MustCompile(`(?i)\b(?:https?://|www\.)[^\s<>"'\x1b]+[^\s<>"'\x1b.,;:!?)\]]`)

// linkify turns web links into clickable terminal hyperlinks (OSC 8).
func linkify(text string) string {
	return urlPattern.ReplaceAllStringFunc(text, func(url string) string {
		target := url
		if len(target) >= 4 && (target[:4] == "www." || target[:4] == "WWW.") {
			target = "https://" + target
		}
		return style.LinkStyle.Hyperlink(target).Render(url)
	})
}
