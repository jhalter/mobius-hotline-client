package internal

import (
	"context"
	"errors"
	"net"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func rejoinTestSession(id, name, addr, login string) *ServerSession {
	session := newTestSession(id)
	session.DisplayName = name
	session.Address = addr
	session.login = login
	session.password = "secret-" + id
	return session
}

func msgsOfType[T any](msgs []tea.Msg) []T {
	var found []T
	for _, msg := range msgs {
		if typed, ok := msg.(T); ok {
			found = append(found, typed)
		}
	}
	return found
}

func TestQuitSavesTheServersWeAreOn(t *testing.T) {
	m := newTestModel(t)
	m.prefs.LastServers = []Bookmark{{Name: "Old", Addr: "old.example:5500"}}
	m.sessions = []*ServerSession{
		rejoinTestSession("a", "Alpha", "alpha.example:5500", "guest"),
		rejoinTestSession("b", "Beta", "beta.example:5600", "admin"),
		// The same server and account again is saved once.
		rejoinTestSession("c", "Alpha again", "ALPHA.example:5500", "guest"),
	}
	m.sessions[1].useTLS = true
	m.activeSessionIndex = 0
	var saved []Settings
	m.preferencesWriter = func(_ string, settings Settings) error {
		saved = append(saved, cloneSettings(&settings))
		return nil
	}

	_, cmd := m.Update(tea.KeyPressMsg{Code: 'q', Mod: tea.ModCtrl})
	msgs := runQuick(cmd)
	if len(msgsOfType[tea.QuitMsg](msgs)) != 0 {
		t.Fatal("quit before the servers were saved")
	}
	results := msgsOfType[preferencesSavedMsg](msgs)
	if len(results) != 1 {
		t.Fatalf("ctrl+q produced %#v, want one preferences write", msgs)
	}
	_, cmd = m.Update(results[0])
	if len(msgsOfType[tea.QuitMsg](runQuick(cmd))) != 1 {
		t.Fatal("did not quit once the servers were saved")
	}

	want := []Bookmark{
		{Name: "Alpha", Addr: "alpha.example:5500", Login: "guest", Password: "secret-a"},
		{Name: "Beta", Addr: "beta.example:5600", Login: "admin", Password: "secret-b", TLS: true},
	}
	if len(saved) != 1 || !reflect.DeepEqual(saved[0].LastServers, want) {
		t.Fatalf("saved %#v, want %#v", saved, want)
	}
	if !reflect.DeepEqual(m.prefs.LastServers, want) {
		t.Fatalf("prefs.LastServers = %#v", m.prefs.LastServers)
	}
}

func TestQuitStillQuitsWhenSavingFails(t *testing.T) {
	m := newTestModel(t)
	m.sessions = []*ServerSession{rejoinTestSession("a", "Alpha", "alpha.example:5500", "guest")}
	m.activeSessionIndex = 0
	m.preferencesWriter = func(string, Settings) error { return errors.New("disk full") }

	_, cmd := m.Update(tea.KeyPressMsg{Code: 'q', Mod: tea.ModCtrl})
	results := msgsOfType[preferencesSavedMsg](runQuick(cmd))
	if len(results) != 1 {
		t.Fatal("no preferences write")
	}
	_, cmd = m.Update(results[0])
	if len(msgsOfType[tea.QuitMsg](runQuick(cmd))) != 1 {
		t.Fatal("a failed save kept the app from quitting")
	}
}

func TestQuitWithNoServersKeepsTheSavedList(t *testing.T) {
	m := newTestModel(t)
	m.prefs.LastServers = []Bookmark{{Name: "Alpha", Addr: "alpha.example:5500"}}
	m.preferencesWriter = func(string, Settings) error {
		t.Fatal("quitting with no servers wrote the preferences")
		return nil
	}
	_, cmd := m.Update(HomeQuitMsg{})
	if len(msgsOfType[tea.QuitMsg](runQuick(cmd))) != 1 {
		t.Fatal("q on the home screen did not quit")
	}
	if len(m.prefs.LastServers) != 1 {
		t.Fatalf("LastServers = %#v", m.prefs.LastServers)
	}
}

func TestHomeMenuOffersToRejoinOnlyWithSavedServers(t *testing.T) {
	m := newTestModel(t)
	m.welcomeBanner = "HOTLINE"
	screen := NewHomeScreen(m)
	screen.SetSize(100, 30)
	if strings.Contains(screen.View().Content, "Rejoin") {
		t.Fatal("rejoin offered with no saved servers")
	}
	if _, cmd := screen.Update(tea.KeyPressMsg{Code: 'r', Text: "r"}); cmd != nil {
		t.Fatal("r did something with no saved servers")
	}

	m.prefs.LastServers = []Bookmark{{Addr: "a.example"}, {Addr: "b.example"}}
	screen = NewHomeScreen(m)
	screen.SetSize(100, 30)
	if line := homeLineWith(t, screen, "Rejoin 2 Servers"); !strings.Contains(line, "❯") {
		t.Fatalf("the cursor does not start on rejoin: %q", line)
	}
	_, cmd := screen.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if msg := homeCmdMsg(t, cmd); !reflect.DeepEqual(msg, HomeRejoinMsg{}) {
		t.Fatalf("enter = %#v", msg)
	}
	_, cmd = screen.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if msg := homeCmdMsg(t, cmd); !reflect.DeepEqual(msg, HomeQuitMsg{}) || screen.selected != len(homeMenuEntries) {
		t.Fatalf("q = %#v, cursor %d", msg, screen.selected)
	}

	m.prefs.LastServers = m.prefs.LastServers[:1]
	screen = NewHomeScreen(m)
	homeLineWith(t, screen, "Rejoin Server")
}

// rejoinDialer records the addresses dialled and refuses them all.
type rejoinDialer struct {
	mu    sync.Mutex
	addrs []string
}

func (d *rejoinDialer) dial(_ context.Context, _, addr string) (net.Conn, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.addrs = append(d.addrs, addr)
	return nil, errors.New("connection refused")
}

func (d *rejoinDialer) dialled() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.addrs...)
}

