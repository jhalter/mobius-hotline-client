package internal

import (
	"bytes"
	"context"
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/mobius/hotline"
)

func folderItem(name string) hotline.FileNameWithInfo {
	f := hotline.FileNameWithInfo{Name: []byte(name)}
	copy(f.Type[:], "fldr")
	return f
}

// pressInFiles selects row i of the files list, presses enter, and sends
// the request that leads to. It returns the request.
func pressInFiles(t *testing.T, m *Model, session *ServerSession, conn *recordingConn, row int) hotline.Transaction {
	t.Helper()
	session.filesScreen.list.Select(row)
	return keyInFiles(t, m, session, conn, tea.KeyPressMsg{Code: tea.KeyEnter})
}

// keyInFiles presses key in the files list and sends the file list request
// that leads to. It returns the request.
func keyInFiles(t *testing.T, m *Model, session *ServerSession, conn *recordingConn, key tea.KeyPressMsg) hotline.Transaction {
	t.Helper()
	before := len(conn.transactions(t))
	_, cmd := m.Update(key)
	for _, msg := range runCommands(t, cmd) {
		_, cmd = m.Update(msg)
		runOutbox(t, m, session, cmd)
	}
	sent := conn.transactions(t)
	if len(sent) != before+1 || sent[before].Type != hotline.TranGetFileNameList {
		t.Fatalf("sent %v, want one file list request", transactionTypes(sent[before:]))
	}
	return sent[before]
}

func TestFilesStayInTheirFolderWhenTheServerRefusesAListing(t *testing.T) {
	m, session := newServerUITestModel(t)
	conn := attachRecordingClient(m, session)
	session.filesScreen = NewFilesScreen(m)
	session.filesScreen.SetFilePath([]string{"Hotline"})
	session.filesScreen.SetFiles([]hotline.FileNameWithInfo{folderItem("Client"), folderItem("Server")})
	m.PushScreen(ScreenFiles)

	// Back to the top folder asks for it without a path, as opening the
	// files does: some servers refuse a path with an empty name.
	back := keyInFiles(t, m, session, conn, tea.KeyPressMsg{Code: tea.KeyBackspace})
	if field := back.GetField(hotline.FieldFilePath); field != nil && len(field.Data) != 0 {
		t.Fatalf("top folder request carries path %v", field.Data)
	}

	// The server refuses it.
	collector := &messageCollector{}
	m.messageSink = collector.send
	refusal := &hotline.Transaction{ID: back.ID, ErrorCode: [4]byte{0, 0, 0, 1}, Fields: []hotline.Field{
		hotline.NewField(hotline.FieldError, []byte("Folder not found.")),
	}}
	if _, err := m.makeSessionHandler(session.ID, m.HandleGetFileNameList)(context.Background(), nil, refusal); err != nil {
		t.Fatal(err)
	}
	for _, msg := range collector.all() {
		deliver(t, m, msg)
	}
	for m.visibleScreen() != ScreenFiles && isOverlayScreen(m.visibleScreen()) {
		m.PopScreen() // dismiss the error
	}
	if got := session.filesScreen.GetFilePath(); !reflect.DeepEqual(got, []string{"Hotline"}) {
		t.Fatalf("after the refusal the screen is in %q, want Hotline", got)
	}

	// A subfolder still opens under the folder on screen.
	open := pressInFiles(t, m, session, conn, 0)
	if !bytes.Equal(open.GetField(hotline.FieldFilePath).Data, hotline.EncodeFilePath("Hotline/Client")) {
		t.Fatalf("subfolder request path = %v", open.GetField(hotline.FieldFilePath).Data)
	}
	deliver(t, m, SessionMsg{SessionID: session.ID, Msg: filesMsg{txID: open.ID}})
	if got := session.filesScreen.GetFilePath(); !reflect.DeepEqual(got, []string{"Hotline", "Client"}) {
		t.Fatalf("after the list arrived the screen is in %q, want Hotline/Client", got)
	}
	if len(session.pendingFileLists) != 1 {
		t.Fatalf("pending file lists = %v, want only the refused one", session.pendingFileLists)
	}
}
