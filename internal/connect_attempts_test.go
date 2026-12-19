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
	"github.com/jhalter/mobius/hotline"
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
			if !strings.Contains(attempt.err.Error(), "timed out") {
				t.Fatalf("connect error = %q, want a timeout", attempt.err)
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
		if _, err := io.ReadFull(conn, make([]byte, len(hotline.ClientHandshake))); err != nil {
			return
		}
		if _, err := conn.Write(hotline.ServerHandshake); err != nil {
			return
		}
		raw, err := readTransaction(conn)
		if err != nil {
			return
		}
		var login hotline.Transaction
		if _, err := login.Write(raw); err == nil {
			loginReceived <- login.Type
		}
		_, _ = io.Copy(io.Discard, conn)
	}()

	m := newTestModel(t)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	attempt := m.connectServer(ctx, testConnectRequest(listener.Addr().String(), false), defaultDialContext)
	if attempt.err != nil || attempt.session == nil {
		t.Fatalf("connect = %#v", attempt)
	}
	defer attempt.session.Disconnect()
	if got := <-loginReceived; got != hotline.TranLogin {
		t.Fatalf("server received %v, want a login", got)
	}

	// The connect deadline must not outlive the attempt: once it has passed,
	// the session's connection still works.
	<-ctx.Done()
	time.Sleep(20 * time.Millisecond)
	if err := writeTransaction(attempt.session.hlClient, hotline.NewTransaction(hotline.TranKeepAlive, [2]byte{}), time.Second); err != nil {
		t.Fatalf("write after the connect deadline passed: %v", err)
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

func TestCancellingTheLoadingScreenWhileTheLoginIsPendingDisconnects(t *testing.T) {
	m := newTestModel(t)
	attemptID := startTestConnect(m)
	session := newTestSession("pending-login")
	conn := attachRecordingClient(m, session)
	_, _ = m.Update(serverConnectionAttemptMsg{attemptID: attemptID, session: session})
	if len(m.sessions) != 1 || m.CurrentScreen() != ScreenLoading {
		t.Fatalf("after connecting: sessions=%d screen=%v", len(m.sessions), m.CurrentScreen())
	}

	_, cancelCmd := m.Update(LoadingCancelledMsg{})
	if conn.isClosed() {
		t.Fatal("Update closed the connection itself")
	}
	runCommands(t, cancelCmd)
	if len(m.sessions) != 0 || !conn.isClosed() || m.CurrentScreen() != ScreenHome {
		t.Fatalf("after cancelling: sessions=%d closed=%v screen=%v", len(m.sessions), conn.isClosed(), m.CurrentScreen())
	}

	// The read loop ending reports the disconnect; it must not show an error.
	_, cmd := m.Update(disconnectSessionMsg{sessionID: session.ID})
	if cmd != nil {
		t.Fatal("disconnect of a cancelled session returned a command")
	}
}

func TestLoginThatGetsNoReplyTimesOut(t *testing.T) {
	m := newTestModel(t)
	attemptID := startTestConnect(m)
	session := newTestSession("silent-login")
	conn := attachRecordingClient(m, session)
	_, _ = m.Update(serverConnectionAttemptMsg{attemptID: attemptID, session: session})

	_, timeoutCmd := m.Update(connectAttemptTimedOutMsg{attemptID: attemptID})
	runCommands(t, timeoutCmd)
	if len(m.sessions) != 0 || !conn.isClosed() {
		t.Fatalf("after the login timed out: sessions=%d closed=%v", len(m.sessions), conn.isClosed())
	}
	if m.CurrentScreen() != ScreenModal || m.modalScreen == nil || !strings.Contains(m.modalScreen.content, "did not respond") {
		t.Fatalf("login timeout showed screen %v modal %#v", m.CurrentScreen(), m.modalScreen)
	}
	if countScreen(m.screenHistory, ScreenLoading) != 0 {
		t.Fatalf("login timeout left the loading screen: %v", m.screenHistory)
	}
}

func TestConnectTimeoutLeavesALoggedInSessionAlone(t *testing.T) {
	m := newTestModel(t)
	attemptID := startTestConnect(m)
	session := newTestSession("logged-in")
	attachRecordingClient(m, session)
	_, _ = m.Update(serverConnectionAttemptMsg{attemptID: attemptID, session: session})
	_, _ = m.Update(serverConnectedMsg{sessionID: session.ID})

	_, _ = m.Update(connectAttemptTimedOutMsg{attemptID: attemptID})
	if len(m.sessions) != 1 || m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("timeout after login: sessions=%d screen=%v", len(m.sessions), m.CurrentScreen())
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

func TestKeepaliveTickQueuesAKeepaliveAndSchedulesTheNext(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("idle")
	conn := attachRecordingClient(m, session)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0

	_, cmd := m.Update(SessionMsg{SessionID: session.ID, Msg: keepaliveTickMsg{}})
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatal("keepalive tick did not return a send and the next tick")
	}
	runOutbox(t, m, session, batch[0])
	if got := transactionTypes(conn.transactions(t)); len(got) != 1 || got[0] != hotline.TranKeepAlive {
		t.Fatalf("keepalive tick sent %v", got)
	}
}
