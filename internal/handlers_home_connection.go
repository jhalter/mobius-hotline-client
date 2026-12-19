package internal

import (
	"encoding/binary"
	"fmt"
	"net"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/mobius/hotline"
)

func (m *Model) handleTrackerListMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Pop loading screen if it's active
	if m.CurrentScreen() == ScreenLoading {
		m.PopScreen()
	}
	trackerMessage := msg.(trackerListMsg)
	m.trackerScreen = NewTrackerScreen(trackerMessage.servers, m)
	m.ReplaceScreen(ScreenTracker)
	return m, nil
}

func (m *Model) handleTrackerServerSelectedMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	serverMsg := msg.(TrackerServerSelectedMsg)
	srv := serverMsg.Server
	serverAddr := srv.Addr()
	useTLS := false
	if tlsPort := binary.BigEndian.Uint16(srv.TLSPort[:]); tlsPort != 0 {
		serverAddr = net.JoinHostPort(net.IP(srv.IPAddr[:]).String(), fmt.Sprintf("%d", tlsPort))
		useTLS = true
	}

	// Create join server screen with tracker server details
	var cmd tea.Cmd
	m.joinServerScreen, cmd = NewJoinServerScreenForConnect(
		hotlineText(srv.Name),
		serverAddr,
		hotline.GuestAccount,
		"",
		useTLS,
		ScreenTracker,
		m,
	)
	m.ReplaceScreen(ScreenJoinServer)

	return m, cmd
}

func (m *Model) handleTrackerCancelledMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.NavigateTo(ScreenHome)
	return m, nil
}

func (m *Model) handleSettingsSavedMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	settingsMsg := msg.(SettingsSavedMsg)

	updatedPreferences := cloneSettings(m.prefs)
	updatedPreferences.Username = settingsMsg.Username
	updatedPreferences.IconID = settingsMsg.IconID
	updatedPreferences.Tracker = settingsMsg.Tracker
	updatedPreferences.DownloadDir = settingsMsg.DownloadDir
	updatedPreferences.EnableBell = settingsMsg.EnableBell
	updatedPreferences.EnableSounds = settingsMsg.EnableSounds
	updatedPreferences.DisableMouse = settingsMsg.DisableMouse

	if err := m.persistPreferences(updatedPreferences); err != nil {
		m.logger.Error("Failed to save preferences", "err", err)
		return m, preferenceErrorCommand("Failed to save preferences", err)
	}
	*m.prefs = updatedPreferences

	// Update the active download directory; a blank setting means the default.
	m.downloadDir = resolveDownloadDir(m.prefs.DownloadDir, m.defaultDownloadDir)

	// Update sound player enabled state
	if m.soundPlayer != nil {
		m.soundPlayer.SetEnabled(m.prefs.EnableSounds)
	}

	m.PopScreen()
	return m, m.pushToast(toastSuccess, "Settings saved")
}

func (m *Model) handleSettingsCancelledMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}

func (m *Model) handleBookmarkSelectedMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	bookmarkMsg := msg.(BookmarkSelectedMsg)
	bm := bookmarkMsg.Bookmark

	// Create join server screen with bookmark details
	var cmd tea.Cmd
	m.joinServerScreen, cmd = NewJoinServerScreenForConnect(
		bm.Name,
		bm.Addr,
		bm.Login,
		bm.Password,
		bm.TLS,
		ScreenBookmarks,
		m,
	)
	m.ReplaceScreen(ScreenJoinServer)

	return m, cmd
}

func (m *Model) handleBookmarkEditMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	bookmarkMsg := msg.(BookmarkEditMsg)
	bm := bookmarkMsg.Bookmark

	// Create join server screen for editing bookmark
	var cmd tea.Cmd
	m.joinServerScreen, cmd = NewJoinServerScreenForEdit(bm, bookmarkMsg.Index, m)
	m.ReplaceScreen(ScreenJoinServer)

	return m, cmd
}

func (m *Model) handleBookmarkCreateMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Create join server screen for creating new bookmark
	var cmd tea.Cmd
	m.joinServerScreen, cmd = NewJoinServerScreenForCreate(m)
	m.ReplaceScreen(ScreenJoinServer)

	return m, cmd
}

func (m *Model) handleBookmarkCancelledMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.NavigateTo(ScreenHome)
	return m, nil
}

