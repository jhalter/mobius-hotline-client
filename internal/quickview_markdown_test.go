package internal

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const sampleMarkdown = "# Welcome to the Lounge\n\n" +
	"Some **bold** words and a [home page](https://example.com/home).\n\n" +
	"- first point\n- second point\n\n" +
	"> quoted wisdom\n\n" +
	"```\ncode here\n```\n"

func TestIsMarkdownName(t *testing.T) {
	for name, want := range map[string]bool{
		"README.md": true, "notes.MARKDOWN": true, "guide.mkd": true,
		"notes.txt": false, "md": false, "Read Me": false,
	} {
		if got := isMarkdownName(name); got != want {
			t.Errorf("isMarkdownName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestRenderMarkdownFormatsAndWraps(t *testing.T) {
	rendered, err := renderMarkdown(sampleMarkdown, 40)
	if err != nil {
		t.Fatal(err)
	}
	plain := ansi.Strip(rendered)
	for _, want := range []string{"Welcome to the Lounge", "bold", "• first point", "│ quoted wisdom", "code here"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("rendered Markdown lacks %q:\n%s", want, plain)
		}
	}
	for _, markup := range []string{"# Welcome", "**bold**", "- first point", "```"} {
		if strings.Contains(plain, markup) {
			t.Fatalf("rendered Markdown still shows %q:\n%s", markup, plain)
		}
	}
	if strings.HasPrefix(plain, "\n") || strings.HasSuffix(plain, "\n") {
		t.Fatalf("rendered Markdown has blank lines around it: %q", plain)
	}
	for _, line := range strings.Split(plain, "\n") {
		if ansi.StringWidth(line) > 40 {
			t.Fatalf("line wider than 40 columns: %q", line)
		}
	}
	if !opensLink(rendered, "https://example.com/home") {
		t.Fatalf("the web link is not clickable: %q", rendered)
	}
}

func TestMarkdownKeepsOnlyWebLinksClickable(t *testing.T) {
	rendered, err := renderMarkdown("[web](https://example.com) [local](file:///etc/passwd) [script](javascript:alert(1))", 80)
	if err != nil {
		t.Fatal(err)
	}
	if !opensLink(rendered, "https://example.com") {
		t.Fatalf("web link is not clickable: %q", rendered)
	}
	for _, target := range []string{"file:///etc/passwd", "javascript:alert(1)"} {
		if opensLink(rendered, target) {
			t.Fatalf("link to %q is still clickable: %q", target, rendered)
		}
	}
	// The links' text still shows.
	if plain := ansi.Strip(rendered); !strings.Contains(plain, "local") || !strings.Contains(plain, "script") {
		t.Fatalf("link text lost: %q", plain)
	}
}

func TestKeepWebHyperlinks(t *testing.T) {
	web := ansi.SetHyperlink("https://example.com", "id=1") + "site" + ansi.ResetHyperlink()
	if got := keepWebHyperlinks(web); got != web {
		t.Fatalf("web link changed to %q", got)
	}
	local := ansi.SetHyperlink("file:///etc/passwd", "id=2") + "file" + ansi.ResetHyperlink()
	if got := keepWebHyperlinks(local); got != "file"+ansi.ResetHyperlink() {
		t.Fatalf("local link became %q, want its text", got)
	}
}

func TestQuickviewShowsMarkdownFormattedOrAsSource(t *testing.T) {
	m, session := newServerUITestModel(t)
	screen := NewQuickviewScreen(m, 1, "README.md", uint32(len(sampleMarkdown)))
	screen.SetContent(session.ID, quickviewContent{kind: quickviewText, text: printableText([]byte(sampleMarkdown))})

	view := ansi.Strip(screen.View().Content)
	if !strings.Contains(view, "Welcome to the Lounge") || strings.Contains(view, "# Welcome") || strings.Contains(view, "**bold**") {
		t.Fatalf("Markdown preview is not formatted:\n%s", view)
	}
	if !strings.Contains(view, "r show source") {
		t.Fatalf("help does not offer the source:\n%s", view)
	}

	_, _ = screen.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	view = ansi.Strip(screen.View().Content)
	if !strings.Contains(view, "# Welcome to the Lounge") || !strings.Contains(view, "**bold**") {
		t.Fatalf("source view is not the plain text:\n%s", view)
	}
	if !strings.Contains(view, "r show formatted") {
		t.Fatalf("help does not offer going back:\n%s", view)
	}

	_, _ = screen.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	if view = ansi.Strip(screen.View().Content); strings.Contains(view, "# Welcome") {
		t.Fatalf("second r did not format the Markdown again:\n%s", view)
	}

	// Another theme formats it again in that theme's colors.
	before := screen.markdown
	useTheme(t, "Platinum")
	screen.restyle()
	_ = screen.View()
	if screen.markdown == before {
		t.Fatal("the theme change kept the old theme's formatting")
	}
}

func TestQuickviewOfPlainTextHasNoSourceKey(t *testing.T) {
	m, session := newServerUITestModel(t)
	screen := NewQuickviewScreen(m, 1, "notes.txt", 10)
	screen.SetContent(session.ID, quickviewContent{kind: quickviewText, text: "# not a heading here"})
	view := ansi.Strip(screen.View().Content)
	if strings.Contains(view, "show source") || !strings.Contains(view, "# not a heading here") {
		t.Fatalf("plain text preview:\n%s", view)
	}
	_, _ = screen.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	if screen.source {
		t.Fatal("r switched a plain text preview to source")
	}
}

// opensLink reports whether rendered holds a hyperlink to target.
func opensLink(rendered, target string) bool {
	for _, match := range hyperlinkPattern.FindAllStringSubmatch(rendered, -1) {
		if match[2] == target {
			return true
		}
	}
	return false
}
