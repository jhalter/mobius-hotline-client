package internal

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

func (m *Model) handleTrackerListMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	if lastScreen(m.screenHistory, ScreenLoading) < 0 {
		return m, nil // the user has gone on to something else
	}
	// The list takes the place of the loading screen, under any dialog.
	list := msg.(trackerListMsg)
	m.trackerScreen = NewTrackerScreen(list.servers, m)
	m.screenHistory = slices.DeleteFunc(m.screenHistory, func(s Screen) bool { return s == ScreenTracker })
	m.screenHistory[lastScreen(m.screenHistory, ScreenLoading)] = ScreenTracker
	return m, m.reportTrackerFailures(list.failures)
}

// trackerServer is a tracker's server as a bookmark: over TLS if it takes
// it, and as a guest.
func trackerServer(srv hotline.ServerRecord) Bookmark {
	server := Bookmark{Name: hotlineText([]byte(srv.Name)), Addr: srv.Addr(), Login: hotline.GuestAccount}
	if srv.TLSPort != 0 {
		server.Addr = net.JoinHostPort(srv.IP.String(), fmt.Sprintf("%d", srv.TLSPort))
		server.TLS = true
	}
	return server
}

func (m *Model) handleTrackerServerSelectedMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.connectTo(trackerServer(msg.(TrackerServerSelectedMsg).Server))
}

func (m *Model) handleTrackerServerOpenMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.openJoinForm(trackerServer(msg.(TrackerServerOpenMsg).Server))
}

// connectTo connects to a server from a list, which the user is back on if
// that fails.
func (m *Model) connectTo(server Bookmark) tea.Cmd {
	return m.handleJoinServerConnectMsg(JoinServerConnectMsg{
		Name:     server.Name,
		Addr:     server.Addr,
		Login:    server.Login,
		Password: server.Password,
		TLS:      server.TLS,
		UTF8:     server.UTF8,
	})
}

// keepJoinForm goes back to the join or bookmark form if one is open further
// back with changes in it, rather than have another take its place.
func (m *Model) keepJoinForm() (cmd tea.Cmd, kept bool) {
	if !slices.Contains(m.screenHistory, ScreenJoinServer) || !m.joinServerScreen.changed() {
		return nil, false
	}
	m.openGlobalScreen(ScreenJoinServer)
	return m.pushToast(toastInfo, "Finish or close this form first"), true
}

// openJoinForm opens the join form filled in with a server.
func (m *Model) openJoinForm(server Bookmark) tea.Cmd {
	if cmd, kept := m.keepJoinForm(); kept {
		return cmd
	}
	var cmd tea.Cmd
	m.joinServerScreen, cmd = NewJoinServerScreenForConnect(server, m)
	m.openGlobalScreen(ScreenJoinServer)
	return cmd
}

func (m *Model) handleTrackerCancelledMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}

func (m *Model) handleSettingsSavedMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	settingsMsg := msg.(SettingsSavedMsg)
	if m.preferencesSavePending() {
		return m, nil
	}
	old := cloneSettings(m.prefs)

	return m, m.savePreferencesThen(preferencesSaveRequest{
		failure: "Failed to save preferences",
		apply: func(settings Settings) (Settings, bool) {
			settings.Username = settingsMsg.Username
			settings.IconID = settingsMsg.IconID
			settings.Trackers = settingsMsg.Trackers
			settings.DownloadDir = settingsMsg.DownloadDir
			settings.EnableBell = settingsMsg.EnableBell
			settings.EnableSounds = settingsMsg.EnableSounds
			settings.DisableMouse = settingsMsg.DisableMouse
			settings.DisableUpdateCheck = settingsMsg.DisableUpdateCheck
			settings.RefusePrivateChat = settingsMsg.RefusePrivateChat
			settings.AutoReconnect = settingsMsg.AutoReconnect
			if settingsMsg.Theme != "" {
				settings.Theme = settingsMsg.Theme
			}
			return settings, true
		},
		onSaved: func() tea.Cmd {
			// Update the active download directory; a blank setting means the default.
			m.downloadDir = resolveDownloadDir(m.prefs.DownloadDir, m.defaultDownloadDir)

			// Update sound player enabled state
			if m.soundPlayer != nil {
				m.soundPlayer.SetEnabled(m.prefs.EnableSounds)
			}

			var themeCmd tea.Cmd
			if m.prefs.Theme != "" && !strings.EqualFold(m.prefs.Theme, style.CurrentTheme.Name) {
				themeCmd = m.applyTheme(m.prefs.Theme)
			}

			infoCmd := m.sendChangedUserInfo(old)
			if !m.prefs.AutoReconnect {
				m.stopWaitingToReconnect()
			}

			if m.CurrentScreen() == ScreenSettings {
				m.PopScreen()
			}
			return tea.Batch(themeCmd, infoCmd, m.pushToast(toastSuccess, "Settings saved"))
		},
	})
}

