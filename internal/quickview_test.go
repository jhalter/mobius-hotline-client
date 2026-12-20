package internal

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"io"
	"net"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/mobius/hotline"
)

func typeCode(s string) [4]byte {
	var code [4]byte
	copy(code[:], s)
	return code
}

func TestQuickviewKindFor(t *testing.T) {
	tests := []struct {
		name, code string
		want       quickviewKind
	}{
		{"photo.JPG", "????", quickviewImage},
		{"logo.png", "TEXT", quickviewImage}, // Mobius types unknown extensions TEXT
		{"anim.gif", "GIFf", quickviewImage},
		{"Read Me", "TEXT", quickviewText}, // classic Mac file, no extension
		{"Read Me", "JPEG", quickviewImage},
		{"Picture", "PNGf", quickviewImage},
		{"Hotline Splash (pict)", "PICT", quickviewImage},
		{"artwork.pict", "????", quickviewImage},
		{"logo.pct", "TEXT", quickviewImage},
		{"notes.txt", "????", quickviewText},
		{"README.md", "TEXT", quickviewText},
		{"guide.mkd", "????", quickviewText},
		{"release.nfo", "????", quickviewText},
		{"version 1.0", "TEXT", quickviewText}, // ".0" is not an extension
		{"setup.exe", "TEXT", quickviewNone},   // Mobius's default type for an unknown extension
		{"archive.zip", "ZIP ", quickviewNone},
		{"movie.mov", "MooV", quickviewNone},
		{"Application", "APPL", quickviewNone},
	}
	for _, tt := range tests {
		if got := quickviewKindFor(tt.name, typeCode(tt.code)); got != tt.want {
			t.Errorf("quickviewKindFor(%q, %q) = %v, want %v", tt.name, tt.code, got, tt.want)
		}
	}
}

// flattenedObject builds a flattened file object holding data as its data
// fork, as a server that ignores the transfer option sends it.
func flattenedObject(data []byte) []byte {
	var b bytes.Buffer
	header := make([]byte, flattenedFileHeaderSize)
	copy(header, "FILP")
	binary.BigEndian.PutUint16(header[4:6], 1)
	binary.BigEndian.PutUint16(header[22:24], 2)
	b.Write(header)
	info := []byte("information fork")
	fork := make([]byte, flattenedForkHeaderSize)
	copy(fork, "INFO")
	binary.BigEndian.PutUint32(fork[12:16], uint32(len(info)))
	b.Write(fork)
	b.Write(info)
	copy(fork, "DATA")
	binary.BigEndian.PutUint32(fork[12:16], uint32(len(data)))
	b.Write(fork)
	b.Write(data)
	return b.Bytes()
}

func TestReadQuickviewData(t *testing.T) {
	text := []byte("Hello from the server")
	// Mobius sends the resource fork header after the data fork even for a
	// preview; the preview stops at the transfer size.
	rawStream := append(append([]byte(nil), text...), []byte("MACR\x00\x00")...)

	tests := []struct {
		name          string
		stream        []byte
		transferSize  uint32
		limit         int64
		want          string
		wantTruncated bool
	}{
		{"data fork alone", rawStream, uint32(len(text)), 1 << 10, string(text), false},
		{"shorter than a header", []byte("Hi"), 2, 1 << 10, "Hi", false},
		{"flattened object", flattenedObject(text), uint32(len(flattenedObject(text))), 1 << 10, string(text), false},
		{"cut short", rawStream, uint32(len(text)), 5, "Hello", true},
		{"flattened and cut short", flattenedObject(text), uint32(len(flattenedObject(text))), 5, "Hello", true},
		{"empty", nil, 0, 1 << 10, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, truncated, err := readQuickviewData(bytes.NewReader(tt.stream), tt.transferSize, tt.limit)
			if err != nil {
				t.Fatalf("readQuickviewData() error = %v", err)
			}
			if string(data) != tt.want || truncated != tt.wantTruncated {
				t.Fatalf("readQuickviewData() = %q, %v; want %q, %v", data, truncated, tt.want, tt.wantTruncated)
			}
		})
	}

	if _, _, err := readQuickviewData(bytes.NewReader(text[:4]), uint32(len(text)), 1<<10); err == nil {
		t.Fatal("readQuickviewData() accepted a stream that ended early")
	}
}

func encodePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestDecodeQuickview(t *testing.T) {
	content, err := decodeQuickview(encodePNG(t, 40, 20), false)
	if err != nil || content.kind != quickviewImage || content.format != "png" ||
		content.bounds != image.Pt(40, 20) || len(content.picture.frames) != 1 {
		t.Fatalf("PNG preview = %+v, %v", content, err)
	}

	var animated bytes.Buffer
	palette := color.Palette{color.Black, color.White}
	frames := &gif.GIF{
		Image: []*image.Paletted{image.NewPaletted(image.Rect(0, 0, 4, 4), palette), image.NewPaletted(image.Rect(0, 0, 4, 4), palette)},
		Delay: []int{20, 20},
	}
	if err := gif.EncodeAll(&animated, frames); err != nil {
		t.Fatal(err)
	}
	content, err = decodeQuickview(animated.Bytes(), false)
	if err != nil || content.kind != quickviewImage || len(content.picture.frames) != 2 {
		t.Fatalf("GIF preview = %+v, %v", content, err)
	}

	// A picture's header can claim a canvas far bigger than its file.
	huge := encodePNG(t, 1, 1)
	binary.BigEndian.PutUint32(huge[16:20], 100000)
	binary.BigEndian.PutUint32(huge[20:24], 100000)
	binary.BigEndian.PutUint32(huge[29:33], crc32.ChecksumIEEE(huge[12:29])) // the IHDR chunk's CRC
	if _, err := decodeQuickview(huge, false); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("huge picture error = %v", err)
	}

	if _, err := decodeQuickview([]byte("\x7fELF\x02\x01\x01\x00\x00\x00binary"), false); !errors.Is(err, errQuickviewBinary) {
		t.Fatalf("binary error = %v, want errQuickviewBinary", err)
	}

	// A PICT 1 picture: a 4×2 1-bit bitmap.
	pictHeader := []byte{0, 0, 0, 0, 0, 0, 0, 2, 0, 4, 0x11, 0x01}
	bitmap := append(append([]byte(nil), pictHeader...),
		0x98, 0, 1, // PackBitsRect, rowBytes
		0, 0, 0, 0, 0, 2, 0, 4, // bounds
		0, 0, 0, 0, 0, 2, 0, 4, // srcRect
		0, 0, 0, 0, 0, 2, 0, 4, // dstRect
		0, 0, // mode
		0xA0, 0x50, // rows
		0xFF)
	content, err = decodeQuickview(bitmap, false)
	if err != nil || content.kind != quickviewImage || content.format != "pict" || content.bounds != image.Pt(4, 2) {
		t.Fatalf("PICT preview = %+v, %v", content, err)
	}
	// One made only of drawing commands: paintRect.
	drawing := append(append([]byte(nil), pictHeader...), 0x31, 0, 0, 0, 0, 0, 2, 0, 4, 0xFF)
	if _, err := decodeQuickview(drawing, false); !errors.Is(err, errQuickviewDrawing) {
		t.Fatalf("PICT drawing error = %v, want errQuickviewDrawing", err)
	}

	// Classic Mac text: Mac Roman, with CR line endings.
	content, err = decodeQuickview([]byte("Caf\x8e\rLine two\r"), false)
	if err != nil || content.kind != quickviewText || content.text != "Café\nLine two" {
		t.Fatalf("Mac Roman preview = %+v, %v", content, err)
	}

	// A UTF-8 file cut inside a character keeps its encoding.
	content, err = decodeQuickview([]byte("Caf\xc3\xa9 \xc3"), true)
	if err != nil || content.text != "Café " || !content.truncated {
		t.Fatalf("cut UTF-8 preview = %+v, %v", content, err)
	}
}

func TestPrintableTextRemovesWhatCouldDriveTheTerminal(t *testing.T) {
	input := "\x1b[2J\x1b]0;title\x07Red \x1b[31mtext\x1b[0m\a\b\x7f\tTab\u202eevil\r\nend\x00"
	got := printableText([]byte(input))
	want := "Red text    Tabevil\nend"
	if got != want {
		t.Fatalf("printableText() = %q, want %q", got, want)
	}
}