// JoinServerScreen message handlers

func (m *Model) handleJoinServerConnectMsg(msg JoinServerConnectMsg) tea.Cmd {
	if len(m.sessions) >= MaxSessions {
		return func() tea.Msg {
			return serverConnectionAttemptMsg{err: fmt.Errorf("maximum of %d server connections reached", MaxSessions)}
		}
	}

	// Save bookmark if requested
	if msg.Save {
		updatedPreferences := cloneSettings(m.prefs)
		updatedPreferences.AddBookmark(msg.Name, msg.Addr, msg.Login, msg.Password, msg.TLS)
		if err := m.persistPreferences(updatedPreferences); err != nil {
			m.logger.Error("Failed to save bookmark", "err", err)
			return preferenceErrorCommand("Failed to save bookmark", err)
		}
		*m.prefs = updatedPreferences
	}

	displayName := msg.Name
	if displayName == "" {
		displayName = msg.Addr
	}
	request := serverConnectionRequest{
		displayName: displayName,
		addr:        msg.Addr,
		login:       msg.Login,
		password:    msg.Password,
		useTLS:      msg.TLS,
		username:    m.prefs.Username,
		icon:        append([]byte(nil), m.prefs.IconBytes()...),
	}

	// Show loading screen while connecting
	var loadingCmd tea.Cmd
	m.loadingScreen, loadingCmd = NewLoadingScreen("Connecting to server...", m)
	m.PushScreen(ScreenLoading)

	// Connect to server asynchronously
	connectCmd := func() tea.Msg {
		return m.connectServer(request)
	}

	return tea.Batch(loadingCmd, connectCmd)
}

func (m *Model) handleServerConnectionAttemptMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	attemptMsg := msg.(serverConnectionAttemptMsg)
	if attemptMsg.err != nil || attemptMsg.session == nil {
		errorText := "Connection completed without a session"
		if attemptMsg.err != nil {
			errorText = attemptMsg.err.Error()
		}
		// The loading screen may be immediately visible or underneath another
		// modal that arrived while the connection attempt was in flight. Retire
		// exactly one loading frame before showing or queueing the failure.
		m.retireConnectionLoadingScreen()
		return m, m.showOrDeferGlobalModal(ModalTypeError, "Connection Error", errorText, []string{"OK"})
	}

	// Commands only construct connected sessions. The update loop owns adding the
	// session and selecting it.
	m.sessions = append(m.sessions, attemptMsg.session)
	m.activeSessionIndex = len(m.sessions) - 1

	// Connection succeeded - keep loading screen until serverConnectedMsg arrives
	return m, m.waitForSessionDisconnect(
		attemptMsg.session.ID,
		attemptMsg.session.hlClient,
		attemptMsg.session.connectionCtx,
	)
}

func (m *Model) retireConnectionLoadingScreen() {
	for index := len(m.screenHistory) - 1; index >= 0; index-- {
		if m.screenHistory[index] != ScreenLoading {
			continue
		}
		m.screenHistory = append(m.screenHistory[:index], m.screenHistory[index+1:]...)
		if len(m.screenHistory) == 0 {
			m.screenHistory = []Screen{ScreenHome}
		}
		return
	}
}

func (m *Model) handleJoinServerBookmarkSavedMsg(msg JoinServerBookmarkSavedMsg) tea.Cmd {
	// Update existing bookmark
	if msg.Index >= 0 && msg.Index < len(m.prefs.Bookmarks) {
		updatedPreferences := cloneSettings(m.prefs)
		updatedPreferences.Bookmarks[msg.Index].Name = msg.Name
		updatedPreferences.Bookmarks[msg.Index].Addr = msg.Addr
		updatedPreferences.Bookmarks[msg.Index].Login = msg.Login
		updatedPreferences.Bookmarks[msg.Index].Password = msg.Password
		updatedPreferences.Bookmarks[msg.Index].TLS = msg.TLS
		if err := m.persistPreferences(updatedPreferences); err != nil {
			m.logger.Error("Failed to save bookmark", "err", err)
			return preferenceErrorCommand("Failed to save bookmark", err)
		}
		*m.prefs = updatedPreferences
	}
	m.bookmarkScreen = NewBookmarkScreen(m.prefs.Bookmarks, m)
	m.PopScreen()
	return nil
}

