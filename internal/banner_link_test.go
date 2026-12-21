package internal

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
)

func TestBannerLink(t *testing.T) {
	for _, ok := range []string{"http://example.com", "https://example.com/a?b=c%20d#e"} {
		if got := bannerLink([]byte(ok)); got != ok {
			t.Errorf("bannerLink(%q) = %q", ok, got)
		}
	}
	for _, bad := range []string{
		"", "example.com", "file:///etc/passwd", "javascript:alert(1)", "https://", "https://a b.com/",
		"https://example.com/\x1b]8;;\x07", "https://example.com/\n", "https://ex\x8emple.com/",
		"https://bank.example@evil.example/", "https://example.com/" + strings.Repeat("a", maxBannerLinkLength),
	} {
		if got := bannerLink([]byte(bad)); got != "" {
			t.Errorf("bannerLink(%q) = %q, want none", bad, got)
		}
	}
}

func TestServerBannerLinkShowsAboveChat(t *testing.T) {
	const link = "https://example.com/welcome"
	m, session := newServerUITestModel(t)
	screen := session.serverScreen
	collector := &messageCollector{}
	m.messageSink = collector.send
	rows, height := screen.chatViewport.Height(), strings.Count(m.View().Content, "\n")

	announce := func(fields ...hotline.Field) {
		t.Helper()
		handler := m.makeSessionHandler(session.ID, m.HandleServerBanner)
		if _, err := handler(t.Context(), nil, &hotline.Transaction{Fields: fields}); err != nil {
			t.Fatal(err)
		}
		msgs := collector.all()
		_, _ = m.Update(msgs[len(msgs)-1])
	}

	announce(hotline.NewField(hotline.FieldBannerType, []byte("JPEG")), hotline.NewField(hotline.FieldBannerURL, []byte(link)))
	content := m.View().Content
	if !strings.Contains(ansi.Strip(content), link) || !strings.Contains(content, "\x1b]8;;"+link) {
		t.Fatalf("server screen omits the banner's link: %q", ansi.Strip(content))
	}
	if screen.chatViewport.Height() != rows-1 || strings.Count(content, "\n") != height {
		t.Fatalf("chat rows = %d, want %d; the screen's height changed from %d to %d",
			screen.chatViewport.Height(), rows-1, height, strings.Count(content, "\n"))
	}

	screen.SetSize(100, chatChromeLines+minChatRowsWithLink)
	if screen.bannerLinkRows != 0 {
		t.Fatal("the link takes a row from a chat pane that is too short")
	}
	screen.SetSize(100, 40)

	announce(hotline.NewField(hotline.FieldBannerType, []byte("JPEG")))
	if strings.Contains(ansi.Strip(m.View().Content), link) {
		t.Fatal("the link stayed after a banner without one")
	}
}