// quickviewTestServer answers one preview download over a pipe: it checks the
// handshake and sends stream.
func quickviewTestServer(t *testing.T, m *Model, refNum [4]byte, stream []byte) {
	t.Helper()
	m.networkDial = func(_ context.Context, _, address string) (net.Conn, error) {
		if address != "server:5501" {
			t.Errorf("dialed %q, want the transfer port server:5501", address)
		}
		client, server := net.Pipe()
		go func() {
			defer func() { _ = server.Close() }()
			handshake := make([]byte, 16)
			if _, err := io.ReadFull(server, handshake); err != nil {
				t.Errorf("read handshake: %v", err)
				return
			}
			if string(handshake[:4]) != "HTXF" || !bytes.Equal(handshake[4:8], refNum[:]) {
				t.Errorf("handshake = %q", handshake)
			}
			_, _ = server.Write(stream)
		}()
		return client, nil
	}
}

// openTestQuickview shows a server's files with one file and presses space
// on it. It returns the preview request the client sent.
func openTestQuickview(t *testing.T, m *Model, session *ServerSession, file hotline.FileNameWithInfo) hotline.Transaction {
	t.Helper()
	conn := attachRecordingClient(m, session)
	session.filesScreen = NewFilesScreen(m)
	session.filesScreen.SetFilePath([]string{"Docs"})
	session.filesScreen.SetFiles([]hotline.FileNameWithInfo{file})
	m.PushScreen(ScreenFiles)

	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	for _, msg := range runCommands(t, cmd) {
		_, cmd = m.Update(msg)
		runOutbox(t, m, session, cmd)
	}
	sent := conn.transactions(t)
	if len(sent) != 1 {
		t.Fatalf("sent %d transactions, want one preview request", len(sent))
	}
	return sent[0]
}

func testFile(name, code string, size uint32) hotline.FileNameWithInfo {
	f := hotline.FileNameWithInfo{Name: []byte(name)}
	f.Type = typeCode(code)
	binary.BigEndian.PutUint32(f.FileSize[:], size)
	return f
}

// deliver reduces msg and every message the commands it starts produce.
func deliver(t *testing.T, m *Model, msg tea.Msg) {
	t.Helper()
	_, cmd := m.Update(msg)
	for _, next := range runCommands(t, cmd) {
		deliver(t, m, next)
	}
}

func TestQuickviewShowsTextWithoutSavingIt(t *testing.T) {
	m, session := newServerUITestModel(t)
	m.downloadDir = t.TempDir()
	text := "Welcome to the server!\rRules:\r\t1. Be nice"

	request := openTestQuickview(t, m, session, testFile("Read Me", "TEXT", uint32(len(text))))
	if request.Type != hotline.TranDownloadFile ||
		string(request.GetField(hotline.FieldFileName).Data) != "Read Me" ||
		!bytes.Equal(request.GetField(hotline.FieldFilePath).Data, hotline.EncodeFilePath("Docs")) ||
		!bytes.Equal(request.GetField(hotline.FieldFileTransferOptions).Data, []byte{0, 2}) {
		t.Fatalf("preview request = %#v", request)
	}
	if m.visibleScreen() != ScreenQuickview || session.quickviewScreen == nil || !session.quickviewScreen.loading {
		t.Fatalf("visible screen = %v, want a loading quickview", m.visibleScreen())
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "Quickview · Read Me") || !strings.Contains(view, "Loading preview") {
		t.Fatalf("loading view:\n%s", view)
	}

	refNum := [4]byte{1, 2, 3, 4}
	// Mobius follows the data fork with a resource fork header, which the
	// preview leaves unread.
	quickviewTestServer(t, m, refNum, append([]byte(text), "MACR"...))
	deliver(t, m, SessionMsg{SessionID: session.ID, Msg: downloadReplyMsg{
		txID: request.ID, refNum: refNum, transferSize: uint32(len(text)), fileSize: uint32(len(text)),
	}})

	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"Welcome to the server!", "Rules:", "    1. Be nice"} {
		if !strings.Contains(view, want) {
			t.Fatalf("preview lacks %q:\n%s", want, view)
		}
	}
	if active, done := m.taskManager.GetActive(), m.taskManager.GetCompleted(10); len(active)+len(done) != 0 {
		t.Fatalf("a preview made transfer tasks: %v %v", active, done)
	}
	if entries, _ := os.ReadDir(m.downloadDir); len(entries) != 0 {
		t.Fatalf("a preview saved files: %v", entries)
	}

	deliver(t, m, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if m.visibleScreen() != ScreenFiles || session.quickviewScreen != nil {
		t.Fatalf("after closing, visible screen = %v, quickview = %v", m.visibleScreen(), session.quickviewScreen)
	}
}

