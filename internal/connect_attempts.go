package internal

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/mobius/hotline"
)

// connectTimeout bounds a connection attempt: the dial, TLS and Hotline
// handshakes and the login, and then the wait for the server to accept the
// login.
const connectTimeout = 30 * time.Second

// keepaliveInterval is how often an idle session sends a keepalive, matching
// the Hotline client convention, so servers don't drop idle users.
const keepaliveInterval = 300 * time.Second

// connectAttempt is a server connection or tracker fetch that a loading
// screen is waiting on. Each loading screen records the ID of its attempt, so
// cancelling the screen cancels exactly that attempt, and a result for an
// attempt that is no longer tracked is dropped.
type connectAttempt struct {
	cancel context.CancelFunc
	// sessionID is set once a server attempt has connected and sent its
	// login; the attempt then waits for the server's reply.
	sessionID string
}

// connectAttemptTimedOutMsg fires connectTimeout after an attempt starts.
type connectAttemptTimedOutMsg struct {
	attemptID uint64
}

// trackerFetchResultMsg carries a tracker fetch's result for its attempt.
type trackerFetchResultMsg struct {
	attemptID uint64
	msg       tea.Msg
}

// keepaliveTickMsg asks a session to send a keepalive.
type keepaliveTickMsg struct{}

// startConnectAttempt records a new attempt and returns its ID and the
// context that bounds it.
func (m *Model) startConnectAttempt() (uint64, context.Context) {
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	m.lastConnectAttemptID++
	id := m.lastConnectAttemptID
	if m.connectAttempts == nil {
		m.connectAttempts = make(map[uint64]*connectAttempt)
	}
	m.connectAttempts[id] = &connectAttempt{cancel: cancel}
	return id, ctx
}

// showConnectAttemptLoading pushes a loading screen tied to the attempt.
func (m *Model) showConnectAttemptLoading(attemptID uint64, message string) tea.Cmd {
	screen, cmd := NewLoadingScreen(message, m)
	return m.showConnectAttemptScreen(attemptID, screen, cmd)
}

// showConnectAttemptScreen pushes the given loading screen, tied to the
// attempt; cmd is the screen's own start command.
func (m *Model) showConnectAttemptScreen(attemptID uint64, screen *LoadingScreen, cmd tea.Cmd) tea.Cmd {
	m.loadingScreen = screen
	m.loadingScreen.attemptID = attemptID
	m.PushScreen(ScreenLoading)
	return tea.Batch(cmd, tea.Tick(connectTimeout, func(time.Time) tea.Msg {
		return connectAttemptTimedOutMsg{attemptID: attemptID}
	}))
}

// endConnectAttempt stops tracking the attempt and releases its context. It
// returns the attempt, or nil if it was not tracked.
func (m *Model) endConnectAttempt(attemptID uint64) *connectAttempt {
	attempt := m.connectAttempts[attemptID]
	if attempt == nil {
		return nil
	}
	delete(m.connectAttempts, attemptID)
	attempt.cancel()
	return attempt
}

// endConnectAttemptForSession ends the attempt that produced the session, if
// one is still tracked.
func (m *Model) endConnectAttemptForSession(sessionID string) {
	for id, attempt := range m.connectAttempts {
		if attempt.sessionID == sessionID {
			m.endConnectAttempt(id)
			return
		}
	}
}

// cancelConnectAttempt ends the attempt behind a dismissed loading screen. An
// attempt that already connected removes its session, which closes the
// connection without reporting an error.
func (m *Model) cancelConnectAttempt(attemptID uint64) {
	attempt := m.endConnectAttempt(attemptID)
	if attempt == nil || attempt.sessionID == "" {
		return
	}
	if index := m.getSessionIndex(attempt.sessionID); index >= 0 {
		m.removeSession(index)
	}
}

// loadingScreenShowsAttempt reports whether the visible screen is the loading
// screen of the attempt.
func (m *Model) loadingScreenShowsAttempt(attemptID uint64) bool {
	return m.CurrentScreen() == ScreenLoading && m.loadingScreen != nil && m.loadingScreen.attemptID == attemptID
}

func (m *Model) handleConnectAttemptTimedOutMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	attemptID := msg.(connectAttemptTimedOutMsg).attemptID
	attempt := m.connectAttempts[attemptID]
	if attempt == nil || attempt.sessionID == "" {
		// Finished, or still connecting: the attempt's context has the same
		// deadline and ends the connect command with a timeout error.
		return m, nil
	}
	if !m.loadingScreenShowsAttempt(attemptID) {
		// The server answered with an agreement or an error meanwhile.
		m.endConnectAttempt(attemptID)
		return m, nil
	}
	m.cancelConnectAttempt(attemptID)
	m.retireConnectionLoadingScreen()
	if len(m.sessions) == 0 {
		m.NavigateTo(ScreenHome)
	}
	return m, m.showOrDeferGlobalModal(ModalTypeError, "Connection Error",
		"The server did not respond to the login within "+connectTimeout.String()+".", []string{"OK"})
}

// handleLoadingCancelledMsgHandler handles when the loading screen is cancelled (ESC pressed)
func (m *Model) handleLoadingCancelledMsgHandler(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	if m.loadingScreen != nil {
		m.cancelConnectAttempt(m.loadingScreen.attemptID)
		if len(m.sessions) == 0 && isServerScreen(m.CurrentScreen()) {
			m.NavigateTo(ScreenHome)
		}
	}
	return m, nil
}

// fetchTrackerForAttempt runs the tracker fetch and tags its result with the
// attempt.
func fetchTrackerForAttempt(ctx context.Context, attemptID uint64, tracker string, dial dialContextFunc) tea.Cmd {
	fetch := fetchTrackerListWithContext(ctx, tracker, dial)
	return func() tea.Msg {
		return trackerFetchResultMsg{attemptID: attemptID, msg: fetch()}
	}
}

func (m *Model) handleTrackerFetchResultMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	result := msg.(trackerFetchResultMsg)
	if m.endConnectAttempt(result.attemptID) == nil {
		// The user cancelled the fetch; don't take over the screen.
		return m, nil
	}
	return m.Update(result.msg)
}

// scheduleKeepalive returns the command that asks the session for a
// keepalive after keepaliveInterval. A removed session ignores the tick,
// which ends the chain.
func scheduleKeepalive(sessionID string) tea.Cmd {
	return tea.Tick(keepaliveInterval, func(time.Time) tea.Msg {
		return SessionMsg{SessionID: sessionID, Msg: keepaliveTickMsg{}}
	})
}

func (m *Model) handleKeepaliveTick(session *ServerSession) tea.Cmd {
	return tea.Batch(
		m.sendRequest(session, "send keepalive", hotline.NewTransaction(hotline.TranKeepAlive, [2]byte{})),
		scheduleKeepalive(session.ID),
	)
}
