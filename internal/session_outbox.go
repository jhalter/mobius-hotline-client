package internal

import (
	"context"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

// defaultSessionWriteTimeout bounds how long one transaction may take to
// write. A server that stops reading would otherwise block the write forever.
const defaultSessionWriteTimeout = 30 * time.Second

// outboundTransaction is a transaction waiting in a session's outbox.
type outboundTransaction struct {
	tran hotline.Transaction
	// action describes the request for the log if sending fails, such as
	// "request the file list".
	action string
	// result, when set, builds the message that reports the send's outcome;
	// err is nil when the transaction was written.
	result func(err error) tea.Msg
}

// outboxSentMsg reports that a batch from a session's outbox was written, or
// failed, and carries the result messages its transactions asked for.
type outboxSentMsg struct {
	client   *hotline.Client // the connection it was written to
	failures []outboxFailure
	results  []tea.Msg
}

type outboxFailure struct {
	action string
	err    error
}

// queueSend adds transactions to the session's outbox and returns the command
// that writes them, unless a write is already in flight; the outbox then
// sends them when that write finishes. Transactions leave in the order they
// were queued, which separate commands, run concurrently, would not keep.
//
// The outbox is session state owned by Update; only the returned command
// touches the network.
func (m *Model) queueSend(session *ServerSession, items ...outboundTransaction) tea.Cmd {
	if session == nil || len(items) == 0 {
		return nil
	}
	if session.offline {
		var cmds []tea.Cmd
		for _, item := range items {
			cmds = append(cmds, unsentResult(item))
		}
		return tea.Batch(cmds...)
	}
	session.outbox = append(session.outbox, items...)
	return m.flushOutbox(session)
}

// sendRequest queues one transaction whose failure is only logged.
func (m *Model) sendRequest(session *ServerSession, action string, t hotline.Transaction) tea.Cmd {
	return m.queueSend(session, outboundTransaction{tran: t, action: action})
}

// flushOutbox returns the command that writes everything queued for the
// session, or nil if a write is in flight or there is nothing to write. Until
// the server has accepted TranAgreed, nothing else is written.
func (m *Model) flushOutbox(session *ServerSession) tea.Cmd {
	if session.outboxSending {
		return nil
	}
	batch, held := session.outbox, []outboundTransaction(nil)
	if session.holdUntilAgreed {
		batch = nil
		for _, item := range session.outbox {
			if item.tran.Type == hotline.TranAgreed {
				batch = append(batch, item)
			} else {
				held = append(held, item)
			}
		}
	}
	if len(batch) == 0 {
		return nil
	}
	session.outbox = held
	session.outboxSending = true

	client := session.hlClient
	sessionID := session.ID
	timeout := m.sessionWriteTimeout
	if timeout <= 0 {
		timeout = defaultSessionWriteTimeout
	}
	return func() tea.Msg {
		return SessionMsg{SessionID: sessionID, Msg: writeOutbox(client, batch, timeout)}
	}
}

// releaseOutbox returns the command that writes what waited for the server to
// accept TranAgreed, which is also when we have joined.
func (m *Model) releaseOutbox(session *ServerSession) tea.Cmd {
	if session.holdUntilAgreed {
		session.holdUntilAgreed = false
		m.addJoinedMessage(session)
	}
	return m.flushOutbox(session)
}

// handleOutboxSent records a finished write, logs failures, delivers the
// result messages and starts writing whatever was queued meanwhile.
func (m *Model) handleOutboxSent(session *ServerSession, sent outboxSentMsg) tea.Cmd {
	// A write to a connection that has since been replaced says nothing about
	// the new one.
	if sent.client == nil || sent.client == session.hlClient {
		session.outboxSending = false
	}
	for _, failure := range sent.failures {
		m.logger.Error("Failed to send to server", "action", failure.action, "err", failure.err, "sessionID", session.ID)
	}

	cmds := make([]tea.Cmd, 0, len(sent.results)+1)
	for _, result := range sent.results {
		if result != nil {
			cmds = append(cmds, func() tea.Msg { return result })
		}
	}
	cmds = append(cmds, m.flushOutbox(session))
	return tea.Batch(cmds...)
}

// writeOutbox writes a batch in order. After a failure it stops writing and
// reports the rest of the batch as unsent.
func writeOutbox(client *hotline.Client, batch []outboundTransaction, timeout time.Duration) outboxSentMsg {
	sent := outboxSentMsg{client: client}
	var failed error
	for _, item := range batch {
		err := failed
		if err == nil {
			if err = writeTransaction(client, item.tran, timeout); err != nil {
				failed = fmt.Errorf("not sent after an earlier send failed: %w", err)
				// A failed or timed-out write can leave part of a transaction
				// on the wire, so the connection can't be used again. Closing
				// it ends the session's read loop, which reports the
				// disconnect.
				if client != nil {
					_ = client.Close()
				}
			}
		}
		if err != nil {
			sent.failures = append(sent.failures, outboxFailure{action: item.action, err: err})
		}
		if item.result != nil {
			sent.results = append(sent.results, item.result(err))
		}
	}
	return sent
}

// writeTransaction sends t, failing if the write takes longer than timeout.
func writeTransaction(client *hotline.Client, t hotline.Transaction, timeout time.Duration) error {
	if client == nil {
		return hotline.ErrClosed
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return client.Send(ctx, t)
}
