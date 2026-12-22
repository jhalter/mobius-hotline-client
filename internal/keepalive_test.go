package internal

import (
	"net"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

func TestKeepaliveCheckSendsNothingWhileTheConnectionIsBusy(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("busy")
	conn := attachRecordingClient(m, session)
	now := time.Now()
	session.noteTraffic(now.Add(-keepaliveAfterQuiet + time.Second))

	if cmd := m.keepaliveIfQuiet(session, now); cmd != nil {
		runOutbox(t, m, session, cmd)
		t.Fatalf("busy connection sent %v", transactionTypes(conn.transactions(t)))
	}
}

func TestKeepaliveCheckSendsByServerVersionOnceQuiet(t *testing.T) {
	tests := []struct {
		name    string
		version uint16
		want    hotline.TranType
	}{
		{name: "1.2.3 server", version: legacyServerVersion, want: hotline.TranGetUserNameList},
		{name: "1.8 server", version: keepaliveTransactionVersion - 1, want: hotline.TranGetUserNameList},
		{name: "server that knows keepalives", version: keepaliveTransactionVersion, want: hotline.TranKeepAlive},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newTestModel(t)
			session := newTestSession("quiet")
			session.serverVersion = tt.version
			conn := attachRecordingClient(m, session)
			now := time.Now()
			session.noteTraffic(now.Add(-keepaliveAfterQuiet))

			cmd := m.keepaliveIfQuiet(session, now)
			if cmd == nil {
				t.Fatal("quiet connection sent no keepalive")
			}
			runOutbox(t, m, session, cmd)
			if got := transactionTypes(conn.transactions(t)); len(got) != 1 || got[0] != tt.want {
				t.Fatalf("keepalive sent %v, want [%v]", got, tt.want)
			}
		})
	}
}

func TestKeepaliveCheckSchedulesTheNextCheck(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("quiet")
	conn := attachRecordingClient(m, session)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0

	_, cmd := m.Update(SessionMsg{SessionID: session.ID, Msg: keepaliveCheckMsg{at: time.Now()}})
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatal("keepalive check on a quiet connection did not return a send and the next check")
	}
	runOutbox(t, m, session, batch[0])
	if got := transactionTypes(conn.transactions(t)); len(got) != 1 || got[0] != hotline.TranGetUserNameList {
		t.Fatalf("keepalive check sent %v", got)
	}
}

// The login isn't complete until the user accepts the agreement, except on
// servers that use the 1.2.3 login flow.
func TestKeepaliveWaitsForTheAgreement(t *testing.T) {
	tests := []struct {
		name               string
		legacy, submitting bool
		wantKeepalive      bool
	}{
		{name: "agreement on screen"},
		{name: "agreement accepted", submitting: true, wantKeepalive: true},
		{name: "1.2.3 login flow", legacy: true, wantKeepalive: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newTestModel(t)
			session := newTestSession("agreement")
			attachRecordingClient(m, session)
			now := time.Now()
			session.noteTraffic(now.Add(-keepaliveAfterQuiet))
			session.legacyLogin = tt.legacy
			m.enqueueAgreement(session, "Terms")
			session.agreementSubmitting = tt.submitting

			if got := m.keepaliveIfQuiet(session, now) != nil; got != tt.wantKeepalive {
				t.Fatalf("sent keepalive = %v, want %v", got, tt.wantKeepalive)
			}
		})
	}
}

func TestLoginServerVersion(t *testing.T) {
	tests := []struct {
		name  string
		field []byte
		want  uint16
	}{
		{name: "none", want: legacyServerVersion},
		{name: "short", field: []byte{0x01}, want: legacyServerVersion},
		{name: "1.9", field: []byte{0x00, 0xbe}, want: 190},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reply := &hotline.Transaction{}
			if tt.field != nil {
				reply.Fields = []hotline.Field{hotline.NewField(hotline.FieldVersion, tt.field)}
			}
			if got := loginServerVersion(reply); got != tt.want {
				t.Fatalf("loginServerVersion() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestTrafficConnNotesReadsAndWrites(t *testing.T) {
	session := newTestSession("traffic")
	local, remote := net.Pipe()
	defer local.Close()
	defer remote.Close()
	conn := trafficConn{Conn: local, session: session}

	before := time.Now()
	go func() { _, _ = remote.Read(make([]byte, 1)) }()
	if _, err := conn.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	written := session.lastTrafficTime()
	if written.Before(before) {
		t.Fatalf("write noted %v, want at or after %v", written, before)
	}

	session.noteTraffic(time.Time{})
	go func() { _, _ = remote.Write([]byte{1}) }()
	if _, err := conn.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	if read := session.lastTrafficTime(); read.Before(before) {
		t.Fatalf("read noted %v, want at or after %v", read, before)
	}
}
