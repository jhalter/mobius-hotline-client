package internal

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

type trackerEffectsConn struct {
	mu          sync.Mutex
	reader      *bytes.Reader
	writes      bytes.Buffer
	deadline    time.Time
	deadlineErr error
	closeCount  int
}

func newTrackerEffectsConn(response []byte) *trackerEffectsConn {
	return &trackerEffectsConn{reader: bytes.NewReader(response)}
}

func (c *trackerEffectsConn) Read(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reader.Read(p)
}

func (c *trackerEffectsConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.writes.Write(p)
}

func (c *trackerEffectsConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closeCount++
	return nil
}

func (c *trackerEffectsConn) LocalAddr() net.Addr  { return trackerEffectsAddr("local") }
func (c *trackerEffectsConn) RemoteAddr() net.Addr { return trackerEffectsAddr("tracker") }

func (c *trackerEffectsConn) SetDeadline(deadline time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deadline = deadline
	return c.deadlineErr
}

func (c *trackerEffectsConn) SetReadDeadline(time.Time) error  { return nil }
func (c *trackerEffectsConn) SetWriteDeadline(time.Time) error { return nil }

func (c *trackerEffectsConn) snapshot() (written []byte, deadline time.Time, closeCount int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]byte(nil), c.writes.Bytes()...), c.deadline, c.closeCount
}

type trackerEffectsAddr string

func (a trackerEffectsAddr) Network() string { return "tcp" }
func (a trackerEffectsAddr) String() string  { return string(a) }

func trackerEffectsListingResponse() []byte {
	name := []byte("Test Server")
	description := []byte("Deterministic listing")
	response := []byte{
		'H', 'T', 'R', 'K', 0x00, 0x01,
		0x00, 0x01,
		0x00, 0x00,
		0x00, 0x01,
		0x00, 0x01,
		127, 0, 0, 1,
		0x15, 0x7c,
		0x00, 0x03,
		0x15, 0x7d,
		byte(len(name)),
	}
	response = append(response, name...)
	response = append(response, byte(len(description)))
	return append(response, description...)
}

func TestTrackerEffectsDialAddressProtocolDecodeDeadlineAndClose(t *testing.T) {
	conn := newTrackerEffectsConn(trackerEffectsListingResponse())
	var network, address string
	dial := func(ctx context.Context, gotNetwork, gotAddress string) (net.Conn, error) {
		network, address = gotNetwork, gotAddress
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Fatal("dial context has no deadline")
		}
		remaining := time.Until(deadline)
		if remaining < 4*time.Second || remaining > trackerDialTimeout {
			t.Fatalf("dial timeout remaining = %v", remaining)
		}
		return conn, nil
	}

	msg := fetchTrackerListWithDial("tracker.example:5498", dial)()
	listing, ok := msg.(trackerListMsg)
	if !ok {
		t.Fatalf("tracker command returned %T, want trackerListMsg", msg)
	}
	if network != "tcp" || address != "tracker.example:5498" {
		t.Fatalf("dial target = %q %q", network, address)
	}
	if len(listing.servers) != 1 {
		t.Fatalf("listing contains %d servers", len(listing.servers))
	}
	server := listing.servers[0]
	if string(server.Name) != "Test Server" || string(server.Description) != "Deterministic listing" || server.Addr() != "127.0.0.1:5500" {
		t.Fatalf("decoded server = %#v", server)
	}

	written, deadline, closeCount := conn.snapshot()
	if !bytes.Equal(written, []byte{'H', 'T', 'R', 'K', 0x00, 0x01}) {
		t.Fatalf("tracker request = %x", written)
	}
	deadlineRemaining := time.Until(deadline)
	if deadlineRemaining < 9*time.Second || deadlineRemaining > trackerConnectionTimeout {
		t.Fatalf("connection deadline remaining = %v", deadlineRemaining)
	}
	if closeCount == 0 {
		t.Fatal("successful tracker connection was not closed")
	}
}

