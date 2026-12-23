package internal

import (
	"slices"

	tea "charm.land/bubbletea/v2"
)

// send queues a message for the Bubble Tea update loop. messageSink is a
// lightweight test seam; production code uses the running program.
func (m *Model) send(msg tea.Msg) {
	if m.messageSink != nil {
		m.messageSink(msg)
		return
	}
	if m.program != nil {
		m.program.Send(msg)
	}
}

// CurrentScreen returns the current screen, or ScreenHome if history is empty
func (m *Model) CurrentScreen() Screen {
	if len(m.screenHistory) == 0 {
		return ScreenHome
	}
	return m.screenHistory[len(m.screenHistory)-1]
}

// PreviousScreen returns the previous screen, or ScreenHome if insufficient history
func (m *Model) PreviousScreen() Screen {
	if len(m.screenHistory) < 2 {
		return ScreenHome
	}
	return m.screenHistory[len(m.screenHistory)-2]
}

// PushScreen adds a new screen to history (modal/overlay pattern)
func (m *Model) PushScreen(screen Screen) {
	m.screenHistory = append(m.screenHistory, screen)
	// Also update session's screen history for server-specific screens
	if session := m.activeSession(); session != nil && isServerScreen(screen) {
		session.PushScreen(screen)
	}
}

// PopScreen removes current screen and returns to previous
// Returns the screen we're now on
func (m *Model) PopScreen() Screen {
	rootScreen := m.CurrentScreen()
	if session := m.activeSession(); session != nil && isServerScreen(rootScreen) && len(session.screenHistory) > 1 {
		visibleSessionScreen := session.CurrentScreen()
		session.PopScreen()
		nextSessionScreen := session.CurrentScreen()
		if len(m.screenHistory) > 1 && rootScreen == visibleSessionScreen {
			m.screenHistory = m.screenHistory[:len(m.screenHistory)-1]
		} else if len(m.screenHistory) == 0 {
			m.screenHistory = []Screen{nextSessionScreen}
		} else {
			m.screenHistory[len(m.screenHistory)-1] = nextSessionScreen
		}
		return m.CurrentScreen()
	}

	if len(m.screenHistory) <= 1 {
		m.screenHistory = []Screen{ScreenHome}
		return ScreenHome
	}
	popped := m.screenHistory[len(m.screenHistory)-1]
	m.screenHistory = m.screenHistory[:len(m.screenHistory)-1]
	// Also update session's screen history for server-specific screens
	if session := m.activeSession(); session != nil && isServerScreen(popped) {
		session.PopScreen()
	}
	return m.screenHistory[len(m.screenHistory)-1]
}

// openGlobalScreen shows a screen that belongs to no server, on top of where
// the user is, so closing it goes back there. There is one of each, so one
// that is already open further back moves to the top.
func (m *Model) openGlobalScreen(screen Screen) {
	m.screenHistory = slices.DeleteFunc(m.screenHistory, func(s Screen) bool { return s == screen })
	m.PushScreen(screen)
}

// answerFirst says what the user has to do before going anywhere else, or is
// "". A dialog and the connecting screen stay on top until they are done with,
// so there is never more than one of each and nothing can be left under
// another screen.
func (m *Model) answerFirst() string {
	switch m.CurrentScreen() {
	case ScreenModal:
		if m.modalScreen != nil && m.modalScreen.joining {
			return "Joining. esc leaves the server"
		}
		return "Answer the dialog first"
	case ScreenLoading:
		return "esc stops connecting"
	}
	return ""
}

// toggleGlobalScreen closes the screen when it is the one shown, and
// otherwise calls open and shows it, in place of the quick menu if that is
// open.
func (m *Model) toggleGlobalScreen(screen Screen, open func()) {
	switch m.CurrentScreen() {
	case screen:
		m.PopScreen()
		return
	case ScreenQuickMenu:
		m.PopScreen()
	}
	open()
	m.openGlobalScreen(screen)
}

// visibleScreen returns the concrete screen currently displayed. Root history
// only needs to identify session ownership; the active session owns its exact
// screen history.
func (m *Model) visibleScreen() Screen {
	rootScreen := m.CurrentScreen()
	if session := m.activeSession(); session != nil && isServerScreen(rootScreen) {
		return session.CurrentScreen()
	}
	return rootScreen
}

// ReplaceScreen replaces the current screen without adding to history
// Used when switching between peer screens (e.g., News -> MessageBoard from ServerUI)
func (m *Model) ReplaceScreen(screen Screen) {
	if len(m.screenHistory) == 0 {
		m.screenHistory = []Screen{screen}
	} else {
		m.screenHistory[len(m.screenHistory)-1] = screen
	}
	// Also update session's screen history for server-specific screens
	if session := m.activeSession(); session != nil && isServerScreen(screen) {
		session.ReplaceScreen(screen)
	}
}

// NavigateTo clears history and jumps to a screen (hard navigation)
// Used for disconnect, logout, or other full resets
func (m *Model) NavigateTo(screen Screen) {
	m.screenHistory = []Screen{screen}
	// Also update session's screen history for server-specific screens
	if session := m.activeSession(); session != nil && isServerScreen(screen) {
		session.NavigateTo(screen)
	}
}

