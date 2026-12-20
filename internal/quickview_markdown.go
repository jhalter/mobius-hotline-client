package internal

import (
	"fmt"
	"image/color"
	"net/url"
	"path"
	"regexp"
	"strings"

	"charm.land/glamour/v2"
	glamouransi "charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// quickviewMarkdownExtensions are the extensions of files Quickview shows as
// formatted Markdown rather than as plain text.
var quickviewMarkdownExtensions = map[string]bool{
	".md": true, ".markdown": true, ".mdown": true, ".mkd": true, ".mkdn": true,
}

// isMarkdownName reports whether a file's name says it holds Markdown.
func isMarkdownName(name string) bool {
	return quickviewMarkdownExtensions[strings.ToLower(path.Ext(name))]
}

// renderMarkdown formats Markdown text for a panel width columns wide, in
// the current theme's colors. The text comes from the server, already made
// safe to draw by printableText; Glamour leaves out remote images, and only
// web links stay clickable.
func renderMarkdown(text string, width int) (string, error) {
	renderer, err := glamour.NewTermRenderer(
		glamour.WithStyles(markdownStyle()),
		glamour.WithWordWrap(width),
	)
	if err != nil {
		return "", fmt.Errorf("markdown renderer: %w", err)
	}
	rendered, err := renderer.Render(text)
	if err != nil {
		return "", fmt.Errorf("render markdown: %w", err)
	}
	return strings.Trim(keepWebHyperlinks(rendered), "\n"), nil
}

// markdownStyle is Glamour's own dark or light style, to suit the theme, in
// the theme's colors and without the margin and blank lines Glamour puts
// around a document: the panel has its own.
func markdownStyle() glamouransi.StyleConfig {
	theme := style.CurrentTheme
	config := styles.LightStyleConfig
	if theme.Dark {
		config = styles.DarkStyleConfig
	}
	hex := func(c color.Color) *string {
		r, g, b, _ := c.RGBA()
		s := fmt.Sprintf("#%02X%02X%02X", r>>8, g>>8, b>>8)
		return &s
	}
	yes := true
	none := uint(0)
	quoteBar := "│ "

	config.Document.BlockPrefix, config.Document.BlockSuffix = "", ""
	config.Document.Margin = &none
	config.Document.Color = hex(theme.TextColor)

	config.Heading.Color = hex(theme.Highlight)
	config.H1.Color = hex(theme.TextOnHighlight)
	config.H1.BackgroundColor = hex(theme.Highlight)
	config.H6.Color = hex(theme.Accent)

	config.BlockQuote.Color = hex(theme.TextMuted)
	config.BlockQuote.IndentToken = &quoteBar
	config.HorizontalRule.Color = hex(theme.BorderMuted)

	config.Link.Color = hex(theme.Info)
	config.Link.Underline = &yes
	config.LinkText.Color = hex(theme.Accent)
	config.LinkText.Bold = &yes

	config.Code.Color = hex(theme.Accent)
	config.Code.BackgroundColor = hex(theme.BackgroundRaised)
	return config
}

// hyperlinkPattern matches the start of an OSC 8 hyperlink, ended by BEL or
// ST, with the link's target in its second group.
var hyperlinkPattern = regexp.MustCompile("\x1b\\]8;([^;\x07\x1b]*);([^\x07\x1b]*)(?:\x07|\x1b\\\\)")

// keepWebHyperlinks turns hyperlinks to anything but a web page back into
// plain text, as chat does: a server's file shouldn't offer a click that
// opens a local file or runs a script.
func keepWebHyperlinks(rendered string) string {
	return hyperlinkPattern.ReplaceAllStringFunc(rendered, func(sequence string) string {
		target := hyperlinkPattern.FindStringSubmatch(sequence)[2]
		if target == "" { // the end of a link
			return sequence
		}
		if u, err := url.Parse(target); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			return sequence
		}
		return ""
	})
}