func TestQuickviewShowsAPictureInItsPanel(t *testing.T) {
	m, session := newServerUITestModel(t)
	data := encodePNG(t, 64, 32)

	request := openTestQuickview(t, m, session, testFile("logo.png", "TEXT", uint32(len(data))))
	refNum := [4]byte{9, 9, 9, 9}
	quickviewTestServer(t, m, refNum, data)
	deliver(t, m, SessionMsg{SessionID: session.ID, Msg: downloadReplyMsg{
		txID: request.ID, refNum: refNum, transferSize: uint32(len(data)), fileSize: uint32(len(data)),
	}})

	view := m.View()
	if len(view.Images) != 1 {
		t.Fatalf("view has %d pictures, want the preview", len(view.Images))
	}
	img := view.Images[0]
	if img.Width <= 0 || img.Height <= 0 || img.Width > 2*7 {
		t.Fatalf("picture box = %dx%d, want at most twice the picture's natural 7 columns", img.Width, img.Height)
	}
	// The picture sits on blank panel cells, inside the panel's frame.
	lines := strings.Split(ansi.Strip(view.Content), "\n")
	for y := img.Y; y < img.Y+img.Height; y++ {
		row := []rune(lines[y])
		if strings.TrimSpace(string(row[img.X:img.X+img.Width])) != "" {
			t.Fatalf("row %d under the picture is not blank: %q", y, lines[y])
		}
		if !strings.ContainsRune(string(row[:img.X]), '│') || !strings.ContainsRune(string(row[img.X+img.Width:]), '│') {
			t.Fatalf("row %d: the picture is outside the panel: %q", y, lines[y])
		}
	}
	if footer := ansi.Strip(view.Content); strings.Contains(footer, "page down") {
		t.Fatalf("a picture's help offers scrolling:\n%s", footer)
	}
	if !strings.Contains(ansi.Strip(view.Content), "64×32 PNG") {
		t.Fatalf("preview lacks the picture's size:\n%s", ansi.Strip(view.Content))
	}

	// Closing the preview takes the picture away and repaints.
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	for _, msg := range runCommands(t, cmd) {
		_, _ = m.Update(msg)
	}
	if images := m.View().Images; len(images) != 0 || m.visibleScreen() != ScreenFiles {
		t.Fatalf("after closing: screen %v with %d pictures", m.visibleScreen(), len(images))
	}
}

func TestQuickviewShowsTheServersRefusal(t *testing.T) {
	m, session := newServerUITestModel(t)
	request := openTestQuickview(t, m, session, testFile("secret.txt", "TEXT", 10))

	reply := &hotline.Transaction{ID: request.ID, ErrorCode: [4]byte{0, 0, 0, 1}, Fields: []hotline.Field{
		hotline.NewField(hotline.FieldError, []byte("You are not allowed to download files.")),
	}}
	collector := &messageCollector{}
	m.messageSink = collector.send
	if _, err := m.makeSessionHandler(session.ID, m.HandleDownloadFile)(context.Background(), nil, reply); err != nil {
		t.Fatal(err)
	}
	for _, msg := range collector.all() {
		deliver(t, m, msg)
	}

	if m.visibleScreen() != ScreenQuickview {
		t.Fatalf("visible screen = %v, want the quickview showing the refusal", m.visibleScreen())
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "not allowed to download") {
		t.Fatalf("preview lacks the refusal:\n%s", view)
	}
	if len(session.pendingQuickviews) != 0 {
		t.Fatal("the refused preview is still pending")
	}
}

