package internal

import (
	"context"
	"testing"

	"github.com/jhalter/hotline"
)

func TestHandleDisconnectMsgKeepsTheMessageAndCloses(t *testing.T) {
	tests := []struct {
		name   string
		fields []hotline.Field
		want   string
	}{
		{name: "message", fields: []hotline.Field{hotline.NewField(hotline.FieldData, []byte("Bye.\rCome back later."))}, want: "Bye.\nCome back later."},
		{name: "no message", want: "You have been disconnected."},
		{name: "blank message", fields: []hotline.Field{hotline.NewField(hotline.FieldData, []byte(" "))}, want: "You have been disconnected."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, collector := newProtocolTestModel(t)
			session := newTestSession("kicked")
			conn := attachRecordingClient(m, session)
			ctx := context.WithValue(context.Background(), sessionIDKey, session.ID)

			if _, err := m.HandleDisconnectMsg(ctx, session.hlClient, &hotline.Transaction{Fields: tt.fields}); err != nil {
				t.Fatal(err)
			}
			if got := onlyScopedMessage(t, collector.all(), session.ID); got != (serverDisconnectMsg{text: tt.want}) {
				t.Fatalf("sent %#v, want text %q", got, tt.want)
			}
			if !conn.isClosed() {
				t.Fatal("connection left open")
			}
		})
	}
}

func TestServerDisconnectMessageIsShownOnceTheSessionEnds(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("kicked")
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)

	_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: serverDisconnectMsg{text: "Bye."}})
	_, _ = m.Update(disconnectSessionMsg{sessionID: session.ID})

	if len(m.sessions) != 0 || m.CurrentScreen() != ScreenModal || m.modalScreen.GetTitle() != "Disconnected from "+session.tabName() || m.modalScreen.content != "Bye." {
		t.Fatalf("sessions=%d screen=%v modal=%#v", len(m.sessions), m.CurrentScreen(), m.modalScreen)
	}
	if len(m.deferredModals) != 0 {
		t.Fatalf("also queued %#v", m.deferredModals)
	}
}

// Another server's agreement stays on screen, and the message waits behind it.
func TestServerDisconnectMessageWaitsForAnotherAgreement(t *testing.T) {
	m := newTestModel(t)
	kicked, other := newTestSession("kicked"), newTestSession("other")
	attachRecordingClient(m, other)
	m.sessions = []*ServerSession{kicked, other}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	_, _ = m.Update(SessionMsg{SessionID: other.ID, Msg: agreementMsg{text: "Terms"}})

	_, _ = m.Update(SessionMsg{SessionID: kicked.ID, Msg: serverDisconnectMsg{text: "Bye."}})
	_, _ = m.Update(disconnectSessionMsg{sessionID: kicked.ID})

	if !m.isAgreementModalForSession(other.ID) {
		t.Fatalf("agreement replaced by %#v", m.modalScreen)
	}
	if len(m.deferredModals) != 1 || m.deferredModals[0].content != "Bye." {
		t.Fatalf("deferred modals = %#v", m.deferredModals)
	}
}
