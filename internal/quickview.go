package internal

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/go-hotline"
	"github.com/jhalter/mobius-hotline-client/pict" // registers PICT with image.Decode
)

// Quickview previews a file without saving it. The download request carries
// the optional file transfer options field; a server that honors it sends
// the file's data fork alone, without the flattened file object around it,
// and gives the data fork's size as the transfer size. Classic clients used
// it to preview TEXT, JPEG, GIF, BMP and PICT files.

// quickviewTransferOption is the file transfer options value that asks for a
// preview.
var quickviewTransferOption = []byte{0x00, 0x02}

const (
	// maxQuickviewTextBytes is how much of a text file is previewed. A
	// longer file is cut short and says so.
	maxQuickviewTextBytes = 256 << 10
	// maxQuickviewImageBytes bounds the size of a picture to preview; a
	// picture can't be shown in part.
	maxQuickviewImageBytes = 8 << 20
	// maxQuickviewPixels bounds a picture's decoded size, so a small file
	// can't claim a huge canvas.
	maxQuickviewPixels = 40 << 20
)

// quickviewKind is what a preview shows.
type quickviewKind int

const (
	quickviewNone quickviewKind = iota
	quickviewText
	quickviewImage
	quickviewBookmark // a Hotline bookmark file, which names a server
)

var quickviewImageExtensions = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".jpe": true, ".gif": true,
	".pict": true, ".pct": true, ".pic": true,
}

var quickviewTextExtensions = map[string]bool{
	".txt": true, ".text": true, ".md": true, ".markdown": true, ".mdown": true,
	".mkd": true, ".mkdn": true, ".nfo": true,
	".diz": true, ".log": true, ".csv": true, ".tsv": true, ".json": true,
	".xml": true, ".htm": true, ".html": true, ".css": true, ".ini": true,
	".cfg": true, ".conf": true, ".yml": true, ".yaml": true, ".toml": true,
	".me": true, ".1st": true, ".asc": true, ".hqx": true, ".srt": true,
	".c": true, ".h": true, ".go": true, ".py": true, ".rb": true, ".js": true,
	".sh": true, ".pl": true, ".rs": true, ".java": true, ".swift": true,
}

// quickviewKindFor says whether a file can be previewed and how. A file's
// extension decides first; a classic Mac file often has none, so its type
// code decides then. Servers such as Mobius type files with an unknown
// extension as TEXT, so a TEXT code counts only for a file without a
// recognized extension: the preview checks that the data really is text.
func quickviewKindFor(name string, typeCode hotline.FourCC) quickviewKind {
	if isHotlineBookmarkFile(name, typeCode) {
		return quickviewBookmark
	}
	ext := strings.ToLower(path.Ext(name))
	switch {
	case quickviewImageExtensions[ext]:
		return quickviewImage
	case quickviewTextExtensions[ext]:
		return quickviewText
	}
	switch typeCode {
	case "JPEG", "GIFf", "PNGf", "PICT":
		return quickviewImage
	case "TEXT", "ttro":
		if ext == "" || !strings.ContainsFunc(ext[1:], unicode.IsLetter) {
			return quickviewText
		}
	}
	return quickviewNone
}

// quickviewContent is a downloaded preview, ready to show.
type quickviewContent struct {
	text      string          // the text, for a text preview
	truncated bool            // the text is the start of a longer file
	picture   serverBanner    // the picture's frames, for an image preview
	format    string          // the picture's format, such as "png"
	bounds    image.Point     // the picture's size in pixels
	bookmark  hotlineBookmark // the server, for a bookmark file
	kind      quickviewKind   // what was decoded, which the data decides
}

// quickviewLoadedMsg carries a finished preview, or why it failed, to the
// session that asked for it. seq names the request.
type quickviewLoadedMsg struct {
	seq     uint64
	content quickviewContent
	err     error
}

// quickviewReply is the server's answer to a preview request.
type quickviewReply struct {
	refNum       [4]byte
	transferSize uint32
}

