package internal

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color/palette"
	"image/gif"
	"image/png"
	"strings"
	"testing"
	"time"
)

func TestHotlineTextRemovesTerminalControls(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"plain", "hello", "hello"},
		{"keeps line breaks and tabs", "a\tb\r\nc", "a\tb\r\nc"},
		{"CSI", "a\x1b[2Jb\x1b[31mc", "abc"},
		{"OSC with BEL", "a\x1b]52;c;aGk=\x07b", "ab"},
		{"OSC with ST", "a\x1b]0;title\x1b\\b", "ab"},
		{"DCS", "a\x1bP$qm\x1b\\b", "ab"},
		{"APC (Kitty graphics)", "a\x1b_Gi=1,a=q;AAAA\x1b\\b", "ab"},
		{"PM and SOS", "a\x1b^pm\x1b\\b\x1bXsos\x1b\\c", "abc"},
		{"C0 controls", "a\x07b\x08c\x00d\x7fe", "abcde"},
		{"C1 controls", "a\u009b2Jb\u009d0;x\u009cc", "a2Jb0;xc"},
		{"unterminated sequence", "a\x1b]0;no end", "a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hotlineText([]byte(tt.in)); got != tt.want {
				t.Fatalf("hotlineText(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestHotlineTextRemovesControlsFromMacRomanText(t *testing.T) {
	// 0x8E is "é" in Mac Roman, which makes the bytes invalid UTF-8; ESC
	// decodes to ESC and must still be removed.
	if got := hotlineText([]byte("caf\x8e\x1b[2J!")); got != "café!" {
		t.Fatalf("hotlineText = %q", got)
	}
}

func TestDebugBufferKeepsLoggerColors(t *testing.T) {
	var db DebugBuffer
	_, _ = db.Write([]byte("\x1b[1mINFO\x1b[0m started\n"))
	if got := db.String(); got != "\x1b[1mINFO\x1b[0m started\n" {
		t.Fatalf("debug buffer = %q", got)
	}
}

func TestWindowTitleCannotEndItsEscapeSequence(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("evil")
	// A tracker listing can name a server anything; this name would end
	// the title's OSC sequence and write to the clipboard.
	session.DisplayName = "Cool\x07\x1b]52;c;aGk=\x07\x1b[2J\nServer"
	session.serverScreen = NewServerScreen(m)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.screenHistory = []Screen{ScreenServerUI}

	title := m.View().WindowTitle
	if strings.ContainsAny(title, "\x07\x1b\n\r") {
		t.Fatalf("window title holds control characters: %q", title)
	}
	if title != "Mobius · Cool Server" {
		t.Fatalf("window title = %q", title)
	}
	if got := session.tabName(); got != "Cool Server" {
		t.Fatalf("tab name = %q", got)
	}
}

func TestAccountLoginIsShownSafely(t *testing.T) {
	login := "bob\x1b]0;x\x07"
	item := accountItem{login: login}
	if item.Title() != "bob" || item.Cells()[0] != "bob" || item.FilterValue() != "bob" {
		t.Fatalf("account shown as %q / %q / %q", item.Title(), item.Cells()[0], item.FilterValue())
	}
	if item.login != login {
		t.Fatal("the login sent back to the server must stay as received")
	}
}

func TestBuildThreadTreeSurvivesHostileArticleLists(t *testing.T) {
	tests := []struct {
		name     string
		articles []newsArticleItem
		// want maps each article ID kept to its parent and depth.
		want map[uint32][2]uint32
	}{
		{
			name:     "duplicate ID naming itself as parent",
			articles: []newsArticleItem{{id: 1}, {id: 1, parentID: 1}},
			want:     map[uint32][2]uint32{1: {0, 0}},
		},
		{
			name:     "article that is its own parent",
			articles: []newsArticleItem{{id: 5, parentID: 5}, {id: 6, parentID: 5}},
			want:     map[uint32][2]uint32{5: {0, 0}, 6: {5, 1}},
		},
		{
			name:     "cycle through a duplicate ID",
			articles: []newsArticleItem{{id: 1}, {id: 2, parentID: 1}, {id: 1, parentID: 2}},
			want:     map[uint32][2]uint32{1: {0, 0}, 2: {1, 1}},
		},
		{
			name: "cycle with no root keeps its descendants attached",
			articles: []newsArticleItem{
				{id: 3, parentID: 1},
				{id: 1, parentID: 2},
				{id: 2, parentID: 1},
			},
			want: map[uint32][2]uint32{3: {1, 2}, 1: {2, 1}, 2: {0, 0}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildThreadTree(tt.articles)
			if len(got) != len(tt.want) {
				t.Fatalf("got %d articles, want %d: %#v", len(got), len(tt.want), got)
			}
			for _, art := range got {
				want, ok := tt.want[art.id]
				if !ok {
					t.Fatalf("unexpected article %d", art.id)
				}
				if art.parentID != want[0] || uint32(art.depth) != want[1] {
					t.Fatalf("article %d: parent %d depth %d, want parent %d depth %d",
						art.id, art.parentID, art.depth, want[0], want[1])
				}
			}
		})
	}
}

func TestNewsScreenShowsHostileArticleListExpanded(t *testing.T) {
	m := newTestModel(t)
	screen := NewNewsScreen(m)
	screen.expandedArticles[1] = true
	screen.expandedArticles[2] = true
	done := make(chan struct{})
	go func() {
		defer close(done)
		screen.SetArticles([]newsArticleItem{{id: 1}, {id: 1, parentID: 1}, {id: 2, parentID: 1}, {id: 1, parentID: 2}})
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("SetArticles did not finish")
	}
	if len(screen.allArticles) != 2 {
		t.Fatalf("articles = %#v", screen.allArticles)
	}
}

// pngHeader returns the start of a PNG claiming the given size: enough for
// image.DecodeConfig, and for image.Decode to allocate the whole picture.
func pngHeader(width, height uint32) []byte {
	var buf bytes.Buffer
	buf.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 0, 17)
	ihdr = append(ihdr, "IHDR"...)
	ihdr = binary.BigEndian.AppendUint32(ihdr, width)
	ihdr = binary.BigEndian.AppendUint32(ihdr, height)
	ihdr = append(ihdr, 8, 6, 0, 0, 0) // 8-bit RGBA
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(ihdr)-4))
	buf.Write(ihdr)
	_ = binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(ihdr))
	return buf.Bytes()
}

