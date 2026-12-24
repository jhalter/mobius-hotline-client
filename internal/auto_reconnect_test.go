package internal

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

// reconnectDue ends the session's wait to reconnect, without the wait.
func reconnectDue(t *testing.T, m *Model, session *ServerSession) {
	t.Helper()
	if session.reconnectWait == 0 {
		t.Fatal("not waiting to reconnect")
	}
	play(t, m, SessionMsg{SessionID: session.ID, Msg: reconnectDueMsg{wait: session.reconnectWait}})
}

func TestReconnectingAutomatically(t *testing.T) {
	m, session, dialer := droppingModel(t)
	m.prefs.AutoReconnect = true
	typeText(t, m, "unsent")
	drop(t, m, session)
	if len(dialer.dialled) != 0 || !strings.Contains(screenText(m), "will retry") {
		t.Fatalf("dialled %v at once, or doesn't say it will:\n%s", dialer.dialled, screenText(m))
	}

	// It goes on trying, and says what is wrong once.
	for try := 1; try <= 3; try++ {
		reconnectDue(t, m, session)
		if len(dialer.dialled) != try || len(toastTexts(m)) != 0 {
			t.Fatalf("try %d: dialled %v, toasts %v", try, dialer.dialled, toastTexts(m))
		}
	}
	if n := strings.Count(screenText(m), "couldn't reconnect"); n != 1 {
		t.Fatalf("gave the reason %d times:\n%s", n, screenText(m))
	}

	conn := newQuietConn()
	defer func() { _ = conn.Close() }()
	dialer.conn = conn
	stale := session.reconnectWait
	reconnectDue(t, m, session)
	fresh := m.sessions[1]
	if fresh == session || fresh.offline || fresh.serverScreen.chatInput.Value() != "unsent" {
		t.Fatalf("not back as it was:\n%s", screenText(m))
	}

	// A connection that drops again at once doesn't start the delays over,
	// and an earlier timer doesn't cut them short.
	drop(t, m, fresh)
	if fresh.reconnectTries != 5 {
		t.Fatalf("%d tries, want the count to go on to 5", fresh.reconnectTries)
	}
	dialled := len(dialer.dialled)
	play(t, m, SessionMsg{SessionID: fresh.ID, Msg: reconnectDueMsg{wait: stale}})
	if len(dialer.dialled) != dialled {
		t.Fatal("an earlier wait's timer started a try")
	}
	again := newQuietConn()
	defer func() { _ = again.Close() }()
	dialer.conn = again
	reconnectDue(t, m, fresh)
	steady := m.sessions[1]
	steady.resumedAt = time.Now().Add(-steadyConnection)
	drop(t, m, steady)
	if steady.reconnectTries != 1 {
		t.Fatalf("%d tries after a steady connection, want 1", steady.reconnectTries)
	}
}

func TestReconnectTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, session, _ := droppingModel(t)
		m.prefs.AutoReconnect = true
		start := time.Now()
		msg := m.reconnectLater(session)()
		if waited := time.Since(start); waited != firstReconnectDelay {
			t.Fatalf("waited %v", waited)
		}
		want := SessionMsg{SessionID: session.ID, Msg: reconnectDueMsg{wait: session.reconnectWait}}
		if msg != tea.Msg(want) {
			t.Fatalf("timer sent %#v, want %#v", msg, want)
		}
	})
}

func TestReconnectDelay(t *testing.T) {
	for tries, want := range []time.Duration{2, 4, 8, 16, 32, 64, 128, 256, 512, 600, 600} {
		if got := reconnectDelay(tries); got != want*time.Second {
			t.Errorf("after %d tries: %v, want %v", tries, got, want*time.Second)
		}
	}
	if got := reconnectDelay(100_000); got != maxReconnectDelay {
		t.Errorf("after many tries: %v", got)
	}
}

