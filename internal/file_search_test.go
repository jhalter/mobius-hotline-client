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

func TestFileSearchOptIn(t *testing.T) {
	for _, tc := range []struct{ allow, confirm, large bool }{{false, true, false}, {true, false, false}, {true, true, false}, {true, true, true}} {
		m, _ := newServerUITestModel(t)
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		a, b := net.Pipe()
		defer b.Close()
		var fields []hotline.Field
		if tc.confirm {
			confirmed := hotline.CapabilityFileSearch
			if tc.large {
				confirmed |= hotline.LargeFiles
			}
			fields = append(fields, confirmed.Field())
		}
		offer := make(chan *hotline.Transaction, 1)
		go func() {
			req, _ := hotlinetest.ServeLogin(b, fields...)
			offer <- req
		}()
		req := testConnectRequest("test.local", false)
		req.searchServers = []string{"other.local:5500"}
		if tc.allow {
			req.searchServers = append(req.searchServers, "test.local:5500")
		}
		attempt := m.connectServer(ctx, req, func(context.Context, string, string) (net.Conn, error) { return a, nil })
		if attempt.err != nil {
			t.Fatal(attempt.err)
		}
		session := attempt.session
		defer session.Disconnect()
		login := <-offer
		want := hotline.LargeFiles
		if tc.allow {
			want |= hotline.CapabilityFileSearch
		}
		if login == nil || hotline.LoginCapabilities(login) != want {
			t.Fatalf("unexpected login for %+v", tc)
		}
		m.sessions = []*ServerSession{session}
		screen := NewFilesScreen(m)
		session.filesScreen = screen
		screen.bindSearch(session)
		screen.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
		if (screen.search != nil) != (tc.allow && tc.confirm) {
			t.Fatalf("search availability for %+v", tc)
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
		if tc.large {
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

func TestFileSearchErrorCodes(t *testing.T) {
	for code, want := range map[uint32]string{hotline.SearchInvalidRequest: "Invalid search", hotline.SearchFolderUnavailable: "Folder unavailable", hotline.SearchBusy: "retry later", hotline.SearchDeclined: "declined", hotline.SearchFailed: "Search failed", 99: "Search failed"} {
		p := newFileSearchPanel(80, 24)
		p.editing = false
		p.accept(searchAnswered{err: &hotline.ReplyError{Code: code, Text: "same message"}})
		if !p.editing || !strings.Contains(p.status, want) {
			t.Errorf("error %d: %s", code, p.status)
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