// fetchQuickview downloads a preview over the transfer port and decodes it.
// Cancelling ctx closes the connection.
func fetchQuickview(ctx context.Context, serverAddr string, reply quickviewReply, kind quickviewKind, dialContext dialContextFunc) (quickviewContent, error) {
	ftAddr, err := fileTransferAddress(serverAddr)
	if err != nil {
		return quickviewContent{}, fmt.Errorf("invalid server address: %w", err)
	}
	dialCtx, cancelDial := context.WithTimeout(ctx, fileTransferDialTimeout)
	conn, err := dialContext(dialCtx, "tcp", ftAddr)
	cancelDial()
	if err != nil {
		return quickviewContent{}, fmt.Errorf("connection failed: %w", err)
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	handshake := make([]byte, 16)
	copy(handshake[0:4], hotline.HTXF)
	copy(handshake[4:8], reply.refNum[:])
	if err := writeFull(conn, handshake); err != nil {
		return quickviewContent{}, cancelledOr(ctx, fmt.Errorf("handshake failed: %w", err))
	}

	limit := int64(maxQuickviewTextBytes)
	switch kind {
	case quickviewImage:
		limit = maxQuickviewImageBytes
	case quickviewBookmark:
		limit = maxQuickviewBookmarkBytes
	}
	data, truncated, err := readQuickviewData(conn, reply.transferSize, limit)
	if err != nil {
		return quickviewContent{}, cancelledOr(ctx, err)
	}
	switch {
	case kind == quickviewImage && truncated:
		return quickviewContent{}, fmt.Errorf("the picture is larger than %s", formatBytes(maxQuickviewImageBytes))
	case kind == quickviewBookmark:
		if truncated {
			return quickviewContent{}, errNotHotlineBookmark
		}
		return decodeBookmarkQuickview(data)
	}
	return decodeQuickview(data, truncated)
}

// cancelledOr reports a cancelled preview as cancelled rather than as the
// error closing its connection caused.
func cancelledOr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// readQuickviewData reads up to limit bytes of a preview's data fork. A server
// that honors the transfer option sends the data fork alone, transferSize
// bytes long; one that doesn't sends the whole flattened file object, and the
// data fork is found inside it. truncated reports that the data fork was
// longer than limit.
func readQuickviewData(conn io.Reader, transferSize uint32, limit int64) (data []byte, truncated bool, err error) {
	if transferSize == 0 {
		return nil, false, nil
	}
	head := make([]byte, min(int64(transferSize), flattenedFileHeaderSize))
	if _, err := io.ReadFull(conn, head); err != nil {
		return nil, false, fmt.Errorf("read preview: %w", err)
	}
	size := int64(transferSize)
	if isFlattenedFileHeader(head) {
		if size, err = skipToDataFork(conn, head, transferSize); err != nil {
			return nil, false, err
		}
		head = nil
	}

	want := min(size, limit)
	data = make([]byte, want)
	n := copy(data, head)
	if _, err := io.ReadFull(conn, data[n:]); err != nil {
		return nil, false, fmt.Errorf("read preview: %w", err)
	}
	return data, size > limit, nil
}

// isFlattenedFileHeader reports whether head starts a flattened file object,
// which begins "FILP" and version 1.
func isFlattenedFileHeader(head []byte) bool {
	return len(head) == flattenedFileHeaderSize &&
		string(head[0:4]) == "FILP" &&
		binary.BigEndian.Uint16(head[4:6]) == 1
}

// skipToDataFork reads past a flattened file object's information fork and
// returns the size of the data fork that follows.
func skipToDataFork(conn io.Reader, header []byte, transferSize uint32) (int64, error) {
	if _, err := parseFlattenedFileHeader(header); err != nil {
		return 0, fmt.Errorf("invalid preview header: %w", err)
	}
	forkHeader := make([]byte, flattenedForkHeaderSize)
	if _, err := io.ReadFull(conn, forkHeader); err != nil {
		return 0, fmt.Errorf("read info fork header: %w", err)
	}
	infoSize, err := parseFlattenedForkHeader(forkHeader, "INFO", transferSize)
	if err != nil {
		return 0, fmt.Errorf("invalid info fork header: %w", err)
	}
	if _, err := io.CopyN(io.Discard, conn, int64(infoSize)); err != nil {
		return 0, fmt.Errorf("read info fork: %w", err)
	}
	if _, err := io.ReadFull(conn, forkHeader); err != nil {
		return 0, fmt.Errorf("read data fork header: %w", err)
	}
	dataSize, err := parseFlattenedForkHeader(forkHeader, "DATA", transferSize)
	if err != nil {
		return 0, fmt.Errorf("invalid data fork header: %w", err)
	}
	return int64(dataSize), nil
}

// errQuickviewBinary reports data that is neither a picture nor text.
var errQuickviewBinary = errors.New("this file can't be previewed")

// errQuickviewDrawing reports a PICT picture made only of drawing commands,
// which the PICT decoder does not draw.
var errQuickviewDrawing = errors.New("this picture is a drawing, which can't be previewed; only bitmap PICT pictures can")

// decodeBookmarkQuickview reads a Hotline bookmark file's preview.
func decodeBookmarkQuickview(data []byte) (quickviewContent, error) {
	bookmark, err := parseHotlineBookmark(data)
	if err != nil {
		return quickviewContent{}, err
	}
	return quickviewContent{kind: quickviewBookmark, bookmark: bookmark}, nil
}

// decodeQuickview decides from the data itself what a preview shows: a
// Hotline bookmark or a picture in a format the client decodes, otherwise
// text, unless the data looks binary.
func decodeQuickview(data []byte, truncated bool) (quickviewContent, error) {
	if !truncated && isHotlineBookmarkData(data) {
		if content, err := decodeBookmarkQuickview(data); err == nil {
			return content, nil
		}
	}
	if !truncated {
		if config, format, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
			if config.Width <= 0 || config.Height <= 0 {
				return quickviewContent{}, errors.New("the picture is empty")
			}
			if int64(config.Width)*int64(config.Height) > maxQuickviewPixels {
				return quickviewContent{}, fmt.Errorf("the picture is too large to preview (%d×%d)", config.Width, config.Height)
			}
			picture, err := decodePicture(data, maxQuickviewPixels)
			if errors.Is(err, pict.ErrNoImage) {
				return quickviewContent{}, errQuickviewDrawing
			}
			if err != nil || len(picture.frames) == 0 {
				return quickviewContent{}, fmt.Errorf("the picture could not be read: %w", err)
			}
			return quickviewContent{
				kind:    quickviewImage,
				picture: picture,
				format:  format,
				bounds:  image.Pt(config.Width, config.Height),
			}, nil
		}
	}
	if looksBinary(data) {
		return quickviewContent{}, errQuickviewBinary
	}
	if truncated {
		data = trimPartialRune(data)
	}
	return quickviewContent{kind: quickviewText, text: printableText(data), truncated: truncated}, nil
}

