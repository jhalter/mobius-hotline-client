package internal

import (
	"context"
	"reflect"
	"testing"

	"github.com/jhalter/hotline"
)

func TestUsesLegacyLogin(t *testing.T) {
	tests := []struct {
		name    string
		version []byte
		want    bool
	}{
		{name: "no version field", want: true},
		{name: "version 123", version: []byte{0x00, 0x7b}, want: true},
		{name: "version 151", version: []byte{0x00, 0x97}, want: false},
		{name: "mobius version 190", version: []byte{0x00, 0xbe}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reply := &hotline.Transaction{}
			if tt.version != nil {
				reply.Fields = []hotline.Field{hotline.NewField(hotline.FieldVersion, tt.version)}
			}
			if got := usesLegacyLogin(reply); got != tt.want {
				t.Fatalf("usesLegacyLogin() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLoginReplyReportsServerLoginFlow(t *testing.T) {
	for _, legacy := range []bool{true, false} {
		m, _ := newProtocolTestModel(t)
		session := activateTestSessionScreen(m, "login-flow", ScreenLoading)
		conn := attachRecordingClient(m, session)
		reply := &hotline.Transaction{}
		if !legacy {
			reply.Fields = []hotline.Field{hotline.NewField(hotline.FieldVersion, []byte{0x00, 0xbe})}
		}

		runOutbox(t, m, session, m.loginAccepted(session, reply))
		requests := []hotline.TranType{hotline.TranGetUserNameList, hotline.TranDownloadBanner}
		if legacy {
			requests = append([]hotline.TranType{hotline.TranSetClientUserInfo}, requests...)
		} else {
			if sent := conn.transactions(t); len(sent) != 0 {
				t.Fatalf("sent %v before the agreement was accepted", transactionTypes(sent))
			}
			_, cmd := m.Update(SessionMsg{SessionID: session.ID, Msg: agreedMsg{}})
			runOutbox(t, m, session, cmd)
		}
		if session.legacyLogin != legacy {
			t.Fatalf("legacyLogin = %v, want %v", session.legacyLogin, legacy)
		}
		wantVersion := uint16(190)
		if legacy {
			wantVersion = legacyServerVersion
		}
		if session.serverVersion != wantVersion {
			t.Fatalf("serverVersion = %d, want %d", session.serverVersion, wantVersion)
		}
		if got := transactionTypes(conn.transactions(t)); !reflect.DeepEqual(got, requests) {
			t.Fatalf("requests after login = %v, want %v", got, requests)
		}
		if m.CurrentScreen() != ScreenServerUI {
			t.Fatalf("screen = %v, want the server screen", m.CurrentScreen())
		}
	}
}

func TestLegacyServerAgreementCompletesWithoutTranAgreed(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("legacy-agreement")
	conn := attachRecordingClient(m, session)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)

	_, _ = m.Update(serverConnectedMsg{sessionID: session.ID, legacyLogin: true})
	_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: "Terms"}})
	_, cmd := m.Update(agreementAction(t, m, "Agree"))
	if cmd == nil {
		t.Fatal("Agree returned no command")
	}
	_, _ = m.Update(cmd())

	if len(conn.transactions(t)) != 0 {
		t.Fatalf("sent %v, want nothing", transactionTypes(conn.transactions(t)))
	}
	if session.hasPendingAgreement || m.isShowingAgreementModal() || m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("agreement not completed: pending=%v screen=%v", session.hasPendingAgreement, m.CurrentScreen())
	}
}

func TestModernServerAgreementSendsTranAgreed(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("modern-agreement")
	conn := attachRecordingClient(m, session)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)

	_, _ = m.Update(serverConnectedMsg{sessionID: session.ID})
	_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: "Terms"}})
	_, cmd := m.Update(agreementAction(t, m, "Agree"))
	runOutbox(t, m, session, cmd)

	if got := transactionTypes(conn.transactions(t)); !reflect.DeepEqual(got, []hotline.TranType{hotline.TranAgreed}) {
		t.Fatalf("sent %v, want TranAgreed", got)
	}
}

// A 1.5+ server tells accounts without an agreement so with a flag; the
// client accepts without showing anything.
func TestNoServerAgreementSendsTranAgreedWithoutModal(t *testing.T) {
	m, collector := newProtocolTestModel(t)
	ctx := context.WithValue(context.Background(), sessionIDKey, "no-agreement")
	tx := &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldNoServerAgreement, []byte{1}),
	}}
	if _, err := m.HandleClientTranShowAgreement(ctx, nil, tx); err != nil {
		t.Fatalf("HandleClientTranShowAgreement() error = %v", err)
	}
	got := onlyMessage(t, collector.all()).(SessionMsg)
	if !got.Msg.(agreementMsg).none {
		t.Fatalf("agreement message = %#v, want none", got.Msg)
	}

	m = newTestModel(t)
	session := newTestSession("no-agreement")
	conn := attachRecordingClient(m, session)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)

	_, cmd := m.Update(SessionMsg{SessionID: session.ID, Msg: agreementMsg{none: true}})
	if m.isShowingAgreementModal() || session.hasPendingAgreement {
		t.Fatal("showed an agreement the server said does not exist")
	}
	runOutbox(t, m, session, cmd)
	if got := transactionTypes(conn.transactions(t)); !reflect.DeepEqual(got, []hotline.TranType{hotline.TranAgreed}) {
		t.Fatalf("sent %v, want TranAgreed", got)
	}
}
