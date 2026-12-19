package internal

import (
	"bytes"
	"encoding/binary"
	"io"
	"log/slog"
	"net"
	"reflect"
	"sync"
	"testing"
	"time"

	"charm.land/bubbles/v2/progress"
	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/mobius/hotline"
)

func newTestModel(t *testing.T) *Model {
	t.Helper()

	m := &Model{
		prefs:              &Settings{Username: "tester"},
		logger:             slog.New(slog.NewTextHandler(io.Discard, nil)),
		debugBuffer:        &DebugBuffer{},
		msgHandlers:        make(map[reflect.Type]msgHandler),
		sessions:           make([]*ServerSession, 0, MaxSessions),
		activeSessionIndex: -1,
		taskManager:        NewTaskManager(),
		taskProgress:       make(map[string]progress.Model),
		screenHistory:      []Screen{ScreenHome},
		width:              100,
		height:             40,
	}
	m.Init()
	return m
}

func activateTestSessionScreen(m *Model, id string, screen Screen) *ServerSession {
	session := newTestSession(id)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.screenHistory = []Screen{ScreenHome}
	m.PushScreen(screen)
	return session
}

type recordingConn struct {
	mu     sync.Mutex
	buffer bytes.Buffer
	closed bool
}

func (c *recordingConn) Read([]byte) (int, error) { return 0, io.EOF }

func (c *recordingConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buffer.Write(p)
}

func (c *recordingConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return nil
}
func (c *recordingConn) LocalAddr() net.Addr              { return testAddr("local:5500") }
func (c *recordingConn) RemoteAddr() net.Addr             { return testAddr("server:5500") }
func (c *recordingConn) SetDeadline(time.Time) error      { return nil }
func (c *recordingConn) SetReadDeadline(time.Time) error  { return nil }
func (c *recordingConn) SetWriteDeadline(time.Time) error { return nil }

func (c *recordingConn) transactions(t *testing.T) []hotline.Transaction {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	data := append([]byte(nil), c.buffer.Bytes()...)

	var transactions []hotline.Transaction
	for len(data) > 0 {
		if len(data) < 20 {
			t.Fatalf("recorded transaction header is %d bytes, want at least 20", len(data))
		}
		size := 20 + int(binary.BigEndian.Uint32(data[12:16]))
		if size > len(data) {
			t.Fatalf("recorded transaction declares %d bytes, have %d", size, len(data))
		}
		var transaction hotline.Transaction
		if _, err := transaction.Write(data[:size]); err != nil {
			t.Fatalf("decode transaction: %v", err)
		}
		transactions = append(transactions, transaction)
		data = data[size:]
	}
	return transactions
}

func (c *recordingConn) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

func attachRecordingClient(m *Model, session *ServerSession) *recordingConn {
	conn := &recordingConn{}
	client := hotline.NewClient(m.prefs.Username, m.logger)
	client.Connection = conn
	session.hlClient = client
	return conn
}

type testAddr string

func (a testAddr) Network() string { return "test" }
func (a testAddr) String() string  { return string(a) }

func newTestSession(id string) *ServerSession {
	return &ServerSession{
		ID:               id,
		screenHistory:    []Screen{ScreenServerUI},
		pendingDownloads: make(map[[4]byte]string),
		pendingUploads:   make(map[[4]byte]string),
	}
}

type messageCollector struct {
	mu   sync.Mutex
	msgs []tea.Msg
}

type recordingSoundOutput struct {
	mu             sync.Mutex
	events         []SoundEvent
	enabledChanges []bool
}

func (r *recordingSoundOutput) PlayAsync(event SoundEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, event)
}

func (r *recordingSoundOutput) SetEnabled(enabled bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.enabledChanges = append(r.enabledChanges, enabled)
}

func (r *recordingSoundOutput) eventSnapshot() []SoundEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]SoundEvent(nil), r.events...)
}

func (r *recordingSoundOutput) enabledSnapshot() []bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]bool(nil), r.enabledChanges...)
}

type recordingBell struct {
	mu    sync.Mutex
	count int
}

