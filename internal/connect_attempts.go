package internal

import (
	"context"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
)

// connectTimeout bounds a connection attempt: the dial, the TLS and Hotline
// handshakes, and the login and the server's reply to it.
const connectTimeout = 30 * time.Second

// connectAttempt is a server connection or tracker fetch that a loading
// screen is waiting on. Each loading screen records the ID of its attempt, so
// cancelling the screen cancels exactly that attempt, and a result for an
// attempt that is no longer tracked is dropped.
type connectAttempt struct {
	cancel context.CancelFunc
	// background is set for an attempt with no loading screen: a rejoin of
	// server.
	background bool
	server     Bookmark
	// replaces is the ID of the dropped session a background attempt
	// reconnects, rather than being part of a rejoin.
	replaces string
	// automatic is set for a reconnect the user didn't ask for.
	automatic bool
}

// isRejoin reports whether the attempt is part of a rejoin.
func (a *connectAttempt) isRejoin() bool {
	return a.background && a.replaces == ""
}

// trackerFetchResultMsg carries a tracker fetch's result for its attempt.
type trackerFetchResultMsg struct {
	attemptID uint64
	msg       tea.Msg
}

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
	if m.loadingScreen != nil && slices.Contains(m.screenHistory, ScreenLoading) {
		// The user starts one connection at a time.
		m.endConnectAttempt(m.loadingScreen.attemptID)
		m.retireConnectionLoadingScreen()
	}
	m.loadingScreen = screen
	m.loadingScreen.attemptID = attemptID
	m.PushScreen(ScreenLoading)
	return cmd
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

// handleLoadingCancelledMsgHandler handles when the loading screen is cancelled (ESC pressed)
func (m *Model) handleLoadingCancelledMsgHandler(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	if m.loadingScreen != nil {
		m.endConnectAttempt(m.loadingScreen.attemptID)
		if len(m.sessions) == 0 && isServerScreen(m.CurrentScreen()) {
			m.NavigateTo(ScreenHome)
		}
	}
	return m, nil
}

// fetchTrackersForAttempt runs the tracker fetch and tags its result with the
// attempt.
func fetchTrackersForAttempt(ctx context.Context, attemptID uint64, trackers []string, dial dialContextFunc) tea.Cmd {
	fetch := fetchTrackers(ctx, trackers, dial, trackerGrace)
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
	if _, ok := result.msg.(trackerListMsg); !ok {
		m.retireConnectionLoadingScreen() // a list takes its place
	}
	return m.Update(result.msg)
}