func (m *Model) handleJoinServerBookmarkCreatedMsg(msg JoinServerBookmarkCreatedMsg) tea.Cmd {
	updatedPreferences := cloneSettings(m.prefs)
	updatedPreferences.AddBookmark(msg.Name, msg.Addr, msg.Login, msg.Password, msg.TLS)
	if err := m.persistPreferences(updatedPreferences); err != nil {
		m.logger.Error("Failed to create bookmark", "err", err)
		return preferenceErrorCommand("Failed to create bookmark", err)
	}
	*m.prefs = updatedPreferences
	m.bookmarkScreen = NewBookmarkScreen(m.prefs.Bookmarks, m)
	m.PopScreen()
	return nil
}

func (m *Model) handleJoinServerCancelledMsg(msg JoinServerCancelledMsg) {
	// Return to the page we came from
	if msg.BackPage != ScreenHome {
		// Refresh bookmark screen if returning there
		if msg.BackPage == ScreenBookmarks {
			m.bookmarkScreen = NewBookmarkScreen(m.prefs.Bookmarks, m)
		}
		m.NavigateTo(msg.BackPage)
	} else {
		m.NavigateTo(ScreenHome)
	}
}

func (m *Model) handleBookmarkDeletedMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	bookmarkMsg := msg.(BookmarkDeletedMsg)
	bm := bookmarkMsg.Bookmark
	updatedPreferences := cloneSettings(m.prefs)

	// Remove the bookmark at the index the screen reported, falling back to a
	// search if that slot no longer holds it.
	index := bookmarkMsg.Index
	if index < 0 || index >= len(updatedPreferences.Bookmarks) || updatedPreferences.Bookmarks[index] != bm {
		index = -1
		for i, b := range updatedPreferences.Bookmarks {
			if b == bm {
				index = i
				break
			}
		}
	}
	if index < 0 {
		m.bookmarkScreen = NewBookmarkScreen(m.prefs.Bookmarks, m)
		return m, nil
	}
	updatedPreferences.Bookmarks = append(updatedPreferences.Bookmarks[:index], updatedPreferences.Bookmarks[index+1:]...)
	if err := m.persistPreferences(updatedPreferences); err != nil {
		m.logger.Error("Failed to delete bookmark", "err", err)
		// The screen already removed the row; show the saved list again.
		m.bookmarkScreen = NewBookmarkScreen(m.prefs.Bookmarks, m)
		return m, preferenceErrorCommand("Failed to delete bookmark", err)
	}
	*m.prefs = updatedPreferences

	return m, nil
}

func cloneSettings(settings *Settings) Settings {
	cloned := *settings
	cloned.Bookmarks = append([]Bookmark(nil), settings.Bookmarks...)
	return cloned
}

func preferenceErrorCommand(action string, err error) tea.Cmd {
	return func() tea.Msg {
		return errorMsg{text: fmt.Sprintf("%s: %v", action, err)}
	}
}

// HomeScreen message handlers

func (m *Model) handleHomeJoinServerMsg() tea.Cmd {
	var cmd tea.Cmd
	m.joinServerScreen, cmd = NewJoinServerScreen(m)
	m.PushScreen(ScreenJoinServer)
	return cmd
}

func (m *Model) handleHomeBookmarksMsg() {
	m.bookmarkScreen = NewBookmarkScreen(m.prefs.Bookmarks, m)
	m.PushScreen(ScreenBookmarks)
}

func (m *Model) handleHomeTrackerMsg() tea.Cmd {
	m.logger.Info("Browse tracker key pressed")
	var cmd tea.Cmd
	m.loadingScreen, cmd = NewLoadingScreen("Connecting to tracker...", m)
	m.PushScreen(ScreenLoading)
	// Capture the effect rather than reading mutable model state when the
	// asynchronous command eventually runs.
	dialContext := m.resolvedDialContext()
	return tea.Batch(cmd, fetchTrackerListWithDial(m.prefs.Tracker, dialContext))
}

func (m *Model) handleHomeSettingsMsg() tea.Cmd {
	var cmd tea.Cmd
	m.settingsScreen, cmd = NewSettingsScreen(m.prefs, m)
	m.PushScreen(ScreenSettings)
	return cmd
}