func modalButtonMessage(m *Model, modalType ModalType, button, sessionID string) ModalButtonClickedMsg {
	msg := ModalButtonClickedMsg{
		Type:          modalType,
		ButtonClicked: button,
		SessionID:     sessionID,
	}
	if m.modalScreen != nil {
		msg.ModalToken = m.modalScreen.modalToken
		msg.AgreementToken = m.modalScreen.agreementToken
	}
	return msg
}

func modalCancelMessage(m *Model, sessionID string) ModalCancelledMsg {
	msg := ModalCancelledMsg{SessionID: sessionID}
	if m.modalScreen != nil {
		msg.ModalToken = m.modalScreen.modalToken
	}
	return msg
}

func (r *recordingBell) ring() tea.Cmd {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count++
	return nil
}

func (r *recordingBell) calls() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.count
}

func (c *messageCollector) send(msg tea.Msg) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.msgs = append(c.msgs, msg)
}

func (c *messageCollector) all() []tea.Msg {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]tea.Msg(nil), c.msgs...)
}

// runOutbox runs cmd, a command that writes a session's outbox, and every
// outbox write that leads to, reducing each write's outcome into session. It
// returns the result messages the writes produced.
func runOutbox(t *testing.T, m *Model, session *ServerSession, cmd tea.Cmd) []tea.Msg {
	t.Helper()
	var results []tea.Msg
	pending := []tea.Cmd{cmd}
	for len(pending) > 0 {
		next := pending[0]
		pending = pending[1:]
		if next == nil {
			continue
		}
		switch msg := next().(type) {
		case nil:
		case tea.BatchMsg:
			pending = append(pending, msg...)
		case SessionMsg:
			if sent, ok := msg.Msg.(outboxSentMsg); ok && msg.SessionID == session.ID {
				pending = append(pending, m.handleOutboxSent(session, sent))
				continue
			}
			results = append(results, msg)
		default:
			results = append(results, msg)
		}
	}
	return results
}

// runOutboxAs runs the outbox writes cmd starts and returns their single
// result message as a T.
func runOutboxAs[T any](t *testing.T, m *Model, session *ServerSession, cmd tea.Cmd) T {
	t.Helper()
	results := runOutbox(t, m, session, cmd)
	var zero T
	if len(results) != 1 {
		t.Fatalf("outbox produced %d results %#v, want one %T", len(results), results, zero)
	}
	got, ok := results[0].(T)
	if !ok {
		t.Fatalf("outbox produced %T, want %T", results[0], zero)
	}
	return got
}

// startTestConnectAttempt registers a connection attempt, as starting a
// connection does, so a test can deliver its result.
func startTestConnectAttempt(m *Model) uint64 {
	id, _ := m.startConnectAttempt()
	return id
}

// finishPreferenceSaves performs every queued preferences write inline, as
// the save commands would, reduces each outcome, and returns the follow-up
// commands Update produced without running them.
func finishPreferenceSaves(t *testing.T, m *Model) tea.Cmd {
	t.Helper()
	var cmds []tea.Cmd
	for m.preferencesSaving != nil {
		err := m.preferencesWriteFunc()(m.cfgPath, m.preferencesSavingSettings)
		_, cmd := m.handlePreferencesSavedMsg(preferencesSavedMsg{err: err})
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...)
}

// runCommands runs cmd and the commands of any batch it returns, and returns
// the messages they produce, without nils or batches. A command still running
// after a second, such as a tick, is skipped.
func runCommands(t *testing.T, cmd tea.Cmd) []tea.Msg {
	t.Helper()
	var msgs []tea.Msg
	pending := []tea.Cmd{cmd}
	for len(pending) > 0 {
		next := pending[0]
		pending = pending[1:]
		if next == nil {
			continue
		}
		done := make(chan tea.Msg, 1)
		go func() { done <- next() }()
		select {
		case msg := <-done:
			switch msg := msg.(type) {
			case nil:
			case tea.BatchMsg:
				pending = append(pending, msg...)
			default:
				msgs = append(msgs, msg)
			}
		case <-time.After(time.Second):
		}
	}
	return msgs
}