// sendChangedUserInfo tells the servers we are on about a change to our name,
// icon or private chat preference since the old settings. New ones learn of it
// at login.
func (m *Model) sendChangedUserInfo(old Settings) tea.Cmd {
	iconChanged := m.prefs.IconID != old.IconID
	// Everyone on the server sees the name, so a blank one isn't sent.
	nameChanged := m.prefs.Username != old.Username && strings.TrimSpace(m.prefs.Username) != ""
	if !nameChanged && !iconChanged && m.prefs.RefusePrivateChat == old.RefusePrivateChat {
		return nil
	}
	var cmds []tea.Cmd
	for _, session := range m.sessions {
		if session.serverScreen == nil {
			continue
		}
		if nameChanged {
			session.loginName = m.prefs.Username
		}
		if iconChanged {
			session.loginIcon = m.prefs.IconBytes()
		}
		cmds = append(cmds, m.sendUserOptions(session))
	}
	return tea.Batch(cmds...)
}

func (m *Model) handleSettingsCancelledMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}

func (m *Model) handleBookmarkSelectedMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.connectTo(msg.(BookmarkSelectedMsg).Bookmark)
}

func (m *Model) handleBookmarkOpenMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.openJoinForm(msg.(BookmarkOpenMsg).Bookmark)
}

func (m *Model) handleBookmarkEditMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	bookmarkMsg := msg.(BookmarkEditMsg)
	bm := bookmarkMsg.Bookmark

	if cmd, kept := m.keepJoinForm(); kept {
		return m, cmd
	}

	// Create join server screen for editing bookmark
	var cmd tea.Cmd
	m.joinServerScreen, cmd = NewJoinServerScreenForEdit(bm, bookmarkMsg.Index, m)
	m.openGlobalScreen(ScreenJoinServer)

	return m, cmd
}

func (m *Model) handleBookmarkCreateMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	if cmd, kept := m.keepJoinForm(); kept {
		return m, cmd
	}

	// Create join server screen for creating new bookmark
	var cmd tea.Cmd
	m.joinServerScreen, cmd = NewJoinServerScreenForCreate(m)
	m.openGlobalScreen(ScreenJoinServer)

	return m, cmd
}

func (m *Model) handleBookmarkCancelledMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}

// JoinServerScreen message handlers

