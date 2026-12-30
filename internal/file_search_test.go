package internal

import (
	"context"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
	"github.com/jhalter/hotline/hotlinetest"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

func TestFileSearchNegotiation(t *testing.T) {
	const offered = hotline.LargeFiles | hotline.CapabilityFileSearch
	for _, confirmed := range []hotline.Capabilities{0, hotline.LargeFiles, hotline.CapabilityFileSearch, offered} {
		m, _ := newServerUITestModel(t)
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		a, b := net.Pipe()
		defer func() { _ = b.Close() }()
		var fields []hotline.Field
		if confirmed != 0 {
			fields = append(fields, confirmed.Field())
		}
		offer := make(chan *hotline.Transaction, 1)
		go func() {
			req, _ := hotlinetest.ServeLogin(b, fields...)
			offer <- req
		}()
		req := testConnectRequest("test.local", false)
		attempt := m.connectServer(ctx, req, func(context.Context, string, string) (net.Conn, error) { return a, nil })
		if attempt.err != nil {
			t.Fatal(attempt.err)
		}
		session := attempt.session
		defer session.Disconnect()
		login := <-offer
		if login == nil || hotline.LoginCapabilities(login) != offered {
			t.Fatalf("expected both capabilities in login when server confirms %#x", confirmed)
		}
		if got := session.hlClient.Capabilities(); got != confirmed {
			t.Fatalf("negotiated %#x, want %#x", got, confirmed)
		}
		m.sessions = []*ServerSession{session}
		screen := NewFilesScreen(m)
		session.filesScreen = screen
		screen.bindSearch(session)
		screen.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
		if (screen.search != nil) != confirmed.Has(hotline.CapabilityFileSearch) {
			t.Fatalf("unexpected search availability with capabilities %#x", confirmed)
		}
		if screen.search == nil {
			continue
		}
		go func() { _ = session.hlClient.Serve(ctx) }()
		sc := screen.search
		screen.filePath = []string{"Library"}
		sc.input.SetValue("🔎")
		if _, cmd := screen.Update(tea.KeyPressMsg{Code: tea.KeyEnter}); cmd != nil || !strings.Contains(sc.status, "Mac Roman") {
			t.Fatal("sent unencodable query")
		}
		sc.input.SetValue("\u00A0")
		if _, cmd := screen.Update(tea.KeyPressMsg{Code: tea.KeyEnter}); cmd != nil {
			t.Fatal("sent blank query")
		}
		sc.input.SetValue(" memo ")
		_, cmd := screen.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if cmd == nil {
			t.Fatal("no search sent")
		}
		done := make(chan tea.Msg, 1)
		go func() { done <- cmd() }()
		_ = b.SetDeadline(time.Now().Add(3 * time.Second))
		request, err := hotline.ReadTransaction(b)
		if err != nil {
			t.Fatal(err)
		}
		search, err := hotline.ParseFileSearch(request)
		if err != nil || request.Type != hotline.TranSearchFiles || string(search.Query) != " memo " || !slices.Equal(search.Path, []string{"Library"}) {
			t.Fatalf("search = %+v %v", search, err)
		}
		h := hotline.FileSearchHit{Parent: hotline.FilePath{"Library", "Notes"}, Item: hotline.FileNameWithInfo{Type: "TEXT", Creator: "ttxt", Size: 3, Name: []byte("Memo.txt")}}
		if confirmed.Has(hotline.LargeFiles) {
			n := uint64(1)<<32 + 123
			h.Size64 = &n
		}
		hit, err := h.Field()
		if err != nil {
			t.Fatal(err)
		}
		reply, err := (hotline.Transaction{IsReply: true, ID: request.ID, Fields: []hotline.Field{hotline.SearchStatus(true), hit}}).MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		if _, err = b.Write(reply); err != nil {
			t.Fatal(err)
		}
		select {
		case msg := <-done:
			m.Update(msg)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		view := screen.View().Content
		for _, want := range []string{"Memo.txt", "Notes", "Partial results"} {
			if !strings.Contains(view, want) {
				t.Fatalf("missing %q in %s", want, view)
			}
		}
		for _, key := range []tea.KeyPressMsg{{Code: tea.KeyEnter}, {Code: tea.KeyTab}, {Code: tea.KeySpace}, {Code: 'd', Mod: tea.ModCtrl}} {
			_, cmd := screen.Update(key)
			if cmd == nil {
				t.Fatalf("no action for %s", key.String())
			}
			var path []string
			switch msg := cmd().(type) {
			case FilesDownloadMsg:
				path = msg.FilePath
			case FilesGetInfoMsg:
				path = msg.FilePath
			case FilesQuickviewMsg:
				if msg.FileSize != int64(h.Size()) {
					t.Fatalf("preview size %d want %d", msg.FileSize, h.Size())
				}
				path = msg.FilePath
			default:
				t.Fatalf("action %T", msg)
			}
			if !slices.Equal(path, h.Parent) {
				t.Fatalf("%s used %q", key.String(), path)
			}
		}
		screen.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		if screen.search != nil || !slices.Equal(screen.filePath, []string{"Library"}) {
			t.Fatal("lost original folder")
		}
	}
}

func TestFileSearchStaleReply(t *testing.T) {
	m, s := newServerUITestModel(t)
	screen := NewFilesScreen(m)
	s.filesScreen = screen
	screen.searchEnabled = true
	screen.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
	old := screen.search
	screen.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	screen.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
	m.Update(SessionMsg{SessionID: s.ID, Msg: searchAnswered{panel: old}})
	if screen.search.status != "" {
		t.Fatal("stale results")
	}
	screen.search.editing = false
	screen.search.accept(searchAnswered{results: hotline.FileSearchResults{Hits: []hotline.FileSearchHit{{Parent: hotline.FilePath{"Docs"}, Item: folderItem("Letters")}}}})
	_, cmd := screen.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if msg := cmd().(FilesNavigateMsg); !slices.Equal(msg.Path, []string{"Docs", "Letters"}) {
		t.Fatal(msg)
	}
	screen.bindSearch(newTestSession("new"))
	if screen.searchEnabled || screen.search != nil {
		t.Fatal("inherited a previous session's search")
	}
}

func TestFileSearchLayout(t *testing.T) {
	m, s := newServerUITestModel(t)
	screen := NewFilesScreen(m)
	s.filesScreen = screen
	screen.searchEnabled = true
	screen.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
	panel := screen.search
	panel.input.SetValue(strings.Repeat("x", 255))
	panel.input.SetCursor(200)
	style.OnSubscreenClip = func(title string) { t.Errorf("%s clipped at %dx%d", title, screen.width, screen.height) }
	defer func() { style.OnSubscreenClip = nil }()
	for _, size := range fitSizes {
		screen.SetSize(size[0], size[1])
		if panel.input.Position() != 200 {
			t.Fatal("resize moved search cursor")
		}
		for _, editing := range []bool{true, false} {
			panel.editing = editing
			if !editing {
				panel.input.Blur()
				panel.accept(searchAnswered{results: hotline.FileSearchResults{Incomplete: true, Hits: []hotline.FileSearchHit{{Parent: hotline.FilePath{long}, Item: folderItem(long)}}}})
			}
			if problem := overflow(screen.View().Content, size[0], size[1]); problem != "" {
				t.Error(problem)
			}
		}
	}
}

func TestFileSearchErrorReasons(t *testing.T) {
	for _, tc := range []struct {
		reason uint16
		want   string
	}{
		{hotline.SearchInvalidRequest, "Invalid search"},
		{hotline.SearchFolderUnavailable, "Folder unavailable"},
		{hotline.SearchBusy, "retry later"},
		{hotline.SearchDeclined, "declined"},
		{hotline.SearchFailed, "Search failed"},
		{99, "Search failed"},
		{0, "Search failed"}, // An old server may put 4 in the header and omit the reason.
	} {
		reply := hotline.Transaction{ErrorCode: 4, Fields: []hotline.Field{hotline.NewField(hotline.FieldError, []byte("same message"))}}
		if tc.reason != 0 {
			reply.Fields = append(reply.Fields, hotline.SearchErrorField(tc.reason))
		}
		_, err := hotline.ParseFileSearchResults(&reply)
		p := newFileSearchPanel(80, 24)
		p.editing = false
		p.accept(searchAnswered{err: err})
		if !p.editing || !strings.Contains(p.status, tc.want) {
			t.Errorf("reason %d: %s", tc.reason, p.status)
		}
	}
}

func TestFileSearchListingEncoding(t *testing.T) {
	for _, tc := range []struct {
		encoding   textEncoding
		raw, label string
	}{
		{sendMacRoman, "\xc3\xa9", "√©"},
		{sendMacRoman, "\x8e", "é"},
		{sendUTF8, "\xc3\xa9", "é"},
		{sendUTF8, "\x1b[31mname", "name"},
	} {
		panel := newFileSearchPanel(80, 24)
		hit := hotline.FileSearchHit{Parent: hotline.FilePath{tc.raw}, Item: hotline.FileNameWithInfo{Name: []byte(tc.raw)}}
		panel.accept(searchAnswered{encoding: tc.encoding, results: hotline.FileSearchResults{Hits: []hotline.FileSearchHit{hit}}})
		row := panel.list.Items()[0].(searchRow)
		if row.label != tc.label || row.Cells()[1] != "Files › "+tc.label || row.name != tc.raw || row.parent[0] != tc.raw {
			t.Errorf("unexpected listing for %q: %#v, %q", tc.raw, row, row.Cells())
		}
	}
}
