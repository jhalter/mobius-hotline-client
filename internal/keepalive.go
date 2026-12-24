package internal

import (
	"encoding/binary"
	"net"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

// Keepalives follow the original clients. Once a connection to a 1.8.5 or
// later server has gone keepaliveAfterQuiet without anything crossing it
// either way, the session sends TranKeepAlive. Whatever the server sends keeps
// the connection alive as well as a keepalive does, so a busy session sends
// none.
//
// Older servers don't know TranKeepAlive and are sent nothing. The original
// servers take any transaction as activity, even one they reject, and mark a
// user idle only after 10 minutes without one, so asking for something else
// instead would show us as active forever. They never drop a quiet user, and
// the clients of the time left keeping the connection open to TCP, as
// setTCPKeepalive does.
const (
	// keepaliveCheckInterval is how often a session looks at how long its
	// connection has been quiet.
	keepaliveCheckInterval = 15 * time.Second
	// keepaliveAfterQuiet is how long a connection can go quiet before the
	// session sends a keepalive.
	keepaliveAfterQuiet = 180 * time.Second
	// keepaliveMinVersion is the first server version that knows
	// TranKeepAlive.
	keepaliveMinVersion = 185
	// legacyServerVersion is the version of a server that does not give one
	// in its login reply.
	legacyServerVersion = 123
	// tcpKeepaliveIdle is how long the session's TCP connection idles before
	// the operating system starts probing it.
	tcpKeepaliveIdle = 60 * time.Second
	// tcpKeepaliveInterval and tcpKeepaliveCount are how often a probe that
	// gets no answer is repeated, and how many go unanswered before the
	// connection is given up: 11 minutes after it went quiet. They are the
	// macOS defaults. Go's own, 15 seconds and 9, give up after little more
	// than 3 minutes, which drops connections that would have recovered.
	tcpKeepaliveInterval = 75 * time.Second
	tcpKeepaliveCount    = 8
)

// keepaliveCheckMsg asks a session whether its connection has been quiet
// long enough to need a keepalive. at is when the check fired.
type keepaliveCheckMsg struct {
	at time.Time
}

// scheduleKeepaliveCheck returns the command that runs the session's next
// keepalive check. A removed session ignores the check, which ends the chain.
func scheduleKeepaliveCheck(sessionID string) tea.Cmd {
	return tea.Tick(keepaliveCheckInterval, func(at time.Time) tea.Msg {
		return SessionMsg{SessionID: sessionID, Msg: keepaliveCheckMsg{at: at}}
	})
}

// handleKeepaliveCheck sends a keepalive if the connection has been quiet
// long enough, and schedules the next check.
func (m *Model) handleKeepaliveCheck(session *ServerSession, check keepaliveCheckMsg) tea.Cmd {
	return tea.Batch(m.keepaliveIfQuiet(session, check.at), scheduleKeepaliveCheck(session.ID))
}

// keepaliveIfQuiet returns the command that sends a keepalive if the session's
// connection has been quiet for keepaliveAfterQuiet at the time now, and nil
// otherwise. It sends none before the login is complete, or to servers too old
// to know TranKeepAlive.
func (m *Model) keepaliveIfQuiet(session *ServerSession, now time.Time) tea.Cmd {
	if session.offline || session.serverVersion < keepaliveMinVersion || session.awaitingAgreement() {
		return nil
	}
	if now.Sub(session.lastTrafficTime()) < keepaliveAfterQuiet {
		return nil
	}
	return m.sendRequest(session, "send keepalive", hotline.NewTransaction(hotline.TranKeepAlive))
}

// awaitingAgreement reports whether the login is waiting for the server's
// agreement to be accepted. It doesn't hold for servers that use the 1.2.3
// login flow, which let the user in without an answer; they are too old to be
// sent keepalives.
func (s *ServerSession) awaitingAgreement() bool {
	return s.holdUntilAgreed || s.hasPendingAgreement && !s.agreementSubmitting
}

// loginServerVersion reads the server's version from its login reply. Servers
// for 1.2.3 clients give none.
func loginServerVersion(t *hotline.Transaction) uint16 {
	version := t.Field(hotline.FieldVersion).Data
	if len(version) < 2 {
		return legacyServerVersion
	}
	return binary.BigEndian.Uint16(version)
}

// lastTrafficTime reports when anything last crossed the session's
// connection either way.
func (s *ServerSession) lastTrafficTime() time.Time {
	return time.Unix(0, s.lastTraffic.Load())
}

// noteTraffic records that something crossed the session's connection.
func (s *ServerSession) noteTraffic(at time.Time) {
	s.lastTraffic.Store(at.UnixNano())
}

// trafficConn notes on its session whenever anything is read from or
// written to the connection it wraps.
type trafficConn struct {
	net.Conn
	session *ServerSession
}

func (c trafficConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.session.noteTraffic(time.Now())
	}
	return n, err
}

func (c trafficConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 {
		c.session.noteTraffic(time.Now())
	}
	return n, err
}

// setTCPKeepalive has the operating system probe a session connection that
// idles for tcpKeepaliveIdle. It takes the connection as dialed, before any
// TLS is put on it: connections that aren't TCP are left as they are.
func setTCPKeepalive(conn net.Conn) {
	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.SetKeepAliveConfig(net.KeepAliveConfig{
			Enable:   true,
			Idle:     tcpKeepaliveIdle,
			Interval: tcpKeepaliveInterval,
			Count:    tcpKeepaliveCount,
		})
	}
}