func TestDecodeBannerRejectsHugeDimensionsBeforeDecoding(t *testing.T) {
	_, err := decodeBanner(pngHeader(60000, 60000))
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("decodeBanner error = %v, want too large", err)
	}
}

func TestDecodeBannerRejectsHugeGIFScreen(t *testing.T) {
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{
		Image: []*image.Paletted{image.NewPaletted(image.Rect(0, 0, 2, 2), palette.Plan9)},
		Delay: []int{0},
	}); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	// Claim a 65535×65535 logical screen.
	binary.LittleEndian.PutUint16(data[6:8], 0xFFFF)
	binary.LittleEndian.PutUint16(data[8:10], 0xFFFF)
	if _, err := decodeBanner(data); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("decodeBanner error = %v, want too large", err)
	}
}

func encodeTestGIF(t *testing.T, frames int, size int) []byte {
	t.Helper()
	g := &gif.GIF{}
	for range frames {
		g.Image = append(g.Image, image.NewPaletted(image.Rect(0, 0, size, size), palette.Plan9))
		g.Delay = append(g.Delay, 10)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestLimitGIFFramesCutsFramesPastTheLimit(t *testing.T) {
	data := encodeTestGIF(t, 10, 10) // 100 pixels a frame

	same, err := limitGIFFrames(data, 1000)
	if err != nil || !bytes.Equal(same, data) {
		t.Fatalf("a GIF within the limit changed: %v", err)
	}

	cut, err := limitGIFFrames(data, 350)
	if err != nil {
		t.Fatal(err)
	}
	g, err := gif.DecodeAll(bytes.NewReader(cut))
	if err != nil {
		t.Fatalf("cut GIF does not decode: %v", err)
	}
	if len(g.Image) != 3 {
		t.Fatalf("cut GIF has %d frames, want 3", len(g.Image))
	}
	if len(data) < len(cut) || !bytes.Equal(data[:len(cut)-1], cut[:len(cut)-1]) {
		t.Fatal("cut GIF is not a prefix of the original")
	}

	if _, err := limitGIFFrames(data, 50); err == nil {
		t.Fatal("a GIF whose first frame is over the limit was accepted")
	}
	if _, err := limitGIFFrames(data[:len(data)/2], 1000); err == nil {
		t.Fatal("a GIF cut mid-block was accepted")
	}
}

func TestDecodeBannerKeepsGIFFramesWithinPixelLimit(t *testing.T) {
	// Each 256×256 frame is 65536 pixels; maxBannerPixels allows 256.
	data := encodeTestGIF(t, 300, 256)
	banner, err := decodeBanner(data)
	if err != nil {
		t.Fatal(err)
	}
	if want := maxBannerPixels / (256 * 256); len(banner.frames) > want {
		t.Fatalf("banner kept %d frames, want at most %d", len(banner.frames), want)
	}
}

func TestDecodePictureUsesTheCallersPixelLimit(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 100, 100))); err != nil {
		t.Fatal(err)
	}
	if _, err := decodePicture(buf.Bytes(), 5000); err == nil {
		t.Fatal("a 10000-pixel picture passed a 5000-pixel limit")
	}
	picture, err := decodePicture(buf.Bytes(), 10000)
	if err != nil || len(picture.frames) != 1 {
		t.Fatalf("decodePicture = %d frames, %v", len(picture.frames), err)
	}
}
