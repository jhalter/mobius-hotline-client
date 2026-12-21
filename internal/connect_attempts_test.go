package internal

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
	"github.com/jhalter/hotline/hotlinetest"
)

// silentServer accepts connections and never replies. It returns the address
// to dial.
func silentServer(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = conn.Close() })
		}
	}()
	return listener.Addr().String()
}

func testConnectRequest(addr string, useTLS bool) serverConnectionRequest {
	return serverConnectionRequest{displayName: "Test", addr: addr, login: "guest", useTLS: useTLS, username: "tester", icon: []byte{0, 1}}
}

func TestConnectServerTimesOutWhenTheServerNeverAnswers(t *testing.T) {
	for _, useTLS := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "tls"}[useTLS], func(t *testing.T) {
			m := newTestModel(t)
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()

			start := time.Now()
			attempt := m.connectServer(ctx, testConnectRequest(silentServer(t), useTLS), defaultDialContext)
			if attempt.err == nil || attempt.session != nil {
				t.Fatalf("connect to a silent server = %#v, want an error", attempt)
			}
			want := "Test answered, but took too long to log you in"
			if useTLS {
				want = "Could not make a secure connection to Test"
			}
			if !strings.Contains(attempt.err.Error(), want) || !errors.Is(attempt.err, context.DeadlineExceeded) {
				t.Fatalf("connect error = %q, want %q after a timeout", attempt.err, want)
			}
			if elapsed := time.Since(start); elapsed > 5*time.Second {
				t.Fatalf("timing out took %v", elapsed)
			}
		})
	}
}

func TestConnectServerStopsWhenCancelled(t *testing.T) {
	m := newTestModel(t)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)

	attempt := m.connectServer(ctx, testConnectRequest(silentServer(t), false), defaultDialContext)
	if !errors.Is(attempt.err, errConnectCancelled) {
		t.Fatalf("cancelled connect error = %v, want errConnectCancelled", attempt.err)
	}
}

func TestConnectServerLogsInAndClearsTheConnectDeadline(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()
	loginReceived := make(chan hotline.TranType, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		login, err := hotlinetest.ServeLogin(conn)
		if err != nil {
			return
		}
		loginReceived <- login.Type
		_, _ = io.Copy(io.Discard, conn)
	}()

	m := newTestModel(t)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	request := testConnectRequest(listener.Addr().String(), false)
	reached := false
	request.reached = func() { reached = true }
	attempt := m.connectServer(ctx, request, defaultDialContext)
	if attempt.err != nil || attempt.session == nil {
		t.Fatalf("connect = %#v", attempt)
	}
	if !reached {
		t.Error("the attempt did not report reaching the server")
	}
	defer attempt.session.Disconnect()
	if got := <-loginReceived; got != hotline.TranLogin {
		t.Fatalf("server received %v, want a login", got)
	}
	// Keepalives are sent only when the connection goes quiet, which the
	// session can tell only if its connection notes traffic.
	attempt.session.lastTraffic.Store(0)

	// The connect deadline must not outlive the attempt: once it has passed,
	// the session's connection still works.
	<-ctx.Done()
	time.Sleep(20 * time.Millisecond)
	if err := writeTransaction(attempt.session.hlClient, hotline.NewTransaction(hotline.TranKeepAlive), time.Second); err != nil {
		t.Fatalf("write after the connect deadline passed: %v", err)
	}
	if attempt.session.lastTraffic.Load() == 0 {
		t.Error("the session's connection does not note traffic")
	}
}

// loginServer accepts one connection, answers the handshake and reads the
// login, then calls reply with the login.
func loginServer(t *testing.T, reply func(net.Conn, *hotline.Transaction)) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		t.Cleanup(func() { _ = conn.Close() })
		if _, err := io.ReadFull(conn, make([]byte, len(hotline.ClientHandshake))); err != nil {
			return
		}
		if _, err := conn.Write([]byte(hotline.ServerHandshake)); err != nil {
			return
		}
		login, err := hotline.ReadTransaction(conn)
		if err != nil {
			return
		}
		reply(conn, login)
	}()
	return listener.Addr().String()
}