func (m *Model) handleJoinServerConnectMsg(msg JoinServerConnectMsg) tea.Cmd {
	if len(m.sessions) >= MaxSessions {
		return m.showOrDeferGlobalModal(ModalTypeError, "Connection Error", maxSessionsError().Error(), []string{"OK"})
	}

	// Save bookmark if requested, connecting once it is saved
	if msg.Save {
		if m.preferencesSavePending() {
			return nil
		}
		connectMsg := msg
		connectMsg.Save = false
		return m.savePreferencesThen(preferencesSaveRequest{
			failure: "Failed to save bookmark",
			apply: func(settings Settings) (Settings, bool) {
				settings.saveBookmark(Bookmark{Name: msg.Name, Addr: msg.Addr, Login: msg.Login, Password: msg.Password, TLS: msg.TLS, UTF8: msg.UTF8})
				return settings, true
			},
			onSaved: func() tea.Cmd {
				if m.bookmarkScreen != nil {
					// The user may go back to the list.
					selected := m.bookmarkScreen.list.GlobalIndex()
					m.bookmarkScreen = NewBookmarkScreen(m.prefs.Bookmarks, m)
					m.bookmarkScreen.list.Select(selected)
				}
				if m.CurrentScreen() != ScreenJoinServer {
					return nil
				}
				return m.handleJoinServerConnectMsg(connectMsg)
			},
		})
	}

	displayName := msg.Name
	if displayName == "" {
		displayName = msg.Addr
	}
	request := serverConnectionRequest{
		searchServers: m.prefs.FileSearchServers,
		displayName:   displayName,
		addr:          msg.Addr,
		login:         msg.Login,
		password:      msg.Password,
		useTLS:        msg.TLS,
		encoding:      textEncoding(msg.UTF8),
		username:      m.prefs.Username,
		icon:          append([]byte(nil), m.prefs.IconBytes()...),
	}

	// Show loading screen while connecting
	attemptID, ctx := m.startConnectAttempt()
	loadingScreen, spinnerCmd := NewConnectingScreen(displayName, request.username, request.useTLS, m)
	loadingCmd := m.showConnectAttemptScreen(attemptID, loadingScreen, spinnerCmd)

	request.reached = func() { m.send(serverReachedMsg{attemptID: attemptID}) }

	// Connect to server asynchronously
	dial := m.resolvedDialContext()
	connectCmd := func() tea.Msg {
		result := m.connectServer(ctx, request, dial)
		result.attemptID = attemptID
		return result
	}

	return tea.Batch(loadingCmd, connectCmd)
}

// handleServerReachedMsg checks off the first step of the attempt's
// connecting screen.
func (m *Model) handleServerReachedMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	reached := msg.(serverReachedMsg)
	if m.connectAttempts[reached.attemptID] != nil && m.loadingScreen != nil && m.loadingScreen.attemptID == reached.attemptID {
		m.loadingScreen.CompleteStep()
	}
	return m, nil
}

func maxSessionsError() error {
	return fmt.Errorf("maximum of %d server connections reached", MaxSessions)
}

func (m *Model) handleServerConnectionAttemptMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	attemptMsg := msg.(serverConnectionAttemptMsg)
	attempt := m.connectAttempts[attemptMsg.attemptID]
	if attempt == nil {
		// The user cancelled the attempt, or it timed out. Close a connection
		// that completed anyway rather than pulling the user into it.
		if session := attemptMsg.session; session != nil {
			return m, func() tea.Msg {
				session.Disconnect()
				return nil
			}
		}
		return m, nil
	}
	if attempt.replaces != "" {
		return m, m.finishReconnect(attemptMsg, attempt)
	}
	if attemptMsg.err == nil && attemptMsg.session != nil && len(m.sessions) >= MaxSessions {
		// Other connections completed while this one was in flight.
		session := attemptMsg.session
		m.endConnectAttempt(attemptMsg.attemptID)
		if !attempt.background {
			m.retireConnectionLoadingScreen()
		}
		m.rejoinQueue = nil
		return m, tea.Batch(
			func() tea.Msg {
				session.Disconnect()
				return nil
			},
			m.showOrDeferGlobalModal(ModalTypeError, "Connection Error", maxSessionsError().Error(), []string{"OK"}),
		)
	}
	if attemptMsg.err != nil || attemptMsg.session == nil {
		m.endConnectAttempt(attemptMsg.attemptID)
		title, errorText := "Connection Error", "Connection completed without a session"
		if attemptMsg.err != nil {
			var failure *serverConnectError
			if errors.As(attemptMsg.err, &failure) {
				title = failure.title
			}
			errorText = attemptMsg.err.Error()
			m.logger.Error("Server connection failed", "text", errorText, "err", errors.Unwrap(attemptMsg.err))
		}
		if !attempt.background {
			// The loading screen may be immediately visible or underneath
			// another modal that arrived while the connection attempt was in
			// flight. Retire exactly one loading frame before showing or
			// queueing the failure.
			m.retireConnectionLoadingScreen()
		}
		return m, m.showOrDeferGlobalModal(ModalTypeError, title, errorText, []string{"OK"})
	}

	// Commands only construct logged-in sessions. The update loop owns adding
	// the session and selecting it.
	m.endConnectAttempt(attemptMsg.attemptID)
	m.sessions = append(m.sessions, attemptMsg.session)
	// A background attempt joins in a tab of its own, unless there is no
	// other session to show.
	attemptMsg.session.background = attempt.background
	if before := m.activeSession(); !attempt.background || before == nil {
		if before != nil && len(before.privateMessages)+len(before.chatInvites) > 0 {
			before.hasUnreadActivity, before.calledFor = true, true // they waited for the connection
		}
		m.activeSessionIndex = len(m.sessions) - 1
	}

	// The login reply is applied before the read loop starts, so the session
	// is connected before anything the server sent after the reply, such as
	// the agreement, is handled.
	return m, tea.Batch(
		m.loginAccepted(attemptMsg.session, attemptMsg.session.hlClient.LoginReply()),
		m.waitForSessionDisconnect(
			attemptMsg.session.ID,
			attemptMsg.session.hlClient,
			attemptMsg.session.connectionCtx,
		),
		waitForAgreement(attemptMsg.session),
		scheduleKeepaliveCheck(attemptMsg.session.ID),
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
	if m.preferencesSavePending() {
		return nil
	}
	edited := Bookmark{Name: msg.Name, Addr: msg.Addr, Login: msg.Login, Password: msg.Password, TLS: msg.TLS, UTF8: msg.UTF8}
	index, form := -1, m.joinServerScreen
	return m.savePreferencesThen(preferencesSaveRequest{
		failure: "Failed to save bookmark",
		apply: func(settings Settings) (Settings, bool) {
			// The list may have changed since the form opened. If the bookmark
			// is gone, saving it brings it back.
			index = settings.findBookmark(msg.Index, msg.Original)
			if index < 0 {
				index = len(settings.Bookmarks)
				settings.Bookmarks = append(settings.Bookmarks, edited)
			} else {
				settings.Bookmarks[index] = edited
			}
			return settings, true
		},
		onSaved: func() tea.Cmd { return m.closeBookmarkForm(form, index) },
	})
}

func (m *Model) handleJoinServerBookmarkCreatedMsg(msg JoinServerBookmarkCreatedMsg) tea.Cmd {
	if m.preferencesSavePending() {
		return nil
	}
	form := m.joinServerScreen
	return m.savePreferencesThen(preferencesSaveRequest{
		failure: "Failed to create bookmark",
		apply: func(settings Settings) (Settings, bool) {
			settings.AddBookmark(Bookmark(msg))
			return settings, true
		},
		onSaved: func() tea.Cmd { return m.closeBookmarkForm(form, len(m.prefs.Bookmarks)-1) },
	})
}

// closeBookmarkForm returns from the bookmark form to a refreshed bookmark
// list, on the bookmark at index, once the bookmark is saved. The form closes
// even if something else, such as the quick menu, has opened over it since.
func (m *Model) closeBookmarkForm(form *JoinServerScreen, index int) tea.Cmd {
	m.bookmarkScreen = NewBookmarkScreen(m.prefs.Bookmarks, m)
	m.bookmarkScreen.list.Select(index)
	if m.joinServerScreen == form {
		m.screenHistory = slices.DeleteFunc(m.screenHistory, func(s Screen) bool { return s == ScreenJoinServer })
		if len(m.screenHistory) == 0 {
			m.screenHistory = []Screen{ScreenHome}
		}
	}
	return nil
}

