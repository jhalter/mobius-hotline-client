package internal

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
	"golang.org/x/text/unicode/norm"
)

func TestTextEncodingEncode(t *testing.T) {
	for _, tc := range []struct {
		name     string
		encoding textEncoding
		text     string
		want     string
	}{
		{"plain", sendMacRoman, "hello", "hello"},
		{"accent", sendMacRoman, "café “ok”", "caf\x8e \xd2ok\xd3"},
		{"separate accent", sendMacRoman, norm.NFD.String("café"), "caf\x8e"},
		{"not in Mac Roman", sendMacRoman, "café 🎉", "café 🎉"},
		{"UTF-8", sendUTF8, "café", "café"},
	} {
		if got := tc.encoding.encode(tc.text); string(got) != tc.want {
			t.Errorf("%s: encoded as %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestSentTextUsesTheSessionsEncoding(t *testing.T) {
	for encoding, want := range map[textEncoding]string{sendMacRoman: "caf\x8e", sendUTF8: "café"} {
		m, session, conn := connectTestSession(t)
		session.encoding = encoding
		session.newsScreen = NewNewsScreen(m)
		session.loginName = "café"
		data := func(kind hotline.TranType, field hotline.FieldType) {
			t.Helper()
			sent := lastOfType(t, conn, kind)
			if got := string(sent.Field(field).Data); got != want {
				t.Errorf("%v field %v = %q, want %q", kind, field, got, want)
			}
		}

		runOutbox(t, m, session, m.handleServerSendChatMsg(ServerSendChatMsg{Text: "café"}))
		data(hotline.TranChatSend, hotline.FieldData)
		runOutbox(t, m, session, m.sendUserOptions(session))
		data(hotline.TranSetClientUserInfo, hotline.FieldUserName)
		runOutbox(t, m, session, m.handleNewsArticlePostedMsg(NewsArticlePostedMsg{Path: []string{"General"}, Subject: "café", Body: "café"}))
		data(hotline.TranPostNewsArt, hotline.FieldNewsArtTitle)
		data(hotline.TranPostNewsArt, hotline.FieldNewsArtData)
		_, cmd := m.handleFileUploadPreparedMsg(fileUploadPreparedMsg{sessionID: session.ID, fileName: "café"})
		runOutbox(t, m, session, cmd)
		data(hotline.TranUploadFile, hotline.FieldFileName)
	}
}

// A name goes back to the server as it was listed, whatever we would make of
// it ourselves.
func TestNamesFromTheServerKeepTheirBytes(t *testing.T) {
	for _, listed := range []string{"caf\x8e", "café"} {
		m, session, conn := connectTestSession(t)
		session.newsScreen = NewNewsScreen(m)
		session.newsScreen.SetCategories([]newsItem{{name: listed}})
		if view := session.newsScreen.View().Content; !strings.Contains(view, "café") {
			t.Errorf("%q is not shown as text:\n%s", listed, view)
		}
		open := runCommandAs[NewsNavigateToCategoryMsg](t, func() tea.Cmd { _, cmd := session.newsScreen.Update(specialKey(tea.KeyEnter)); return cmd }())
		runOutbox(t, m, session, m.handleNewsNavigateToCategoryMsg(open))
		sent := lastOfType(t, conn, hotline.TranGetNewsArtNameList)
		if path := sent.Field(hotline.FieldNewsPath).Data; !bytes.HasSuffix(path, append([]byte{byte(len(listed))}, listed...)) {
			t.Errorf("asked for path %q, want the name %q", path, listed)
		}

		// The rest of an unfinished upload goes to the name that the server lists.
		session.filesScreen = NewFilesScreen(m)
		session.filesScreen.SetFiles([]hotline.FileNameWithInfo{{Name: []byte(listed), Type: "HTft", Creator: "HTLC", Size: 1}})
		part, ok := session.filesScreen.unfinishedUpload(norm.NFD.String("café"))
		if !ok {
			t.Fatalf("%q is not found as an unfinished upload", listed)
		}
		_, cmd := m.handleFileUploadPreparedMsg(fileUploadPreparedMsg{sessionID: session.ID, fileName: "café", resume: true, listedName: part.name})
		runOutbox(t, m, session, cmd)
		sent = lastOfType(t, conn, hotline.TranUploadFile)
		if got := string(sent.Field(hotline.FieldFileName).Data); got != listed {
			t.Errorf("resumed %q, want %q", got, listed)
		}
	}
}

func TestDownloadsAreSavedUnderDecodedNames(t *testing.T) {
	dir := t.TempDir()
	for _, listed := range []string{"caf\x8e.txt", "café.txt"} {
		got, err := resolveDownloadPath(dir, listed, true)
		if err != nil || got != filepath.Join(dir, "café.txt") {
			t.Errorf("%q is saved as %q, %v", listed, got, err)
		}
	}
	header, err := hotline.FolderItemHeader{Path: []string{"\x8et\x8e", "caf\x8e.txt"}}.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	item, err := readFolderItemHeader(bytes.NewReader(header))
	if err != nil || !slices.Equal(item.segments, []string{"été", "café.txt"}) {
		t.Errorf("folder item = %q, %v", item.segments, err)
	}
}

func TestFolderUploadEncodesNames(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "café.txt"), []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	items, _, err := newTestModel(t).scanUploadFolder(root, false, sendMacRoman)
	if err != nil {
		t.Fatal(err)
	}
	for encoding, want := range map[textEncoding]string{sendMacRoman: "caf\x8e.txt", sendUTF8: "café.txt"} {
		// Send the first item, send this file, then done.
		conn := newScriptedTransferConn([]byte{0, 3, 0, 1, 0, 3})
		dial := func(context.Context, string, string) (net.Conn, error) { return conn, nil }
		status := newTestModel(t).performFolderUploadWithDial("server:5500", "task", root, items, [4]byte{1}, encoding, dial, false, 0).(taskStatusMsg)
		if status.status != TaskCompleted {
			t.Fatalf("status = %#v", status)
		}
		// Once in the item's header, once in the file's information.
		if got := bytes.Count(conn.writes.Bytes(), []byte(want)); got != 2 {
			t.Errorf("sent the name as %q %d times, want 2:\n%q", want, got, conn.writes.Bytes())
		}
	}
}

func TestBookmarkEncodingReachesTheSession(t *testing.T) {
	server := Bookmark{Name: "Modern", Addr: "host:5500", Login: "guest", UTF8: true}
	m := newTestModel(t)
	screen, _ := NewJoinServerScreenForConnect(server, m)
	if connect := runCommandAs[JoinServerConnectMsg](t, screen.handleSubmit()); !connect.UTF8 {
		t.Error("connecting forgets the encoding")
	}
	screen, _ = NewJoinServerScreenForEdit(server, 0, m)
	if saved := runCommandAs[JoinServerBookmarkSavedMsg](t, screen.handleSubmit()); !saved.UTF8 {
		t.Error("editing forgets the encoding")
	}
	session := &ServerSession{DisplayName: server.Name, Address: server.Addr, login: server.Login, encoding: sendUTF8}
	if got := sessionServer(session); got != server {
		t.Errorf("rejoining uses %+v, want %+v", got, server)
	}

	settings := Settings{Bookmarks: []Bookmark{{Name: "Modern", Addr: "host:5500", Login: "guest", Password: "pw"}}}
	settings.saveBookmark(server)
	if got := settings.Bookmarks; len(got) != 1 || !got[0].UTF8 || got[0].Password != "pw" {
		t.Errorf("bookmarks = %+v", got)
	}
}
