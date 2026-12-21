package internal

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"os"
	"strings"
	"testing"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// encodeTestBookmark builds a Hotline bookmark file's data fork.
func encodeTestBookmark(login, password, addr string) []byte {
	data := make([]byte, hotlineBookmarkSize)
	copy(data, "HTsc")
	binary.BigEndian.PutUint16(data[4:6], 1)
	offset := hotlineBookmarkHeaderSize
	for i, field := range []string{login, password, addr} {
		size := []int{hotlineBookmarkLoginSize, hotlineBookmarkPassSize, hotlineBookmarkAddrSize}[i]
		binary.BigEndian.PutUint16(data[offset:], uint16(len(field)))
		copy(data[offset+2:offset+2+size], field)
		offset += 2 + size
	}
	return data
}

func TestParseHotlineBookmarkReadsAClassicClientsFile(t *testing.T) {
	// Saved by the classic Hotline client, as The Mobius Strip offers it.
	data, err := os.ReadFile("testdata/The Mobius Strip.hbm")
	if err != nil {
		t.Fatal(err)
	}
	bookmark, err := parseHotlineBookmark(data)
	if err != nil || bookmark != (hotlineBookmark{Addr: "mobius.trtphotl.com"}) {
		t.Fatalf("bookmark = %+v, %v", bookmark, err)
	}
}

func TestParseHotlineBookmark(t *testing.T) {
	bookmark, err := parseHotlineBookmark(encodeTestBookmark("admin", "s3cret", "10.0.0.2:5600"))
	if err != nil || bookmark != (hotlineBookmark{Addr: "10.0.0.2:5600", Login: "admin", Password: "s3cret"}) {
		t.Fatalf("bookmark = %+v, %v", bookmark, err)
	}

	// Classic clients write Mac Roman.
	bookmark, err = parseHotlineBookmark(encodeTestBookmark("Jos\x8e", "", "example.com"))
	if err != nil || bookmark.Login != "José" {
		t.Fatalf("Mac Roman login = %+v, %v", bookmark, err)
	}

	tooLong := encodeTestBookmark("guest", "", "example.com")
	binary.BigEndian.PutUint16(tooLong[hotlineBookmarkHeaderSize:], hotlineBookmarkLoginSize+1)
	unversioned := encodeTestBookmark("guest", "", "example.com")
	binary.BigEndian.PutUint16(unversioned[4:6], 0)
	for name, data := range map[string][]byte{
		"empty":            nil,
		"short":            encodeTestBookmark("guest", "", "example.com")[:hotlineBookmarkSize-1],
		"not a bookmark":   append([]byte("TEXT"), make([]byte, hotlineBookmarkSize)...),
		"no address":       encodeTestBookmark("guest", "", ""),
		"field overflows":  tooLong,
		"version 0":        unversioned,
		"address is words": encodeTestBookmark("guest", "", "not an address"),
	} {
		if _, err := parseHotlineBookmark(data); !errors.Is(err, errNotHotlineBookmark) {
			t.Errorf("%s: err = %v, want errNotHotlineBookmark", name, err)
		}
	}
}

func TestBookmarkFileHelpers(t *testing.T) {
	for addr, want := range map[string]string{
		"example.com":      "example.com:5500",
		"example.com:5600": "example.com:5600",
		"10.0.0.2":         "10.0.0.2:5500",
		"::1":              "[::1]:5500",
		"[::1]:5501":       "[::1]:5501",
	} {
		if got := bookmarkAddress(addr); got != want {
			t.Errorf("bookmarkAddress(%q) = %q, want %q", addr, got, want)
		}
	}
	for name, want := range map[string]string{
		"The Mobius Strip": "The Mobius Strip",
		"Retro Room.hbm":   "Retro Room",
		"Retro Room.HBM":   "Retro Room",
		".hbm":             ".hbm",
	} {
		if got := bookmarkFileServerName(name); got != want {
			t.Errorf("bookmarkFileServerName(%q) = %q, want %q", name, got, want)
		}
	}
	if !isHotlineBookmarkFile("The Mobius Strip", typeCode("HTbm")) || !isHotlineBookmarkFile("server.hbm", typeCode("????")) ||
		isHotlineBookmarkFile("notes.txt", typeCode("TEXT")) {
		t.Fatal("isHotlineBookmarkFile misjudges")
	}
	if !sameBookmarkServer(Bookmark{Addr: "Example.com"}, Bookmark{Addr: "example.com:5500"}) ||
		sameBookmarkServer(Bookmark{Addr: "example.com"}, Bookmark{Addr: "example.com", Login: "admin"}) {
		t.Fatal("sameBookmarkServer misjudges")
	}
}

