package internal

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Rejoin: the servers we are on when the app quits are saved as
// LastServers, and the home screen offers to connect to them again. Rejoined
// servers connect one at a time, in their saved tab order, each in a tab of
// its own and with no loading screen.

// HomeRejoinMsg asks to rejoin the servers we were on when the app last quit.
type HomeRejoinMsg struct{}

// serverName is the name a saved server goes by in messages.
func serverName(server Bookmark) string {
	if server.Name != "" {
		return singleLineText(server.Name)
	}
	return singleLineText(server.Addr)
}

// serverKey identifies a server and account, so a server is saved and
// rejoined once however its address was written.
func serverKey(addr, login string, useTLS bool) string {
	if !strings.Contains(addr, ":") {
		if useTLS {
			addr += ":5600"
		} else {
			addr += ":5500"
		}
	}
	return strings.ToLower(addr) + "\x00" + login
}

func bookmarkKey(server Bookmark) string {
	return serverKey(server.Addr, server.Login, server.TLS)
}

// sessionServer is the saved form of the server a session is on.
func sessionServer(session *ServerSession) Bookmark {
	return Bookmark{
		Name:     session.DisplayName,
		Addr:     session.Address,
		Login:    session.login,
		Password: session.password,
		TLS:      session.useTLS,
		UTF8:     session.encoding == sendUTF8,
	}
}

// serversToRejoin are the servers to save for the next start, in order: the
// sessions' servers in tab order, then those a rejoin is still connecting
// to, so quitting part way through a rejoin keeps the rest. An attempt is
// tracked until its session is installed, so it is never both.
func (m *Model) serversToRejoin() []Bookmark {
	var servers []Bookmark
	seen := make(map[string]bool)
	add := func(server Bookmark) {
		if key := bookmarkKey(server); !seen[key] {
			seen[key] = true
			servers = append(servers, server)
		}
	}
	for _, session := range m.sessions {
		add(sessionServer(session))
	}
	for _, attempt := range m.connectAttempts {
		if attempt.isRejoin() {
			add(attempt.server)
		}
	}
	for _, server := range m.rejoinQueue {
		add(server)
	}
	return servers
}

// askToQuit quits, but asks first if that would cut off a transfer. Pressing
// ctrl+q again is as good as a yes.
func (m *Model) askToQuit() tea.Cmd {
	active := len(m.taskManager.GetActive())
	asked := m.quitWarned || m.CurrentScreen() == ScreenModal && m.modalScreen.modalType == ModalTypeQuit
	if active == 0 || asked {
		return m.quit()
	}
	running := "1 transfer is running"
	if active > 1 {
		running = fmt.Sprintf("%d transfers are running", active)
	}
	if m.CurrentScreen() == ScreenModal {
		m.quitWarned = true
		return m.pushToast(toastInfo, running+": ctrl+q again quits")
	}
	return m.confirm(ModalTypeQuit, "Quit now?", running+" and would stop.", []string{"Stay", "Quit"}, m.quit)
}

// quit saves the servers we are on for the next start, then quits. With no
// servers it leaves the saved list as it is, so that quitting from the home
// screen does not forget them.
func (m *Model) quit() tea.Cmd {
	servers := m.serversToRejoin()
	if len(servers) == 0 {
		return tea.Quit
	}
	quit := func() tea.Cmd { return tea.Quit }
	return m.savePreferencesThen(preferencesSaveRequest{
		failure: "Failed to save the servers to rejoin",
		apply: func(settings Settings) (Settings, bool) {
			settings.LastServers = servers
			return settings, true
		},
		onSaved:   quit,
		onUnsaved: quit,
	})
}

// connectedTo reports whether a session is on the server with its account.
func (m *Model) connectedTo(server Bookmark) bool {
	key := bookmarkKey(server)
	for _, session := range m.sessions {
		if !session.offline && serverKey(session.Address, session.login, session.useTLS) == key {
			return true
		}
	}
	return false
}

// rejoining reports whether a rejoin is under way.
func (m *Model) rejoining() bool {
	if len(m.rejoinQueue) > 0 {
		return true
	}
	for _, attempt := range m.connectAttempts {
		if attempt.isRejoin() {
			return true
		}
	}
	return false
}

func (m *Model) handleHomeRejoinAction(tea.Msg) (tea.Model, tea.Cmd) {
	if m.rejoining() {
		return m, m.pushToast(toastInfo, "Already rejoining servers")
	}
	var queue []Bookmark
	for _, server := range m.prefs.LastServers {
		if !m.connectedTo(server) {
			queue = append(queue, server)
		}
	}
	switch len(queue) {
	case 0:
		return m, m.pushToast(toastInfo, "Already on those servers")
	case 1:
		m.rejoinQueue = queue
		return m, tea.Batch(m.pushToast(toastInfo, "Rejoining "+serverName(queue[0])), m.continueRejoin())
	default:
		m.rejoinQueue = queue
		return m, tea.Batch(m.pushToast(toastInfo, fmt.Sprintf("Rejoining %d servers", len(queue))), m.continueRejoin())
	}
}

// continueRejoin connects to the next server a rejoin has yet to, once the
// last one has finished connecting or failed. Update calls it after every
// message.
func (m *Model) continueRejoin() tea.Cmd {
	if len(m.rejoinQueue) == 0 {
		return nil
	}
	for _, attempt := range m.connectAttempts {
		if attempt.isRejoin() {
			return nil
		}
	}
	for len(m.rejoinQueue) > 0 {
		server := m.rejoinQueue[0]
		m.rejoinQueue = m.rejoinQueue[1:]
		if m.connectedTo(server) {
			continue
		}
		if len(m.sessions) >= MaxSessions {
			m.rejoinQueue = nil
			return m.showOrDeferGlobalModal(ModalTypeError, "Connection Error", maxSessionsError().Error(), []string{"OK"})
		}
		return m.connectInBackground(server, "")
	}
	return nil
}

// connectInBackground connects to the server with no loading screen, in place
// of the dropped session with the ID replaces if that isn't "".
func (m *Model) connectInBackground(server Bookmark, replaces string) tea.Cmd {
	displayName := server.Name
	if displayName == "" {
		displayName = server.Addr
	}
	request := serverConnectionRequest{
		searchServers: m.prefs.FileSearchServers,
		sessionID:     replaces,
		displayName:   displayName,
		addr:          server.Addr,
		login:         server.Login,
		password:      server.Password,
		useTLS:        server.TLS,
		encoding:      textEncoding(server.UTF8),
		username:      m.prefs.Username,
		icon:          append([]byte(nil), m.prefs.IconBytes()...),
	}

	attemptID, ctx := m.startConnectAttempt()
	attempt := m.connectAttempts[attemptID]
	attempt.background = true
	attempt.server = server
	attempt.replaces = replaces

	// The attempt's context bounds the connection and the login.
	dial := m.resolvedDialContext()
	return func() tea.Msg {
		result := m.connectServer(ctx, request, dial)
		result.attemptID = attemptID
		return result
	}
}