// handleBookmarkDeleteRequestedMsg asks before deleting a bookmark.
func (m *Model) handleBookmarkDeleteRequestedMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	request := msg.(BookmarkDeleteRequestedMsg)
	return m, m.confirm(ModalTypeConfirm, "Delete the bookmark "+serverName(request.Bookmark)+"?", "",
		[]string{"Cancel", "Delete"}, func() tea.Cmd {
			row := m.bookmarkScreen.deleteBookmark(request.Index)
			_, save := m.handleBookmarkDeletedMsg(BookmarkDeletedMsg(request))
			return tea.Batch(row, save)
		})
}

func (m *Model) handleBookmarkDeletedMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	bookmarkMsg := msg.(BookmarkDeletedMsg)
	bm := bookmarkMsg.Bookmark

	// Deletes queue rather than being ignored while a save is pending: the
	// bookmark screen has already removed the row.
	return m, m.savePreferencesThen(preferencesSaveRequest{
		failure: "Failed to delete bookmark",
		apply: func(settings Settings) (Settings, bool) {
			index := settings.findBookmark(bookmarkMsg.Index, bm)
			if index < 0 {
				return settings, false
			}
			settings.Bookmarks = append(settings.Bookmarks[:index], settings.Bookmarks[index+1:]...)
			return settings, true
		},
		// The screen already removed the row; show the saved list again.
		onUnsaved: func() tea.Cmd {
			m.bookmarkScreen = NewBookmarkScreen(m.prefs.Bookmarks, m)
			return nil
		},
	})
}

// findBookmark returns the index of a bookmark last seen at index, or -1. It
// may have moved.
func (s *Settings) findBookmark(index int, bookmark Bookmark) int {
	if index >= 0 && index < len(s.Bookmarks) && s.Bookmarks[index] == bookmark {
		return index
	}
	return slices.Index(s.Bookmarks, bookmark)
}

func cloneSettings(settings *Settings) Settings {
	cloned := *settings
	cloned.Bookmarks = append([]Bookmark(nil), settings.Bookmarks...)
	cloned.LastServers = append([]Bookmark(nil), settings.LastServers...)
	return cloned
}

func preferenceErrorCommand(action string, err error) tea.Cmd {
	return func() tea.Msg {
		return errorMsg{text: fmt.Sprintf("%s: %v", action, err)}
	}
}

// HomeScreen message handlers

func (m *Model) handleHomeJoinServerMsg() tea.Cmd {
	if cmd, kept := m.keepJoinForm(); kept {
		return cmd
	}
	var cmd tea.Cmd
	m.joinServerScreen, cmd = NewJoinServerScreen(m)
	m.openGlobalScreen(ScreenJoinServer)
	return cmd
}

func (m *Model) handleHomeBookmarksMsg() {
	m.bookmarkScreen = NewBookmarkScreen(m.prefs.Bookmarks, m)
	m.openGlobalScreen(ScreenBookmarks)
}

func (m *Model) handleHomeTrackerMsg() tea.Cmd {
	m.logger.Info("Browse tracker key pressed")
	attemptID, ctx := m.startConnectAttempt()
	message := "Connecting to tracker..."
	if len(m.prefs.Trackers) > 1 {
		message = "Connecting to trackers..."
	}
	loadingCmd := m.showConnectAttemptLoading(attemptID, message)
	// Capture the effect rather than reading mutable model state when the
	// asynchronous command eventually runs.
	dialContext := m.resolvedDialContext()
	return tea.Batch(loadingCmd, fetchTrackersForAttempt(ctx, attemptID, slices.Clone(m.prefs.Trackers), dialContext))
}

func (m *Model) handleHomeSettingsMsg() tea.Cmd {
	if slices.Contains(m.screenHistory, ScreenSettings) {
		m.openGlobalScreen(ScreenSettings) // perhaps with changes not saved yet
		return nil
	}
	var cmd tea.Cmd
	m.settingsScreen, cmd = NewSettingsScreen(m.prefs, m)
	m.openGlobalScreen(ScreenSettings)
	return cmd
}
