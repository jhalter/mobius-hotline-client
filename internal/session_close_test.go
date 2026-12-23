package internal

import (
	"testing"
)

func TestDisconnectingClosesTheConnectionFromACommand(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("one")
	conn := attachRecordingClient(m, session)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	m.handleServerDisconnectRequestedMsg()

	_, cmd := m.Update(modalButtonMessage(m, ModalTypeDisconnect, "Disconnect", session.ID))
	if len(m.sessions) != 0 || !session.clientDisconnecting || session.connectionCtx != nil {
		t.Fatalf("after Exit: sessions=%d disconnecting=%v", len(m.sessions), session.clientDisconnecting)
	}
	if conn.isClosed() {
		t.Fatal("Update closed the connection itself")
	}
	runCommands(t, cmd)
	if !conn.isClosed() {
		t.Fatal("the command did not close the connection")
	}
	if len(m.connectionsToClose) != 0 {
		t.Fatalf("connections left to close: %d", len(m.connectionsToClose))
	}
}

func TestServerDisconnectClosesTheConnectionFromACommand(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("one")
	conn := attachRecordingClient(m, session)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)

	_, cmd := m.Update(disconnectSessionMsg{sessionID: session.ID})
	if len(m.sessions) != 0 || conn.isClosed() {
		t.Fatalf("after the disconnect: sessions=%d closed in Update=%v", len(m.sessions), conn.isClosed())
	}
	msgs := runCommands(t, cmd)
	if !conn.isClosed() {
		t.Fatal("the command did not close the connection")
	}
	var reported bool
	for _, msg := range msgs {
		if _, ok := msg.(errorMsg); ok {
			reported = true
		}
	}
	if !reported {
		t.Fatalf("server disconnect messages = %#v, want the connection-closed error", msgs)
	}
}
