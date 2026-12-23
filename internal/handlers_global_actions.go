package internal

import (
	"fmt"
	"reflect"

	tea "charm.land/bubbletea/v2"
)

func (m *Model) registerGlobalScreenActionHandlers() {
	m.registerScreenActionHandler(ScreenHome, HomeJoinServerMsg{}, m.handleHomeJoinServerAction)
	m.registerScreenActionHandler(ScreenHome, HomeBookmarksMsg{}, m.handleHomeBookmarksAction)
	m.registerScreenActionHandler(ScreenHome, HomeTrackerMsg{}, m.handleHomeTrackerAction)
	m.registerScreenActionHandler(ScreenHome, HomeSettingsMsg{}, m.handleHomeSettingsAction)
	m.registerScreenActionHandler(ScreenHome, HomeQuitMsg{}, m.handleHomeQuitAction)
	m.registerScreenActionHandler(ScreenHome, HomeRejoinMsg{}, m.handleHomeRejoinAction)
	m.registerScreenActionHandler(ScreenHome, HomeRefreshBannerMsg{}, m.handleHomeRefreshBannerAction)

	m.registerScreenActionHandler(ScreenBookmarks, BookmarkSelectedMsg{}, m.handleBookmarkSelectedMsg)
	m.registerScreenActionHandler(ScreenBookmarks, BookmarkOpenMsg{}, m.handleBookmarkOpenMsg)
	m.registerScreenActionHandler(ScreenBookmarks, BookmarkEditMsg{}, m.handleBookmarkEditMsg)
	m.registerScreenActionHandler(ScreenBookmarks, BookmarkCreateMsg{}, m.handleBookmarkCreateMsg)
	m.registerScreenActionHandler(ScreenBookmarks, BookmarkCancelledMsg{}, m.handleBookmarkCancelledMsg)
	m.registerScreenActionHandler(ScreenBookmarks, BookmarkDeleteRequestedMsg{}, m.handleBookmarkDeleteRequestedMsg)
	m.registerScreenActionHandler(ScreenBookmarks, BookmarkDeletedMsg{}, m.handleBookmarkDeletedMsg)

	m.registerScreenActionHandler(ScreenTracker, TrackerServerSelectedMsg{}, m.handleTrackerServerSelectedMsg)
	m.registerScreenActionHandler(ScreenTracker, TrackerServerOpenMsg{}, m.handleTrackerServerOpenMsg)
	m.registerScreenActionHandler(ScreenTracker, TrackerCancelledMsg{}, m.handleTrackerCancelledMsg)

	m.registerScreenActionHandler(ScreenJoinServer, JoinServerConnectMsg{}, m.handleJoinServerConnectAction)
	m.registerScreenActionHandler(ScreenJoinServer, JoinServerBookmarkSavedMsg{}, m.handleJoinServerBookmarkSavedAction)
	m.registerScreenActionHandler(ScreenJoinServer, JoinServerBookmarkCreatedMsg{}, m.handleJoinServerBookmarkCreatedAction)
	m.registerScreenActionHandler(ScreenJoinServer, JoinServerCancelledMsg{}, m.handleJoinServerCancelledAction)

	m.registerScreenActionHandler(ScreenFilePicker, FilePickerFileSelectedMsg{}, m.handleFilePickerFileSelectedAction)
	m.registerScreenActionHandler(ScreenFilePicker, FilePickerCancelledMsg{}, m.handleFilePickerCancelledAction)

	m.registerScreenActionHandler(ScreenQuickMenu, QuickMenuJoinServerMsg{}, m.handleQuickMenuJoinServerAction)
	m.registerScreenActionHandler(ScreenQuickMenu, QuickMenuBookmarksMsg{}, m.handleQuickMenuBookmarksAction)
	m.registerScreenActionHandler(ScreenQuickMenu, QuickMenuTrackerMsg{}, m.handleQuickMenuTrackerAction)
	m.registerScreenActionHandler(ScreenQuickMenu, QuickMenuSettingsMsg{}, m.handleQuickMenuSettingsAction)
	m.registerScreenActionHandler(ScreenQuickMenu, QuickMenuTransfersMsg{}, m.handleQuickMenuTransfersAction)
	m.registerScreenActionHandler(ScreenQuickMenu, QuickMenuLogsMsg{}, m.handleQuickMenuLogsAction)
	m.registerScreenActionHandler(ScreenQuickMenu, QuickMenuCancelledMsg{}, m.handleQuickMenuCancelledAction)

	m.registerScreenActionHandler(ScreenLogs, LogsCancelledMsg{}, m.handleLogsCancelledAction)
}