func TestQuickviewClosedBeforeTheReplyIgnoresIt(t *testing.T) {
	m, session := newServerUITestModel(t)
	request := openTestQuickview(t, m, session, testFile("notes.txt", "TEXT", 10))
	deliver(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if len(session.pendingQuickviews) != 0 || session.quickviewScreen != nil {
		t.Fatal("closing the preview left it pending")
	}

	m.networkDial = func(context.Context, string, string) (net.Conn, error) {
		t.Error("a closed preview was downloaded")
		return nil, errors.New("unexpected dial")
	}
	_, cmd := m.Update(SessionMsg{SessionID: session.ID, Msg: downloadReplyMsg{txID: request.ID, transferSize: 10}})
	if cmd != nil {
		t.Fatal("the reply to a closed preview started a download")
	}
	if m.visibleScreen() != ScreenFiles {
		t.Fatalf("visible screen = %v, want files", m.visibleScreen())
	}
}

func TestQuickviewOfUnsupportedFilesSaysSo(t *testing.T) {
	m, session := newServerUITestModel(t)
	conn := attachRecordingClient(m, session)
	session.filesScreen = NewFilesScreen(m)
	session.filesScreen.SetFiles([]hotline.FileNameWithInfo{
		testFile("Installer.sit", "SIT!", 100),
		testFile("huge.jpg", "JPEG", maxQuickviewImageBytes+1),
	})
	m.PushScreen(ScreenFiles)

	for i, want := range []string{"No quickview", "Too large"} {
		session.filesScreen.list.Select(i)
		deliver(t, m, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
		if m.visibleScreen() != ScreenFiles {
			t.Fatalf("visible screen = %v, want files", m.visibleScreen())
		}
		if len(m.toasts) == 0 || !strings.Contains(m.toasts[len(m.toasts)-1].text, want) {
			t.Fatalf("toasts = %#v, want %q", m.toasts, want)
		}
	}
	if sent := conn.transactions(t); len(sent) != 0 {
		t.Fatalf("sent %#v for files that can't be previewed", sent)
	}
}

func TestQuickviewIsCancelledWithItsSession(t *testing.T) {
	m, session := newServerUITestModel(t)
	request := openTestQuickview(t, m, session, testFile("notes.txt", "TEXT", 10))

	// The server agrees but never sends the data.
	m.networkDial = func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		go func() { _, _ = io.Copy(io.Discard, server) }()
		return client, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	session.connectionCtx = ctx
	_, cmd := m.Update(SessionMsg{SessionID: session.ID, Msg: downloadReplyMsg{txID: request.ID, transferSize: 10}})
	if cmd == nil {
		t.Fatal("the reply started no download")
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	cancel()
	msg := (<-done).(SessionMsg).Msg.(quickviewLoadedMsg)
	if !errors.Is(msg.err, context.Canceled) {
		t.Fatalf("download error = %v, want cancelled", msg.err)
	}
}

func TestRejectedFileDownloadFailsItsTask(t *testing.T) {
	m := newTestModel(t)
	session := activateTestSessionScreen(m, "rejected", ScreenServerUI)
	collector := &messageCollector{}
	m.messageSink = collector.send
	task := &Task{ID: "rejected-task", Status: TaskPending}
	m.taskManager.Add(task)
	txID := [4]byte{0, 0, 0, 7}
	session.pendingDownloads[txID] = task.ID

	reply := &hotline.Transaction{ID: txID, ErrorCode: [4]byte{0, 0, 0, 1}, Fields: []hotline.Field{
		hotline.NewField(hotline.FieldError, []byte("File not found.")),
	}}
	if _, err := m.makeSessionHandler(session.ID, m.HandleDownloadFile)(context.Background(), nil, reply); err != nil {
		t.Fatal(err)
	}
	_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: onlyScopedMessage(t, collector.all(), session.ID)})
	if task.Status != TaskFailed || len(session.pendingDownloads) != 0 {
		t.Fatalf("task = %#v, pending = %v", task, session.pendingDownloads)
	}
}

func TestQuickviewOfAnEmptyFileSaysSo(t *testing.T) {
	m, session := newServerUITestModel(t)
	screen := NewQuickviewScreen(m, 1, "empty.txt", 0)
	screen.SetContent(session.ID, quickviewContent{kind: quickviewText})
	if view := ansi.Strip(screen.View().Content); !strings.Contains(view, "This file is empty.") {
		t.Fatalf("empty preview:\n%s", view)
	}
}