func TestQuickviewKindForBookmarks(t *testing.T) {
	if got := quickviewKindFor("The Mobius Strip", typeCode("HTbm")); got != quickviewBookmark {
		t.Fatalf("HTbm file kind = %v", got)
	}
	if got := quickviewKindFor("Retro Room.hbm", typeCode("TEXT")); got != quickviewBookmark {
		t.Fatalf(".hbm file kind = %v", got)
	}
	// A bookmark typed as text is still read as one.
	content, err := decodeQuickview(encodeTestBookmark("guest", "", "example.com"), false)
	if err != nil || content.kind != quickviewBookmark || content.bookmark.Addr != "example.com" {
		t.Fatalf("decoded = %+v, %v", content, err)
	}
}

// openTestBookmarkQuickview previews a bookmark file in a server's files.
func openTestBookmarkQuickview(t *testing.T, m *Model, session *ServerSession, name string, data []byte) {
	t.Helper()
	request := openTestQuickview(t, m, session, testFile(name, "HTbm", uint32(len(data))))
	refNum := [4]byte{4, 3, 2, 1}
	quickviewTestServer(t, m, refNum, data)
	deliver(t, m, SessionMsg{SessionID: session.ID, Msg: downloadReplyMsg{
		txID: request.ID, refNum: refNum, transferSize: uint32(len(data)), fileSize: uint32(len(data)),
	}})
}

func TestQuickviewShowsABookmarkAndSavesIt(t *testing.T) {
	m, session := newServerUITestModel(t)
	writes := recordPreferenceWrites(m)
	m.prefs.Bookmarks = []Bookmark{{Name: "Other", Addr: "other.example:5500", Login: "guest"}}

	openTestBookmarkQuickview(t, m, session, "Retro Room.hbm", encodeTestBookmark("member", "hunter2", "retro.example"))
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"Retro Room", "Hotline bookmark", "retro.example:5500", "member", "••••••••", "enter join server", "s save to bookmarks"} {
		if !strings.Contains(view, want) {
			t.Fatalf("bookmark preview lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "hunter2") {
		t.Fatalf("bookmark preview shows the password:\n%s", view)
	}

	deliver(t, m, tea.KeyPressMsg{Code: 's', Text: "s"})
	want := Bookmark{Name: "Retro Room", Addr: "retro.example:5500", Login: "member", Password: "hunter2"}
	if len(*writes) != 1 || len(m.prefs.Bookmarks) != 2 || m.prefs.Bookmarks[1] != want {
		t.Fatalf("writes = %d, bookmarks = %+v", len(*writes), m.prefs.Bookmarks)
	}
	view = ansi.Strip(m.View().Content)
	if !strings.Contains(view, "In your bookmarks") || strings.Contains(view, "save to bookmarks") {
		t.Fatalf("saved bookmark preview:\n%s", view)
	}

	// Saving again changes nothing.
	deliver(t, m, tea.KeyPressMsg{Code: 's', Text: "s"})
	if len(*writes) != 1 || len(m.prefs.Bookmarks) != 2 {
		t.Fatalf("saved twice: writes = %d, bookmarks = %+v", len(*writes), m.prefs.Bookmarks)
	}
}

func TestQuickviewOfABookmarkAlreadySavedSaysSo(t *testing.T) {
	m, session := newServerUITestModel(t)
	m.prefs.Bookmarks = []Bookmark{{Name: "The Mobius Strip", Addr: "mobius.trtphotl.com:5500", Login: ""}}
	data, err := os.ReadFile("testdata/The Mobius Strip.hbm")
	if err != nil {
		t.Fatal(err)
	}

	openTestBookmarkQuickview(t, m, session, "The Mobius Strip", data)
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "In your bookmarks") || !strings.Contains(view, "guest") || !strings.Contains(view, "none") {
		t.Fatalf("bookmark preview:\n%s", view)
	}
}

func TestQuickviewJoinsABookmarksServer(t *testing.T) {
	m, session := newServerUITestModel(t)
	openTestBookmarkQuickview(t, m, session, "The Mobius Strip", encodeTestBookmark("guest", "", "mobius.trtphotl.com"))

	dialed := make(chan string, 1)
	m.networkDial = func(_ context.Context, _, address string) (net.Conn, error) {
		dialed <- address
		return nil, errors.New("offline")
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	msgs := runCommands(t, cmd)
	if len(msgs) != 1 {
		t.Fatalf("enter produced %v", msgs)
	}
	_, cmd = m.Update(msgs[0])
	if session.quickviewScreen != nil || m.CurrentScreen() != ScreenLoading {
		t.Fatalf("after join: quickview = %v, screen = %v", session.quickviewScreen, m.CurrentScreen())
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "The Mobius Strip") {
		t.Fatalf("connecting view:\n%s", view)
	}
	for _, msg := range runCommands(t, cmd) {
		if _, spinning := msg.(spinner.TickMsg); !spinning {
			deliver(t, m, msg)
		}
	}
	if got := <-dialed; got != "mobius.trtphotl.com:5500" {
		t.Fatalf("dialed %q", got)
	}
	// The failed connection leaves the user in the files they came from.
	if m.visibleScreen() != ScreenModal || m.PreviousScreen() != ScreenFiles {
		t.Fatalf("after the failure: screen = %v over %v", m.visibleScreen(), m.PreviousScreen())
	}
}