func TestRejoinConnectsToEachServerInTurn(t *testing.T) {
	m := newTestModel(t)
	dialer := &rejoinDialer{}
	m.networkDial = dialer.dial
	m.prefs.LastServers = []Bookmark{
		{Name: "Alpha", Addr: "alpha.example:5500"},
		{Name: "Beta", Addr: "beta.example"},
		{Name: "Gamma", Addr: "gamma.example", TLS: true},
	}
	// We are already on Beta.
	m.sessions = []*ServerSession{rejoinTestSession("b", "Beta", "beta.example:5500", "")}
	m.activeSessionIndex = 0

	_, cmd := m.Update(HomeRejoinMsg{})
	attempts := msgsOfType[serverConnectionAttemptMsg](runQuick(cmd))
	if got := dialer.dialled(); !reflect.DeepEqual(got, []string{"alpha.example:5500"}) || len(attempts) != 1 {
		t.Fatalf("dialled %v, attempts %d; want Alpha alone first", got, len(attempts))
	}
	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("rejoin showed %v", m.CurrentScreen())
	}

	// A second rejoin while this one runs starts nothing new.
	_, cmd = m.Update(HomeRejoinMsg{})
	if len(msgsOfType[serverConnectionAttemptMsg](runQuick(cmd))) != 0 {
		t.Fatal("a second rejoin connected again")
	}

	// Alpha fails: its error names it, and the rejoin moves on to Gamma,
	// skipping Beta.
	_, cmd = m.Update(attempts[0])
	if m.CurrentScreen() != ScreenModal || !strings.Contains(m.modalScreen.content, "Could not connect to Alpha") {
		t.Fatalf("screen %v, modal %#v", m.CurrentScreen(), m.modalScreen)
	}
	attempts = msgsOfType[serverConnectionAttemptMsg](runQuick(cmd))
	if got := dialer.dialled(); !reflect.DeepEqual(got, []string{"alpha.example:5500", "gamma.example:5600"}) || len(attempts) != 1 {
		t.Fatalf("dialled %v, attempts %d", got, len(attempts))
	}
	_, cmd = m.Update(attempts[0])
	runQuick(cmd)
	if m.rejoining() {
		t.Fatal("the rejoin did not finish")
	}
	if len(dialer.dialled()) != 2 {
		t.Fatalf("dialled %v", dialer.dialled())
	}
}