// activeSession returns the currently active server session, or nil if none
func (m *Model) activeSession() *ServerSession {
	if m.activeSessionIndex < 0 || m.activeSessionIndex >= len(m.sessions) {
		return nil
	}
	return m.sessions[m.activeSessionIndex]
}

// getSessionByID returns the session with the given ID, or nil if not found
func (m *Model) getSessionByID(id string) *ServerSession {
	for _, s := range m.sessions {
		if s.ID == id {
			return s
		}
	}
	return nil
}

// getSessionIndex returns the index of the session with the given ID, or -1 if not found
func (m *Model) getSessionIndex(id string) int {
	for i, s := range m.sessions {
		if s.ID == id {
			return i
		}
	}
	return -1
}

// switchToSession switches to the session at the given index
func (m *Model) switchToSession(index int) tea.Cmd {
	if index < 0 || index >= len(m.sessions) {
		return nil
	}
	m.activeSessionIndex = index
	// Clear unread indicator for the session we're switching to
	m.sessions[index].hasUnreadActivity = false
	m.sessions[index].calledFor = false
	return m.showNextDeferredModal()
}

// showSession switches to the session at the given index and, from a screen
// that belongs to no server, goes to it. A form keeps the screen, so what was
// typed isn't lost, and an upload goes to the server it was chosen for.
func (m *Model) showSession(index int) tea.Cmd {
	if index < 0 || index >= len(m.sessions) {
		return nil
	}
	for _, form := range []Screen{ScreenJoinServer, ScreenSettings, ScreenFilePicker} {
		switch {
		case m.CurrentScreen() == form:
			return nil
		case slices.Contains(m.screenHistory, form):
			// Something else, such as the logs, is over it for now.
			return m.pushToast(toastInfo, "Close the open form first")
		}
	}
	switch m.CurrentScreen() {
	case ScreenHome, ScreenBookmarks, ScreenTracker, ScreenLogs:
		m.screenHistory = []Screen{m.sessions[index].CurrentScreen()}
	}
	return m.switchToSession(index)
}

// showActiveSessionBeneath puts the active session, or the home screen if there
// is none, under whatever else is open, such as a form. It is for when the
// active session changes without the user asking: one was removed, or one
// joined in the background.
func (m *Model) showActiveSessionBeneath() {
	shown := []Screen{ScreenHome}
	if next := m.activeSession(); next != nil {
		shown[0] = next.CurrentScreen()
		next.hasUnreadActivity, next.calledFor = false, false
	}
	for _, screen := range m.screenHistory {
		if isServerScreen(screen) || screen == ScreenHome ||
			screen == ScreenFilePicker && m.getSessionByID(m.filePickerSession) == nil {
			continue
		}
		shown = append(shown, screen)
	}
	m.screenHistory = shown
}

// switchToNextSession cycles to the next session
func (m *Model) switchToNextSession() tea.Cmd {
	if len(m.sessions) == 0 {
		return nil
	}
	return m.showSession((m.activeSessionIndex + 1) % len(m.sessions))
}

// switchToPreviousSession cycles to the previous session
func (m *Model) switchToPreviousSession() tea.Cmd {
	if len(m.sessions) == 0 {
		return nil
	}
	index := m.activeSessionIndex - 1
	if index < 0 {
		index = len(m.sessions) - 1
	}
	return m.showSession(index)
}

// removeSession removes the session at the given index and adjusts activeSessionIndex
func (m *Model) removeSession(index int) {
	if index < 0 || index >= len(m.sessions) {
		return
	}

	// Clean up transfers before disconnecting so pending tasks always reach a
	// terminal state even when no protocol reply can arrive.
	session := m.sessions[index]
	m.failPendingTransfersForSession(session)
	m.closeQuickview(session)
	clear(session.pendingQuickviews)
	if id, trying := m.reconnectAttempt(session); trying {
		m.endConnectAttempt(id)
	}
	// Closing can block (a TLS close writes to the server), so Update hands
	// the connection to a command; see closePendingConnections.
	if client := session.detach(); client != nil {
		m.connectionsToClose = append(m.connectionsToClose, client)
	}

	// Remove from slice
	m.sessions = append(m.sessions[:index], m.sessions[index+1:]...)

	// Adjust active index
	if len(m.sessions) == 0 {
		m.activeSessionIndex = -1
	} else if m.activeSessionIndex >= len(m.sessions) {
		m.activeSessionIndex = len(m.sessions) - 1
	} else if m.activeSessionIndex > index {
		m.activeSessionIndex--
	}
}

// hasActiveSessions returns true if there is at least one active session
func (m *Model) hasActiveSessions() bool {
	return len(m.sessions) > 0
}

// currentScreen returns the current screen as a ScreenModel interface
func (m *Model) currentScreen() ScreenModel {
	screen := m.visibleScreen()

	// Check if this is a server-specific screen that belongs to the active session
	if session := m.activeSession(); session != nil && isServerScreen(screen) {
		return session.currentScreenModel()
	}

	return globalScreenModel(m, screen)
}