func TestTrackerEffectsDialErrorsAndContextTermination(t *testing.T) {
	t.Run("dial error", func(t *testing.T) {
		wantErr := errors.New("dial unavailable")
		msg := fetchTrackerListWithDial("tracker.example:5498", func(context.Context, string, string) (net.Conn, error) {
			return nil, wantErr
		})()
		errMsg, ok := msg.(errorMsg)
		if !ok || !strings.Contains(errMsg.text, "Could not connect to tracker.example:5498") || !strings.Contains(errMsg.text, wantErr.Error()) {
			t.Fatalf("dial error returned %#v", msg)
		}
	})

	t.Run("cancelled context", func(t *testing.T) {
		parent, cancel := context.WithCancel(context.Background())
		cancel()
		msg := fetchTrackerListWithContext(parent, "tracker.example:5498", func(ctx context.Context, _, _ string) (net.Conn, error) {
			if !errors.Is(ctx.Err(), context.Canceled) {
				t.Fatalf("dial context error = %v", ctx.Err())
			}
			return nil, ctx.Err()
		})()
		errMsg, ok := msg.(errorMsg)
		if !ok || !errors.Is(errMsg.err, context.Canceled) {
			t.Fatalf("cancelled context returned %#v", msg)
		}
	})

	t.Run("expired context", func(t *testing.T) {
		parent, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()
		msg := fetchTrackerListWithContext(parent, "tracker.example:5498", func(ctx context.Context, _, _ string) (net.Conn, error) {
			if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
				t.Fatalf("dial context error = %v", ctx.Err())
			}
			return nil, ctx.Err()
		})()
		errMsg, ok := msg.(errorMsg)
		if !ok || !strings.Contains(errMsg.text, "is not responding") || !errors.Is(errMsg.err, context.DeadlineExceeded) {
			t.Fatalf("expired context returned %#v", msg)
		}
	})
}

func TestTrackerEffectsProtocolReadFailuresCloseConnections(t *testing.T) {
	tests := []struct {
		name     string
		response []byte
	}{
		{name: "truncated tracker header", response: []byte{'H', 'T'}},
		{
			name: "truncated server record",
			response: []byte{
				'H', 'T', 'R', 'K', 0x00, 0x01,
				0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x00, 0x01,
				127, 0, 0,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			conn := newTrackerEffectsConn(test.response)
			msg := fetchTrackerListWithDial("tracker.example:5498", func(context.Context, string, string) (net.Conn, error) {
				return conn, nil
			})()
			errMsg, ok := msg.(errorMsg)
			if !ok || !strings.Contains(errMsg.text, "server list could not be read") || !errors.Is(errMsg.err, io.ErrUnexpectedEOF) {
				t.Fatalf("truncated protocol returned %#v", msg)
			}
			_, _, closeCount := conn.snapshot()
			if closeCount == 0 {
				t.Fatal("connection was not closed after protocol error")
			}
		})
	}
}

func TestTrackerEffectsDeadlineFailureClosesConnection(t *testing.T) {
	wantErr := errors.New("deadline unavailable")
	conn := newTrackerEffectsConn(trackerEffectsListingResponse())
	conn.deadlineErr = wantErr
	msg := fetchTrackerListWithDial("tracker.example:5498", func(context.Context, string, string) (net.Conn, error) {
		return conn, nil
	})()
	errMsg, ok := msg.(errorMsg)
	if !ok || !strings.Contains(errMsg.text, "Could not connect to tracker.example:5498") || !strings.Contains(errMsg.text, wantErr.Error()) {
		t.Fatalf("deadline error returned %#v", msg)
	}
	_, _, closeCount := conn.snapshot()
	if closeCount == 0 {
		t.Fatal("connection was not closed after deadline error")
	}
}

func TestTrackerEffectsHomeCommandCapturesInjectedDial(t *testing.T) {
	m := newTestModel(t)
	m.prefs.Trackers = []string{"captured.example:5498"}
	firstCalls, replacementCalls := 0, 0
	m.networkDial = func(context.Context, string, string) (net.Conn, error) {
		firstCalls++
		return newTrackerEffectsConn(trackerEffectsListingResponse()), nil
	}

	cmd := m.handleHomeTrackerMsg()
	m.networkDial = func(context.Context, string, string) (net.Conn, error) {
		replacementCalls++
		return nil, errors.New("replacement dial must not run")
	}

	result := cmd()
	batch, ok := result.(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatalf("home tracker command returned %T with %d children", result, len(batch))
	}
	fetched, ok := batch[1]().(trackerFetchResultMsg)
	if !ok {
		t.Fatal("captured tracker command did not return a tracker fetch result")
	}
	if _, ok := fetched.msg.(trackerListMsg); !ok {
		t.Fatalf("captured tracker fetch returned %T", fetched.msg)
	}
	if firstCalls != 1 || replacementCalls != 0 {
		t.Fatalf("dial calls = captured %d, replacement %d", firstCalls, replacementCalls)
	}
}