func TestRejoinedSessionsJoinInTabsOfTheirOwn(t *testing.T) {
	m := newTestModel(t)
	m.prefs.LastServers = []Bookmark{
		{Name: "Alpha", Addr: "alpha.example:5500"},
		{Name: "Beta", Addr: "beta.example:5500"},
	}
	m.Update(HomeRejoinMsg{})
	firstID := m.lastConnectAttemptID
	if len(m.connectAttempts) != 1 {
		t.Fatal("Beta started before Alpha was in")
	}

	// Alpha logs in: with no other session it becomes the active one.
	alpha := rejoinTestSession("alpha", "Alpha", "alpha.example:5500", "")
	attachRecordingClient(m, alpha)
	m.Update(serverConnectionAttemptMsg{attemptID: firstID, session: alpha})
	if m.activeSession() != alpha {
		t.Fatal("the first rejoined session is not active")
	}
	if m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("screen = %v after Alpha logged in", m.CurrentScreen())
	}

	// Beta started once Alpha was in, and joins without taking over.
	secondID := m.lastConnectAttemptID
	if secondID == firstID || !m.connectAttempts[secondID].background {
		t.Fatal("Beta did not start once Alpha was in")
	}
	beta := rejoinTestSession("beta", "Beta", "beta.example:5500", "")
	attachRecordingClient(m, beta)
	m.Update(serverConnectionAttemptMsg{attemptID: secondID, session: beta})
	if m.activeSession() != alpha || len(m.sessions) != 2 || m.sessions[1] != beta {
		t.Fatalf("active %v, sessions %v", m.activeSession().ID, m.sessions)
	}
	if beta.serverScreen == nil {
		t.Fatal("Beta has no server screen")
	}
	if m.rejoining() {
		t.Fatal("the rejoin did not finish")
	}
}

func TestQuitDuringARejoinKeepsTheServersStillToJoin(t *testing.T) {
	m := newTestModel(t)
	m.prefs.LastServers = []Bookmark{
		{Name: "Alpha", Addr: "alpha.example:5500"},
		{Name: "Beta", Addr: "beta.example:5500"},
	}
	m.Update(HomeRejoinMsg{})
	if got := m.serversToRejoin(); !reflect.DeepEqual(got, m.prefs.LastServers) {
		t.Fatalf("serversToRejoin = %#v", got)
	}
}

func TestRejoinTimeoutDropsTheSilentServer(t *testing.T) {
	m := newTestModel(t)
	m.prefs.LastServers = []Bookmark{{Name: "Alpha", Addr: "alpha.example:5500"}}
	m.Update(HomeRejoinMsg{})
	id := m.lastConnectAttemptID

	// The attempt's deadline passes while the server considers the login.
	expired, cancel := context.WithDeadline(context.Background(), time.Now())
	defer cancel()
	<-expired.Done()
	m.Update(serverConnectionAttemptMsg{attemptID: id, err: connectAttemptError(expired, serverConnectionRequest{displayName: "Alpha"}, stepLogin, os.ErrDeadlineExceeded)})
	if len(m.sessions) != 0 || m.rejoining() {
		t.Fatalf("sessions %d, rejoining %v", len(m.sessions), m.rejoining())
	}
	if m.CurrentScreen() != ScreenModal || !strings.HasPrefix(m.modalScreen.content, "Alpha answered, but took too long") {
		t.Fatalf("screen %v, modal %#v", m.CurrentScreen(), m.modalScreen)
	}
}