func TestConnectServerTimesOutWhenTheLoginGetsNoReply(t *testing.T) {
	m := newTestModel(t)
	addr := loginServer(t, func(net.Conn, *hotline.Transaction) {})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	attempt := m.connectServer(ctx, testConnectRequest(addr, false), defaultDialContext)
	if attempt.session != nil || attempt.err == nil || !strings.Contains(attempt.err.Error(), "took too long to log you in") {
		t.Fatalf("connect = %#v, want a timeout", attempt)
	}
}

func TestConnectServerReportsARefusedLogin(t *testing.T) {
	m := newTestModel(t)
	addr := loginServer(t, func(conn net.Conn, login *hotline.Transaction) {
		reply, _ := hotline.Transaction{IsReply: true, ID: login.ID, ErrorCode: 1, Fields: []hotline.Field{
			hotline.NewField(hotline.FieldError, []byte("Incorrect login.\x1b[2J")),
		}}.MarshalBinary()
		_, _ = conn.Write(reply)
	})

	attempt := m.connectServer(t.Context(), testConnectRequest(addr, false), defaultDialContext)
	if attempt.session != nil || attempt.err == nil || attempt.err.Error() != "Test refused the login:\n\nIncorrect login." {
		t.Fatalf("connect = %#v, want the server's refusal", attempt)
	}
}

func TestReachingTheServerChecksOffTheFirstStep(t *testing.T) {
	m := newTestModel(t)
	attemptID, _ := m.startConnectAttempt()
	screen, cmd := NewConnectingScreen("Spot", "tester", false, m)
	m.showConnectAttemptScreen(attemptID, screen, cmd)

	_, _ = m.Update(serverReachedMsg{attemptID: attemptID + 1})
	if screen.steps[0].done {
		t.Fatal("another attempt checked off this one's step")
	}
	_, _ = m.Update(serverReachedMsg{attemptID: attemptID})
	if !screen.steps[0].done || screen.steps[1].done {
		t.Fatalf("steps = %#v, want only the first checked off", screen.steps)
	}
}

// startTestConnect starts a connection attempt with its loading screen, as
// joining a server does, and returns the attempt's ID.
func startTestConnect(m *Model) uint64 {
	id, _ := m.startConnectAttempt()
	m.showConnectAttemptLoading(id, "Connecting to server...")
	return id
}

func TestCancellingTheLoadingScreenDropsALateConnection(t *testing.T) {
	m := newTestModel(t)
	attemptID := startTestConnect(m)

	_, _ = m.Update(LoadingCancelledMsg{})
	if m.CurrentScreen() != ScreenHome || len(m.connectAttempts) != 0 {
		t.Fatalf("after cancelling: screen=%v attempts=%d", m.CurrentScreen(), len(m.connectAttempts))
	}

	// The connection completes after the user cancelled.
	session := newTestSession("late")
	conn := attachRecordingClient(m, session)
	_, cmd := m.Update(serverConnectionAttemptMsg{attemptID: attemptID, session: session})
	if len(m.sessions) != 0 || m.CurrentScreen() != ScreenHome {
		t.Fatalf("late connection was installed: sessions=%d screen=%v", len(m.sessions), m.CurrentScreen())
	}
	if cmd == nil {
		t.Fatal("late connection was not closed")
	}
	cmd()
	if !conn.isClosed() {
		t.Fatal("late connection was left open")
	}

	// A late failure is dropped too, rather than showing an error.
	_, _ = m.Update(serverConnectionAttemptMsg{attemptID: attemptID, err: errors.New("refused")})
	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("late failure showed %v", m.CurrentScreen())
	}
}

func TestCancelledTrackerFetchDoesNotTakeOverTheScreen(t *testing.T) {
	m := newTestModel(t)
	m.networkDial = func(context.Context, string, string) (net.Conn, error) {
		return newTrackerEffectsConn(trackerEffectsListingResponse()), nil
	}
	cmd := m.handleHomeTrackerMsg()
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatal("tracker command was not a loading and fetch batch")
	}

	_, _ = m.Update(LoadingCancelledMsg{})
	m.PushScreen(ScreenSettings)

	_, _ = m.Update(batch[1]())
	if m.CurrentScreen() != ScreenSettings {
		t.Fatalf("cancelled tracker fetch replaced the screen with %v", m.CurrentScreen())
	}
}
