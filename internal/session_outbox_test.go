package internal

import (
	"errors"
	"io"
	"net"
	"os"
	"reflect"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/mobius/hotline"
)

func TestQueueSendKeepsOneWriteInFlightAndPreservesOrder(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("ordered")
	conn := attachRecordingClient(m, session)

	first := m.sendRequest(session, "first", hotline.NewTransaction(hotline.TranChatSend, [2]byte{}))
	if first == nil || !session.outboxSending {
		t.Fatalf("first send returned cmd=%v sending=%v, want a write in flight", first != nil, session.outboxSending)
	}
	if second := m.sendRequest(session, "second", hotline.NewTransaction(hotline.TranGetMsgs, [2]byte{})); second != nil {
		t.Fatal("second send started a write while one was in flight")
	}
	if third := m.sendRequest(session, "third", hotline.NewTransaction(hotline.TranGetFileNameList, [2]byte{})); third != nil {
		t.Fatal("third send started a write while one was in flight")
	}
	if got := len(conn.transactions(t)); got != 0 {
		t.Fatalf("queueing wrote %d transactions before any command ran", got)
	}

	runOutbox(t, m, session, first)
	want := []hotline.TranType{hotline.TranChatSend, hotline.TranGetMsgs, hotline.TranGetFileNameList}
	if got := transactionTypes(conn.transactions(t)); !reflect.DeepEqual(got, want) {
		t.Fatalf("written transactions = %v, want %v", got, want)
	}
	if session.outboxSending || len(session.outbox) != 0 {
		t.Fatalf("outbox after draining: sending=%v queued=%d", session.outboxSending, len(session.outbox))
	}
}

func TestOutboxWriteFailureClosesConnectionAndFailsTheRestOfTheBatch(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("failing")
	wantErr := errors.New("connection reset")
	conn := &handlerWriteErrorConn{err: wantErr}
	session.hlClient = hotline.NewClient(m.prefs.Username, m.logger)
	session.hlClient.Connection = conn

	var errs []error
	record := func(err error) tea.Msg {
		errs = append(errs, err)
		return nil
	}
	cmd := m.queueSend(session,
		outboundTransaction{tran: hotline.NewTransaction(hotline.TranChatSend, [2]byte{}), action: "first", result: record},
		outboundTransaction{tran: hotline.NewTransaction(hotline.TranGetMsgs, [2]byte{}), action: "second", result: record},
	)
	runOutbox(t, m, session, cmd)

	if len(errs) != 2 || !errors.Is(errs[0], wantErr) || !errors.Is(errs[1], wantErr) {
		t.Fatalf("result errors = %v, want both to wrap %v", errs, wantErr)
	}
	if !conn.isClosed() {
		t.Fatal("a failed write left the connection open")
	}
	if session.outboxSending {
		t.Fatal("a failed write left the outbox marked as sending")
	}
}

func TestOutboxWriteTimesOutWhenTheServerStopsReading(t *testing.T) {
	m := newTestModel(t)
	m.sessionWriteTimeout = 50 * time.Millisecond
	session := newTestSession("stalled")
	clientConn, serverConn := net.Pipe()
	defer serverConn.Close()
	session.hlClient = hotline.NewClient(m.prefs.Username, m.logger)
	session.hlClient.Connection = clientConn

	// Nothing reads serverConn, so the write blocks until its deadline.
	var sendErr error
	cmd := m.queueSend(session, outboundTransaction{
		tran:   hotline.NewTransaction(hotline.TranChatSend, [2]byte{}, hotline.NewField(hotline.FieldData, []byte("hello"))),
		action: "send chat",
		result: func(err error) tea.Msg {
			sendErr = err
			return nil
		},
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		runOutbox(t, m, session, cmd)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("write to a server that stopped reading did not time out")
	}

	if !errors.Is(sendErr, os.ErrDeadlineExceeded) {
		t.Fatalf("send error = %v, want a deadline error", sendErr)
	}
	// The timed-out connection is closed, which ends the session's read loop.
	if _, err := serverConn.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("server side read after timeout = %v, want io.EOF from the closed connection", err)
	}
}