func (m *Model) registerScreenActionHandler(screen Screen, msg tea.Msg, handler msgHandler) {
	if m.screenActionOwners == nil {
		m.screenActionOwners = make(map[reflect.Type]Screen)
	}
	m.screenActionOwners[reflect.TypeOf(msg)] = screen
	m.registerHandler(msg, func(msg tea.Msg) (tea.Model, tea.Cmd) {
		if !m.screenActionIsCurrent(screen) {
			return m, nil
		}
		if session := m.activeSession(); session != nil && session.offline && isServerScreen(screen) {
			if cmd, refused := m.refuseOffline(session, msg); refused {
				return m, cmd
			}
		}
		return handler(msg)
	})
}

func (m *Model) screenActionIsCurrent(screen Screen) bool {
	if !isServerScreen(screen) {
		return m.CurrentScreen() == screen
	}
	if !isServerScreen(m.CurrentScreen()) {
		return false
	}
	session := m.activeSession()
	return session != nil && session.CurrentScreen() == screen
}

func (m *Model) handleHomeJoinServerAction(tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleHomeJoinServerMsg()
}

func (m *Model) handleHomeBookmarksAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.handleHomeBookmarksMsg()
	return m, nil
}

func (m *Model) handleHomeTrackerAction(tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleHomeTrackerMsg()
}

func (m *Model) handleHomeSettingsAction(tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleHomeSettingsMsg()
}

func (m *Model) handleHomeQuitAction(tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.askToQuit()
}

// bannerRefreshTries bounds how often ctrl+r draws again to avoid showing
// the banner that is already up.
const bannerRefreshTries = 8

func (m *Model) handleHomeRefreshBannerAction(tea.Msg) (tea.Model, tea.Cmd) {
	banner, err := m.nextBanner()
	for range bannerRefreshTries - 1 {
		if err != nil || banner != m.welcomeBanner {
			break
		}
		banner, err = m.nextBanner()
	}
	if err != nil {
		return m, func() tea.Msg {
			return errorMsg{text: fmt.Sprintf("Failed to refresh banner: %v", err)}
		}
	}
	if m.homeScreen != nil {
		m.homeScreen.welcomeBanner = banner
	}
	m.welcomeBanner = banner
	return m, nil
}

func (m *Model) handleJoinServerConnectAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleJoinServerConnectMsg(msg.(JoinServerConnectMsg))
}

func (m *Model) handleJoinServerBookmarkSavedAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleJoinServerBookmarkSavedMsg(msg.(JoinServerBookmarkSavedMsg))
}

func (m *Model) handleJoinServerBookmarkCreatedAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleJoinServerBookmarkCreatedMsg(msg.(JoinServerBookmarkCreatedMsg))
}

func (m *Model) handleJoinServerCancelledAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}

func (m *Model) handleFilePickerFileSelectedAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleFilePickerFileSelectedMsg(msg.(FilePickerFileSelectedMsg))
}

func (m *Model) handleFilePickerCancelledAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.handleFilePickerCancelledMsg()
	return m, nil
}

func (m *Model) handleQuickMenuJoinServerAction(tea.Msg) (tea.Model, tea.Cmd) {
	if m.PopScreen() == ScreenJoinServer && m.joinServerScreen.mode == JoinServerModeConnect {
		return m, nil // already there, perhaps with a server typed in
	}
	return m, m.handleHomeJoinServerMsg()
}

func (m *Model) handleQuickMenuBookmarksAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	m.handleHomeBookmarksMsg()
	return m, nil
}

func (m *Model) handleQuickMenuTrackerAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, m.handleHomeTrackerMsg()
}

func (m *Model) handleQuickMenuSettingsAction(tea.Msg) (tea.Model, tea.Cmd) {
	if m.PopScreen() == ScreenSettings {
		return m, nil // already there, perhaps with changes not saved yet
	}
	return m, m.handleHomeSettingsMsg()
}

func (m *Model) handleQuickMenuTransfersAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	m.tasksScreen = NewTasksScreen(m)
	m.openGlobalScreen(ScreenTasks)
	return m, nil
}

func (m *Model) handleQuickMenuLogsAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	m.logsScreen = NewLogsScreen(m.debugBuffer, m)
	m.openGlobalScreen(ScreenLogs)
	return m, nil
}

func (m *Model) handleQuickMenuCancelledAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}

func (m *Model) handleLogsCancelledAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}