// looksBinary reports whether data is unlikely to be text: it has NUL bytes,
// or many control characters that text doesn't use.
func looksBinary(data []byte) bool {
	sample := data[:min(len(data), 8<<10)]
	if bytes.IndexByte(sample, 0) >= 0 {
		return true
	}
	control := 0
	for _, b := range sample {
		if b < 0x20 && b != '\n' && b != '\r' && b != '\t' && b != '\f' && b != 0x1b {
			control++
		}
	}
	return control*10 > len(sample)
}

// trimPartialRune drops a UTF-8 sequence cut off at the end of data, so a
// file cut short isn't mistaken for Mac Roman text.
func trimPartialRune(data []byte) []byte {
	for i := 1; i < utf8.UTFMax && i <= len(data); i++ {
		if utf8.RuneStart(data[len(data)-i]) {
			if !utf8.FullRune(data[len(data)-i:]) {
				return data[:len(data)-i]
			}
			break
		}
	}
	return data
}

// printableText turns a text file's bytes into text that is safe to draw:
// decoded from Mac Roman when it isn't UTF-8, with classic Mac and Windows
// line endings made Unix ones, tabs expanded, and escape sequences and
// control characters, which could drive the terminal, removed.
func printableText(data []byte) string {
	text := ansi.Strip(hotlineText(data))
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	var b strings.Builder
	b.Grow(len(text))
	col := 0
	for _, r := range text {
		switch {
		case r == '\n':
			b.WriteRune(r)
			col = 0
		case r == '\t':
			spaces := 4 - col%4
			b.WriteString(strings.Repeat(" ", spaces))
			col += spaces
		case r == utf8.RuneError, unicode.IsControl(r), r == '\u2028', r == '\u2029',
			unicode.Is(unicode.Bidi_Control, r):
			// Dropped: control characters, and bidirectional overrides that
			// would reorder the text around them.
		default:
			b.WriteRune(r)
			col++
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
