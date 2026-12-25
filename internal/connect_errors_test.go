package internal

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
)

func TestTrackerDialErrorText(t *testing.T) {
	const addr = "tracker.example:5498"
	dialErr := func(err error) error { return &net.OpError{Op: "dial", Net: "tcp", Err: err} }

	tests := []struct {
		name string
		addr string
		err  error
		want []string
	}{
		{"timeout", addr, dialErr(os.ErrDeadlineExceeded), []string{addr + " is not responding", "Try again later"}},
		{"refused", addr, dialErr(os.NewSyscallError("connect", syscall.ECONNREFUSED)), []string{addr + " is not accepting connections", "Try again later"}},
		{"unknown host", addr, dialErr(&net.DNSError{Err: "no such host", Name: "tracker.example", IsNotFound: true}), []string{"Could not reach " + addr, "internet connection"}},
		{"lookup timeout", addr, dialErr(&net.DNSError{Err: "i/o timeout", Name: "tracker.example", IsTimeout: true}), []string{"Could not reach " + addr, "internet connection"}},
		{"no network", addr, dialErr(os.NewSyscallError("connect", syscall.ENETUNREACH)), []string{"Could not reach " + addr, "internet connection"}},
		{"no port", "tracker.example", dialErr(&net.AddrError{Err: "missing port in address", Addr: "tracker.example"}), []string{`"tracker.example" is not a valid tracker address: missing port in address`, defaultTracker}},
		{"not set", "", dialErr(errors.New("missing address")), []string{"No tracker is set", defaultTracker}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := trackerDialError(test.addr, test.err)
			for _, want := range test.want {
				if !strings.Contains(got.text, want) {
					t.Errorf("text %q does not contain %q", got.text, want)
				}
			}
			if !strings.Contains(got.text, "Settings") {
				t.Errorf("text %q does not point to Settings", got.text)
			}
			for _, jargon := range []string{"dial tcp", "i/o timeout", "connect:"} {
				if strings.Contains(got.text, jargon) {
					t.Errorf("text %q contains %q", got.text, jargon)
				}
			}
			if got.err != test.err {
				t.Errorf("err = %v, want the dial error", got.err)
			}
		})
	}
}

func TestTrackerListingErrorText(t *testing.T) {
	timedOut := trackerListingError("tracker.example:5498", &net.OpError{Op: "read", Net: "tcp", Err: os.ErrDeadlineExceeded})
	if !strings.Contains(timedOut.text, "took too long") {
		t.Errorf("timeout text = %q", timedOut.text)
	}
	malformed := trackerListingError("tracker.example:5498", io.ErrUnexpectedEOF)
	if !strings.Contains(malformed.text, "could not be read") {
		t.Errorf("malformed listing text = %q", malformed.text)
	}
}

// A tracker that is down shows a plain explanation, and the cause is logged.
func TestTrackerDownShowsPlainMessageAndLogsCause(t *testing.T) {
	m := newTestModel(t)
	var logged bytes.Buffer
	m.logger = slog.New(slog.NewTextHandler(&logged, nil))
	m.prefs.Trackers = []string{"tracker.example:5498"}

	attemptID, ctx := m.startConnectAttempt()
	m.showConnectAttemptLoading(attemptID, "Connecting to tracker...")
	result := fetchTrackersForAttempt(ctx, attemptID, m.prefs.Trackers, func(context.Context, string, string) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded}
	})()
	_, _ = m.Update(result)

	if m.CurrentScreen() != ScreenModal {
		t.Fatalf("screen = %v, want the error dialog", m.CurrentScreen())
	}
	view := ansi.Strip(m.modalScreen.View().Content)
	if !strings.Contains(view, "tracker.example:5498 is not responding") || strings.Contains(view, "i/o timeout") {
		t.Errorf("dialog = %s", view)
	}
	t.Logf("dialog:\n%s", view)
	if !strings.Contains(logged.String(), "i/o timeout") {
		t.Errorf("log does not hold the cause: %s", logged.String())
	}
}