func TestAskingToReconnectEndsTheWait(t *testing.T) {
	m, session, dialer := droppingModel(t)
	m.prefs.AutoReconnect = true
	drop(t, m, session)
	first := session.reconnectWait
	play(t, m, ctrlKey('r'))
	if len(dialer.dialled) != 1 || session.reconnectWait == 0 || session.reconnectWait == first {
		t.Fatalf("dialled %v, wait %d after %d; want a try and a new wait", dialer.dialled, session.reconnectWait, first)
	}
	play(t, m, SessionMsg{SessionID: session.ID, Msg: reconnectDueMsg{wait: first}})
	if len(dialer.dialled) != 1 {
		t.Fatal("the first wait went on")
	}
}

func TestNotReconnectingAutomatically(t *testing.T) {
	t.Run("the login is refused", func(t *testing.T) {
		m, session, _ := droppingModel(t)
		m.prefs.AutoReconnect = true
		_ = m.showSession(0)
		drop(t, m, session)
		m.toasts = nil
		_ = m.handleReconnectDue(session, reconnectDueMsg{wait: session.reconnectWait})
		id, _ := m.reconnectAttempt(session)
		refused := connectAttemptError(context.Background(), serverConnectionRequest{displayName: "Middle"}, stepLogin,
			fmt.Errorf("login: %w", &hotline.ReplyError{Code: 1, Text: "Incorrect login."}))
		play(t, m, serverConnectionAttemptMsg{attemptID: id, err: refused})
		if session.reconnectWait != 0 || session.serverScreen.connection != stateDisconnected || !toasted(m, "Couldn't reconnect") {
			t.Fatalf("still trying, or doesn't say it stopped: toasts %v", toastTexts(m))
		}
	})
	t.Run("the setting is turned off", func(t *testing.T) {
		m, session, dialer := droppingModel(t)
		m.preferencesWriter = func(string, Settings) error { return nil }
		m.prefs.AutoReconnect = true
		drop(t, m, session)
		wait := session.reconnectWait
		_ = m.handleHomeSettingsMsg()
		play(t, m, SettingsSavedMsg{Username: "tester"})
		play(t, m, SessionMsg{SessionID: session.ID, Msg: reconnectDueMsg{wait: wait}})
		if len(dialer.dialled) != 0 || !strings.Contains(screenText(m), "ctrl+r reconnects") {
			t.Fatalf("dialled %v:\n%s", dialer.dialled, screenText(m))
		}
	})
	t.Run("the tab is closed", func(t *testing.T) {
		m, session, dialer := droppingModel(t)
		m.prefs.AutoReconnect = true
		drop(t, m, session)
		play(t, m, specialKey(tea.KeyEscape))
		play(t, m, SessionMsg{SessionID: session.ID, Msg: reconnectDueMsg{wait: session.reconnectWait}})
		if len(m.sessions) != 2 || len(dialer.dialled) != 0 {
			t.Fatalf("%d tabs, dialled %v", len(m.sessions), dialer.dialled)
		}
	})
}

// A server says so when it shuts down, perhaps to restart. The client comes
// back under the dialog with what it said.
func TestReconnectingAfterTheServersReason(t *testing.T) {
	m, session, dialer := droppingModel(t)
	m.prefs.AutoReconnect = true
	play(t, m, SessionMsg{SessionID: session.ID, Msg: serverDisconnectMsg{text: "Restarting."}})
	drop(t, m, session)
	conn := newQuietConn()
	defer func() { _ = conn.Close() }()
	dialer.conn = conn
	reconnectDue(t, m, session)
	if m.sessions[1].offline || m.CurrentScreen() != ScreenModal || m.modalScreen.content != "Restarting." {
		t.Fatalf("offline %v, screen %v; want to be back with the reason still showing", m.sessions[1].offline, m.CurrentScreen())
	}
}

// A try whose tab is closed is cancelled along with it.
func TestClosingATabStopsAnAutomaticTry(t *testing.T) {
	m, session, _ := droppingModel(t)
	m.prefs.AutoReconnect = true
	drop(t, m, session)
	stopped := make(chan struct{})
	m.networkDial = func(ctx context.Context, _, _ string) (net.Conn, error) {
		<-ctx.Done()
		close(stopped)
		return nil, ctx.Err()
	}
	cmd := m.handleReconnectDue(session, reconnectDueMsg{wait: session.reconnectWait})
	go cmd()
	play(t, m, specialKey(tea.KeyEscape))
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the try goes on")
	}
}