func TestServerDialErrorText(t *testing.T) {
	dialErr := func(err error) error { return &net.OpError{Op: "dial", Net: "tcp", Err: err} }
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"timeout", dialErr(os.ErrDeadlineExceeded), "Alpha Beta is not responding. It may be down."},
		{"refused", dialErr(os.NewSyscallError("connect", syscall.ECONNREFUSED)), "Alpha Beta is not accepting connections. The server may be down."},
		{"unknown host", dialErr(&net.DNSError{Err: "no such host", Name: "alpha.example", IsNotFound: true}), "Could not reach Alpha Beta."},
		{"no network", dialErr(os.NewSyscallError("connect", syscall.EHOSTUNREACH)), "Could not reach Alpha Beta."},
		{"bad address", dialErr(&net.AddrError{Err: "too many colons in address", Addr: "a:b:c"}), `"a:b:c" is not a valid server address: too many colons in address.`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// A name from a tracker can hold anything.
			request := serverConnectionRequest{displayName: "Alpha\nBeta\x1b[2J", addr: "a:b:c"}
			got := connectAttemptError(t.Context(), request, stepDial, test.err)
			if !strings.HasPrefix(got.Error(), test.want) || !strings.Contains(got.Error(), "server address") {
				t.Errorf("text = %q, want %q and advice", got, test.want)
			}
			for _, wrong := range []string{"dial tcp", "i/o timeout", "connect:", "tracker", "Settings"} {
				if strings.Contains(got.Error(), wrong) {
					t.Errorf("text %q contains %q", got, wrong)
				}
			}
			if !errors.Is(got, test.err) {
				t.Errorf("error does not wrap its cause %v", test.err)
			}
		})
	}
}

func TestConnectServerExplainsAClosedPort(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	_ = listener.Close()

	attempt := newTestModel(t).connectServer(t.Context(), testConnectRequest(addr, false), defaultDialContext)
	if attempt.err == nil || !strings.HasPrefix(attempt.err.Error(), "Test is not accepting connections.") {
		t.Fatalf("connect error = %v", attempt.err)
	}
}

// Older versions of Mobius send a banned client a message, then hang up
// without replying to the login. We say what the 1.9 client does.
func TestConnectServerExplainsAHangUpDuringLogin(t *testing.T) {
	addr := loginServer(t, func(conn net.Conn, _ *hotline.Transaction) {
		message, _ := hotline.NewTransaction(hotline.TranServerMsg, hotline.NewField(hotline.FieldData, []byte("You are banned"))).MarshalBinary()
		_, _ = conn.Write(message)
		_ = conn.Close()
	})
	attempt := newTestModel(t).connectServer(t.Context(), testConnectRequest(addr, false), defaultDialContext)
	if attempt.err == nil || attempt.err.Error() != "The connection with the server has been closed. Try connecting later." {
		t.Fatalf("connect error = %v", attempt.err)
	}

	m := newTestModel(t)
	attempt.attemptID = startTestConnectAttempt(m)
	_, _ = m.Update(attempt)
	if title := m.modalScreen.GetTitle(); title != "Connection Closed" {
		t.Fatalf("title = %q", title)
	}
}

func TestServerLoginErrorText(t *testing.T) {
	request := serverConnectionRequest{displayName: "Alpha"}
	for want, err := range map[string]error{
		"Alpha refused the login.\n\nCheck your login and password.": &hotline.ReplyError{},
		"Alpha answered, but not as a Hotline server should.":        errors.New("unexpected handshake response: 48545450"),
	} {
		if got := connectAttemptError(t.Context(), request, stepLogin, err); !strings.HasPrefix(got.Error(), want) {
			t.Errorf("text = %q, want %q", got, want)
		}
	}
}

// A server that is down shows a plain explanation, and the cause is logged.
func TestServerDownShowsPlainMessageAndLogsCause(t *testing.T) {
	m := newTestModel(t)
	var logged bytes.Buffer
	m.logger = slog.New(slog.NewTextHandler(&logged, nil))
	m.networkDial = func(context.Context, string, string) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	}

	cmd := m.handleJoinServerConnectMsg(JoinServerConnectMsg{Name: "The Mobius Strip", Addr: "mobius.example:5500"})
	attempts := msgsOfType[serverConnectionAttemptMsg](runQuick(cmd))
	if len(attempts) != 1 {
		t.Fatalf("connect attempts = %d, want 1", len(attempts))
	}
	_, _ = m.Update(attempts[0])

	if m.CurrentScreen() != ScreenModal {
		t.Fatalf("screen = %v, want the error dialog", m.CurrentScreen())
	}
	view := ansi.Strip(m.modalScreen.View().Content)
	if !strings.Contains(view, "The Mobius Strip is not accepting connections.") || strings.Contains(view, "dial tcp") {
		t.Errorf("dialog = %s", view)
	}
	t.Logf("dialog:\n%s", view)
	if !strings.Contains(logged.String(), "connection refused") {
		t.Errorf("log does not hold the cause: %s", logged.String())
	}
}
