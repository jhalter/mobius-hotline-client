package internal

import (
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"

	"charm.land/bubbles/v2/progress"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/google/uuid"
	"github.com/jhalter/mobius-hotline-client/internal/style"
	"github.com/jhalter/mobius/hotline"
)

type msgHandler = func(msg tea.Msg) (tea.Model, tea.Cmd)

// registerHandler registers a message handler for the given message type.
// The msgType parameter should be a zero-value instance of the message type.
func (m *Model) registerHandler(msgType tea.Msg, handler msgHandler) {
	t := reflect.TypeOf(msgType)
	m.msgHandlers[t] = handler
}

func (m *Model) handleWindowResize(msg tea.Msg) (tea.Model, tea.Cmd) {
	windowMsg := msg.(tea.WindowSizeMsg)
	m.width = windowMsg.Width
	m.height = windowMsg.Height
	m.resizeAllScreens(windowMsg.Width, windowMsg.Height)
	return m, nil
}

func (m *Model) resizeAllScreens(w, h int) {
	// Resize global/pre-connection screens
	if m.homeScreen != nil {
		m.homeScreen.SetSize(w, h)
	}
	if m.joinServerScreen != nil {
		m.joinServerScreen.SetSize(w, h)
	}
	if m.bookmarkScreen != nil {
		m.bookmarkScreen.SetSize(w, h)
	}
	if m.trackerScreen != nil {
		m.trackerScreen.SetSize(w, h)
	}
	if m.settingsScreen != nil {
		m.settingsScreen.SetSize(w, h)
	}
	if m.tasksScreen != nil {
		m.tasksScreen.SetSize(w, h)
	}
	if m.logsScreen != nil {
		m.logsScreen.SetSize(w, h)
	}
	if m.filePickerScreen != nil {
		m.filePickerScreen.SetSize(w, h)
	}
	if m.modalScreen != nil {
		m.modalScreen.SetSize(w, h)
	}
	if m.loadingScreen != nil {
		m.loadingScreen.SetSize(w, h)
	}
	if m.quickMenuScreen != nil {
		m.quickMenuScreen.SetSize(w, h)
	}

	// Resize all session-specific screens
	for _, session := range m.sessions {
		session.resizeAllScreens(w, h)
	}
}

func (m *Model) handleChatMsgfunc(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}

	chatMessage := msg.(chatMsg)
	if m.soundPlayer != nil {
		m.soundPlayer.PlayAsync(SoundChatMsg)
	}
	if m.prefs.EnableBell {
		fmt.Print("\a")
	}
	m.addChatMessage(session, chatMessage.text)

	return m, nil
}

func (m *Model) handleNewNewsMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.soundPlayer != nil {
		m.soundPlayer.PlayAsync(SoundNewNews)
	}
	return m, nil
}

func (m *Model) addChatMessage(session *ServerSession, text string) {
	var formattedMsg string

	// Check if this is a system message (already styled, starts with <<<)
	if strings.Contains(text, "<<<") {
		// System messages are already styled, use as-is
		formattedMsg = text
	} else {
		// Use regex to extract username (everything up to and including first colon)
		re := regexp.MustCompile(`^[^:]*:`)
		match := re.FindString(text)

		// Apply bold styling to username
		message := strings.TrimPrefix(text, match)
		formattedMsg = style.UsernameStyle.Render(match) + message
	}

	// Add to server screen if it exists
	if session.serverScreen != nil {
		session.serverScreen.AddChatMessage(formattedMsg)
	}
}

// handleSessionMsg applies transaction results to their originating session on
// the Bubble Tea update loop.
func (m *Model) handleSessionMsg(msg SessionMsg) (tea.Model, tea.Cmd) {
	session := m.getSessionByID(msg.SessionID)
	if session == nil {
		return m, nil
	}

	switch sessionUpdate := msg.Msg.(type) {
	case userChangedMsg:
		newUser := sessionUpdate.user
		updated := false
		newUserList := make([]hotline.User, 0, len(session.userList)+1)
		for _, user := range session.userList {
			if user.ID == newUser.ID {
				if user.Name != newUser.Name {
					m.addChatMessage(session, fmt.Sprintf(" <<< %s is now known as %s >>>", user.Name, newUser.Name))
				}
				user = newUser
				updated = true
			}
			newUserList = append(newUserList, user)
		}
		if !updated {
			newUserList = append(newUserList, newUser)
			if m.soundPlayer != nil {
				m.soundPlayer.PlayAsync(SoundUserJoin)
			}
			joinStyle := lipgloss.NewStyle().Bold(true).Foreground(style.CurrentTheme.TextMuted)
			m.addChatMessage(session, joinStyle.Render(fmt.Sprintf(" <<<   %s has joined   >>>", newUser.Name)))
			m.addChatMessage(session, joinStyle.Render(fmt.Sprintf(" <<<   %s    >>>", time.Now().Format("1/2/06 3:04:05 PM"))))
		}
		session.userList = newUserList
		if session.serverScreen != nil {
			session.serverScreen.SetUserList(newUserList)
		}

	case userDeletedMsg:
		newUserList := make([]hotline.User, 0, len(session.userList))
		leavingUsername := ""
		for _, user := range session.userList {
			if user.ID == sessionUpdate.userID {
				leavingUsername = user.Name
				continue
			}
			newUserList = append(newUserList, user)
		}
		if leavingUsername != "" {
			if m.soundPlayer != nil {
				m.soundPlayer.PlayAsync(SoundUserLeave)
			}
			leaveStyle := lipgloss.NewStyle().Bold(true).Foreground(style.CurrentTheme.TextMuted)
			m.addChatMessage(session, leaveStyle.Render(fmt.Sprintf(" <<<   %s has left   >>>", leavingUsername)))
			m.addChatMessage(session, leaveStyle.Render(fmt.Sprintf(" <<<   %s    >>>", time.Now().Format("1/2/06 3:04:05 PM"))))
		}
		session.userList = newUserList
		if session.serverScreen != nil {
			session.serverScreen.SetUserList(newUserList)
		}

	case userAccessMsg:
		session.userAccess = sessionUpdate.access
		m.logger.Debug("Permissions", "bits", fmt.Sprintf("%b", session.userAccess))
		if session.serverScreen != nil {
			session.serverScreen.SetUserAccess(session.userAccess)
		}
		if session.messageBoardScreen != nil {
			session.messageBoardScreen.SetUserAccess(session.userAccess)
		}

	case agreedMsg:
		if session == m.activeSession() {
			m.NavigateTo(ScreenServerUI)
		}
	}

	return m, nil
}

func (m *Model) handleUserListMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}

	userListMessage := msg.(userListMsg)
	session.userList = userListMessage.users

	// Update server screen if it exists
	if session.serverScreen != nil {
		session.serverScreen.SetUserList(userListMessage.users)
	}

	return m, nil
}

func (m *Model) handleMessageBoardMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	messageBoardMessage := msg.(messageBoardMsg)
	session.messageBoardScreen = NewMessageBoardScreen(messageBoardMessage.text, m)
	session.messageBoardScreen.SetUserAccess(session.userAccess)
	m.PushScreen(ScreenMessageBoard)
	return m, nil
}

func (m *Model) handleErrorMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	errorMessage := msg.(errorMsg)
	m.logger.Error("Received error message", "text", errorMessage.text)
	if m.soundPlayer != nil {
		m.soundPlayer.PlayAsync(SoundError)
	}
	// Pop loading screen if it's active, so error modal replaces it properly
	if m.CurrentScreen() == ScreenLoading {
		m.PopScreen()
	}
	m.modalScreen = NewModalScreen(ModalTypeError, "⚠️  Error", errorMessage.text, []string{"Close"}, m)
	m.PushScreen(ScreenModal)
	return m, m.modalScreen.Init()
}

func (m *Model) handleServerMsgMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}

	serverMessage := msg.(serverMsgMsg)
	if m.soundPlayer != nil {
		m.soundPlayer.PlayAsync(SoundServerMsg)
	}

	// Add to private message stack
	pm := PrivateMessage{
		From:   serverMessage.from,
		UserID: serverMessage.userID,
		Text:   serverMessage.text,
		Time:   serverMessage.time,
	}
	session.privateMessages = append(session.privateMessages, pm)

	// Update or create the PM modal
	m.updatePrivateMessageModal()

	// Only push screen if not already showing a PM modal
	if !m.isShowingPrivateMessageModal() {
		m.PushScreen(ScreenModal)
	}

	return m, m.modalScreen.Init()
}

func (m *Model) handleAgreementMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Pop loading screen if it's active
	if m.CurrentScreen() == ScreenLoading {
		m.PopScreen()
	}
	agreementMessage := msg.(agreementMsg)
	m.modalScreen = NewModalScreen(
		ModalTypeAgreement,
		"Server Agreement",
		agreementMessage.text,
		[]string{"Disagree", "Agree"},
		m,
	)
	m.PushScreen(ScreenModal)
	return m, m.modalScreen.Init()
}

func (m *Model) handleServerConnectedMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	serverConnected := msg.(serverConnectedMsg)
	session := m.getSessionByID(serverConnected.sessionID)
	if session == nil {
		return m, nil
	}
	isActive := session == m.activeSession()

	// Pop loading screen if it's active
	if isActive && m.CurrentScreen() == ScreenLoading {
		m.PopScreen()
	}

	session.serverName = session.DisplayName

	// Create and initialize ServerScreen for this session
	session.serverScreen = NewServerScreen(m)
	session.serverScreen.SetServerName(session.DisplayName)
	session.serverScreen.SetSize(m.width, m.height)
	session.serverScreen.SetUserAccess(session.userAccess)
	session.serverScreen.FocusChatInput()

	if isActive {
		m.NavigateTo(ScreenServerUI)
		if m.soundPlayer != nil {
			m.soundPlayer.PlayAsync(SoundLoggedIn)
		}
	}

	// Add initial join message to chat viewport
	joinStyle := lipgloss.NewStyle().Bold(true).Foreground(style.CurrentTheme.TextMuted)
	timestamp := time.Now().Format("1/2/06 3:04:05 PM")
	session.serverScreen.AddChatMessage(joinStyle.Render(fmt.Sprintf(" <<<   %s has joined   >>>", m.prefs.Username)))
	session.serverScreen.AddChatMessage(joinStyle.Render(fmt.Sprintf(" <<<   %s    >>>", timestamp)))

	return m, nil
}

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
		string(srv.Name),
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

	if err := m.persistPreferences(updatedPreferences); err != nil {
		m.logger.Error("Failed to save preferences", "err", err)
		return m, preferenceErrorCommand("Failed to save preferences", err)
	}
	*m.prefs = updatedPreferences

	// Update the active download directory
	m.downloadDir = m.prefs.DownloadDir

	// Update sound player enabled state
	if m.soundPlayer != nil {
		m.soundPlayer.SetEnabled(m.prefs.EnableSounds)
	}

	m.PopScreen()
	return m, nil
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
	if attemptMsg.err != nil {
		// Connection failed - pop loading screen and show error
		if m.CurrentScreen() == ScreenLoading {
			m.PopScreen()
		}
		m.modalScreen = NewModalScreen(ModalTypeError, "Connection Error", attemptMsg.err.Error(), []string{"OK"}, m)
		m.PushScreen(ScreenModal)
		return m, m.modalScreen.Init()
	}
	if attemptMsg.session == nil {
		return m, func() tea.Msg { return errorMsg{text: "Connection completed without a session"} }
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

	// Remove from prefs by finding matching bookmark
	for i, b := range updatedPreferences.Bookmarks {
		if b.Name == bm.Name && b.Addr == bm.Addr {
			updatedPreferences.Bookmarks = append(updatedPreferences.Bookmarks[:i], updatedPreferences.Bookmarks[i+1:]...)
			break
		}
	}
	if err := m.persistPreferences(updatedPreferences); err != nil {
		m.logger.Error("Failed to delete bookmark", "err", err)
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

func (m *Model) handleFilesMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	filesMessage := msg.(filesMsg)

	// Create screen if needed
	if session.filesScreen == nil {
		session.filesScreen = NewFilesScreen(m)
	}

	// Update files in screen
	session.filesScreen.SetFiles(filesMessage.files)

	// Only push if not already in Files screen
	// This preserves the correct screen to return to when closing Files
	if m.CurrentScreen() != ScreenFiles {
		m.PushScreen(ScreenFiles)
	}
	return m, nil
}

func (m *Model) handleNewsCategoriesMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	newsCategoriesMessage := msg.(newsCategoriesMsg)
	if session.newsScreen == nil {
		session.newsScreen = NewNewsScreen(m)
	}
	session.newsScreen.SetCategories(newsCategoriesMessage.categories)
	if m.CurrentScreen() != ScreenNews {
		m.PushScreen(ScreenNews)
	}
	return m, nil
}

func (m *Model) handleNewsArticlesMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	newsArticlesMessage := msg.(newsArticlesMsg)
	if session.newsScreen == nil {
		session.newsScreen = NewNewsScreen(m)
	}
	session.newsScreen.SetArticles(newsArticlesMessage.articles)
	if m.CurrentScreen() != ScreenNews {
		m.PushScreen(ScreenNews)
	}
	return m, nil
}

func (m *Model) handleNewsArticleDataMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	newsArticleData := msg.(newsArticleDataMsg)
	if session.newsScreen != nil {
		// Get pending article ID and path from news screen
		articleID := session.newsScreen.GetPendingArticleID()
		path := session.newsScreen.GetPath()
		session.newsScreen.ClearPendingArticleID()

		// Create and push the article view screen
		session.newsArticleViewScreen = NewNewsArticleViewScreen(
			articleID,
			newsArticleData.article.Title,
			newsArticleData.article.Poster,
			newsArticleData.article.Date,
			newsArticleData.article.Data,
			path,
			m,
		)
		session.newsArticleViewScreen.SetUserAccess(session.userAccess)
		m.PushScreen(ScreenNewsArticleView)
	}
	return m, nil
}

func (m *Model) handleNewsNavigateToCategoryMsg(msg NewsNavigateToCategoryMsg) {
	session := m.activeSession()
	if session == nil {
		return
	}
	pathBytes := encodeNewsPath(msg.Path)
	if err := session.hlClient.Send(hotline.NewTransaction(
		hotline.TranGetNewsArtNameList,
		[2]byte{},
		hotline.NewField(hotline.FieldNewsPath, pathBytes),
	)); err != nil {
		m.logger.Error("Error requesting news articles", "err", err)
	}
}

func (m *Model) handleNewsNavigateToBundleMsg(msg NewsNavigateToBundleMsg) {
	session := m.activeSession()
	if session == nil {
		return
	}
	var fields []hotline.Field
	if len(msg.Path) > 0 {
		pathBytes := encodeNewsPath(msg.Path)
		fields = append(fields, hotline.NewField(hotline.FieldNewsPath, pathBytes))
	}
	if err := session.hlClient.Send(hotline.NewTransaction(hotline.TranGetNewsCatNameList, [2]byte{}, fields...)); err != nil {
		m.logger.Error("Error requesting news categories", "err", err)
	}
}

func (m *Model) handleNewsRequestArticleMsg(msg NewsRequestArticleMsg) {
	session := m.activeSession()
	if session == nil {
		return
	}
	pathBytes := encodeNewsPath(msg.Path)

	articleIDBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(articleIDBytes, msg.ArticleID)

	if err := session.hlClient.Send(hotline.NewTransaction(
		hotline.TranGetNewsArtData,
		[2]byte{},
		hotline.NewField(hotline.FieldNewsPath, pathBytes),
		hotline.NewField(hotline.FieldNewsArtID, articleIDBytes),
	)); err != nil {
		m.logger.Error("Error requesting article data", "err", err)
	}
}

func (m *Model) handleNewsPostArticleMsg(msg NewsPostArticleMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	screen, cmd := NewNewsArticlePostScreen(session.newsScreen.GetPath(), msg.ParentID, msg.Subject, m)
	session.newsArticlePostScreen = screen
	m.PushScreen(ScreenNewsArticlePost)
	return cmd
}

func (m *Model) handleNewsArticleViewReplyMsg(msg NewsArticleViewReplyMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	screen, cmd := NewNewsArticlePostScreen(msg.Path, msg.ArticleID, msg.Subject, m)
	session.newsArticlePostScreen = screen
	m.PushScreen(ScreenNewsArticlePost)
	return cmd
}

func (m *Model) handleNewsCreateBundleMsg() tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	screen, cmd := NewNewsBundleFormScreen(session.newsScreen.GetPath(), m)
	session.newsBundleFormScreen = screen
	m.PushScreen(ScreenNewsBundleForm)
	return cmd
}

func (m *Model) handleNewsCreateCategoryMsg() tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	screen, cmd := NewNewsCategoryFormScreen(session.newsScreen.GetPath(), m)
	session.newsCategoryFormScreen = screen
	m.PushScreen(ScreenNewsCategoryForm)
	return cmd
}

func (m *Model) handleFileInfoMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	fileInfoMessage := msg.(fileInfoMsg)
	// Format file info for display
	var contentBuilder strings.Builder
	labelStyle := lipgloss.NewStyle().Bold(true)

	contentBuilder.WriteString(fmt.Sprintf("%s %s\n\n", labelStyle.Render("File:"), fileInfoMessage.fileName))

	if fileInfoMessage.fileTypeString != "" {
		contentBuilder.WriteString(fmt.Sprintf("%s     %s\n", labelStyle.Render("Type:"), fileInfoMessage.fileTypeString))
	}
	if fileInfoMessage.fileCreatorString != "" {
		contentBuilder.WriteString(fmt.Sprintf("%s  %s\n", labelStyle.Render("Creator:"), fileInfoMessage.fileCreatorString))
	}
	if fileInfoMessage.fileTypeString != "" || fileInfoMessage.fileCreatorString != "" {
		contentBuilder.WriteString("\n")
	}

	contentBuilder.WriteString(fmt.Sprintf("%s  %s\n", labelStyle.Render("Created:"), fileInfoMessage.createDate.Format("Jan 2, 2006 3:04 PM")))
	contentBuilder.WriteString(fmt.Sprintf("%s %s\n\n", labelStyle.Render("Modified:"), fileInfoMessage.modifyDate.Format("Jan 2, 2006 3:04 PM")))

	if fileInfoMessage.hasFileSize {
		sizeKB := float64(fileInfoMessage.fileSize) / 1024.0
		contentBuilder.WriteString(fmt.Sprintf("%s     %.2f KB (%d bytes)\n\n", labelStyle.Render("Size:"), sizeKB, fileInfoMessage.fileSize))
	}

	if fileInfoMessage.comment != "" {
		contentBuilder.WriteString(fmt.Sprintf("%s\n%s\n", labelStyle.Render("Comment:"), fileInfoMessage.comment))
	}

	// Display modal
	m.modalScreen = NewModalScreen(ModalTypeGeneric, "File Information", contentBuilder.String(), []string{"Close"}, m)
	m.PushScreen(ScreenModal)

	return m, m.modalScreen.Init()
}

func (m *Model) handleAccountListMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	accountListMessage := msg.(accountListMsg)

	// If accounts screen is currently visible (or modal on top), just refresh it
	if (m.CurrentScreen() == ScreenAccounts || m.CurrentScreen() == ScreenModal) && session.accountsScreen != nil {
		session.accountsScreen.UpdateAccounts(accountListMessage.accounts)
		return m, nil
	}

	session.accountsScreen = NewAccountsScreen(accountListMessage.accounts, session.userAccess, m)
	m.PushScreen(ScreenAccounts)
	return m, nil
}

func (m *Model) handleTaskProgressMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	taskProgressMessage := msg.(taskProgressMsg)
	task := m.taskManager.Get(taskProgressMessage.taskID)
	if task != nil {
		now := time.Now()

		// Calculate speed if we have previous data
		if !task.LastUpdate.IsZero() {
			duration := now.Sub(task.LastUpdate).Seconds()
			if duration > 0 {
				bytesSinceLast := taskProgressMessage.bytes - task.LastBytes
				task.Speed = float64(bytesSinceLast) / duration
			}
		}

		task.TransferredBytes = taskProgressMessage.bytes
		task.LastBytes = taskProgressMessage.bytes
		task.LastUpdate = now

		// Update or create progress model for active tasks
		if task.Status == TaskActive {
			prog, exists := m.taskProgress[taskProgressMessage.taskID]
			if !exists {
				prog = progress.New(progress.WithDefaultBlend(), progress.WithWidth(20))
				m.taskProgress[taskProgressMessage.taskID] = prog
			}

			percent := 0.0
			if task.TotalBytes > 0 {
				percent = float64(task.TransferredBytes) / float64(task.TotalBytes)
			}
			cmd := prog.SetPercent(percent)
			m.taskProgress[taskProgressMessage.taskID] = prog
			return m, cmd // Return progress animation command
		}
	}
	return m, nil
}

func (m *Model) handleTaskStatusMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	taskStatusMessage := msg.(taskStatusMsg)
	task := m.taskManager.Get(taskStatusMessage.taskID)
	if task != nil {
		task.Status = taskStatusMessage.status
		task.Error = taskStatusMessage.err
		if taskStatusMessage.path != "" {
			task.LocalPath = taskStatusMessage.path
		}
		if taskStatusMessage.status == TaskCompleted || taskStatusMessage.status == TaskFailed {
			task.EndTime = time.Now()
			// Remove progress model when task completes
			delete(m.taskProgress, taskStatusMessage.taskID)
			if taskStatusMessage.status == TaskCompleted && m.soundPlayer != nil {
				m.soundPlayer.PlayAsync(SoundTransferComplete)
			}
		}
	}
	return m, nil
}

func (m *Model) handleTransferRequestResultMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	result := msg.(transferRequestResultMsg)
	if result.err == nil {
		return m, nil
	}

	if session := m.getSessionByID(result.sessionID); session != nil {
		if result.upload {
			delete(session.pendingUploads, result.txID)
		} else {
			delete(session.pendingDownloads, result.txID)
		}
	}
	if task := m.taskManager.Get(result.taskID); task != nil {
		task.Status = TaskFailed
		task.Error = result.err
		task.EndTime = time.Now()
	}

	return m, func() tea.Msg { return errorMsg{text: result.err.Error()} }
}

func (m *Model) handleFileUploadPreparedMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	prepared := msg.(fileUploadPreparedMsg)
	if prepared.err != nil {
		return m, func() tea.Msg { return errorMsg{text: prepared.err.Error()} }
	}

	session := m.getSessionByID(prepared.sessionID)
	if session == nil {
		return m, func() tea.Msg { return errorMsg{text: "Upload session is no longer connected"} }
	}

	task := &Task{
		ID:         uuid.New().String(),
		FileName:   prepared.fileName,
		FilePath:   append([]string(nil), prepared.filePath...),
		Status:     TaskPending,
		TotalBytes: prepared.fileSize,
		StartTime:  time.Now(),
		LocalPath:  prepared.localPath,
	}
	m.taskManager.Add(task)

	sizeBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(sizeBytes, uint32(prepared.fileSize))
	fields := []hotline.Field{
		hotline.NewField(hotline.FieldFileName, []byte(prepared.fileName)),
		hotline.NewField(hotline.FieldTransferSize, sizeBytes),
	}
	if len(prepared.filePath) > 0 {
		pathBytes := hotline.EncodeFilePath(strings.Join(prepared.filePath, "/"))
		fields = append(fields, hotline.NewField(hotline.FieldFilePath, pathBytes))
	}
	t := hotline.NewTransaction(hotline.TranUploadFile, [2]byte{}, fields...)
	session.pendingUploads[t.ID] = task.ID

	client := session.hlClient
	sessionID := session.ID
	taskID := task.ID
	return m, func() tea.Msg {
		err := client.Send(t)
		if err != nil {
			m.logger.Error("Failed to send upload transaction", "err", err)
			err = fmt.Errorf("failed to initiate upload: %w", err)
		}
		return transferRequestResultMsg{
			sessionID: sessionID,
			taskID:    taskID,
			txID:      t.ID,
			upload:    true,
			err:       err,
		}
	}
}

func (m *Model) handleDownloadReplyMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	downloadReply := msg.(downloadReplyMsg)
	taskID := session.pendingDownloads[downloadReply.txID]
	delete(session.pendingDownloads, downloadReply.txID)

	task := m.taskManager.Get(taskID)
	if task != nil {
		task.TotalBytes = int64(downloadReply.transferSize)
		task.Status = TaskActive

		serverAddr := session.hlClient.Connection.RemoteAddr().String()
		downloadDir := m.downloadDir
		taskID := task.ID
		fileName := task.FileName
		return m, func() tea.Msg {
			return m.performFileTransfer(serverAddr, downloadDir, taskID, fileName, downloadReply.refNum, downloadReply.transferSize)
		}
	}
	return m, nil
}

func (m *Model) handleUploadReplyMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	uploadReply := msg.(uploadReplyMsg)
	taskID, ok := session.pendingUploads[uploadReply.txID]
	if !ok {
		return m, nil
	}
	delete(session.pendingUploads, uploadReply.txID)

	task := m.taskManager.Get(taskID)
	if task == nil {
		return m, nil
	}

	task.Status = TaskActive

	serverAddr := session.hlClient.Connection.RemoteAddr().String()
	localPath := task.LocalPath
	return m, func() tea.Msg {
		return m.performFileUpload(serverAddr, taskID, localPath, uploadReply.refNum)
	}
}

// News form screen handlers

func (m *Model) handleNewsArticlePostedMsg(msg NewsArticlePostedMsg) {
	session := m.activeSession()
	if session == nil {
		return
	}
	// Create transaction with all required fields
	pathBytes := encodeNewsPath(msg.Path)

	// Parent article ID: 0 for new post, or stored ID for replies
	parentIDBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(parentIDBytes, msg.ParentID)

	t := hotline.NewTransaction(
		hotline.TranPostNewsArt,
		[2]byte{},
		hotline.NewField(hotline.FieldNewsPath, pathBytes),
		hotline.NewField(hotline.FieldNewsArtID, parentIDBytes),
		hotline.NewField(hotline.FieldNewsArtTitle, []byte(msg.Subject)),
		hotline.NewField(hotline.FieldNewsArtData, []byte(msg.Body)),
	)

	if err := session.hlClient.Send(t); err != nil {
		m.logger.Error("Error posting news article", "err", err)
	}

	m.PopScreen()

	// Refetch the article list to show the new post
	refetchPathBytes := encodeNewsPath(session.newsScreen.GetPath())
	if err := session.hlClient.Send(hotline.NewTransaction(
		hotline.TranGetNewsArtNameList,
		[2]byte{},
		hotline.NewField(hotline.FieldNewsPath, refetchPathBytes),
	)); err != nil {
		m.logger.Error("Error refetching articles", "err", err)
	}
}

func (m *Model) handleNewsBundleCreatedMsg(msg NewsBundleCreatedMsg) {
	session := m.activeSession()
	if session == nil {
		return
	}
	// Create bundle at current location
	pathBytes := encodeNewsPath(msg.Path)

	t := hotline.NewTransaction(
		hotline.TranNewNewsFldr,
		[2]byte{},
		hotline.NewField(hotline.FieldNewsPath, pathBytes),
		hotline.NewField(hotline.FieldFileName, []byte(msg.Name)),
	)

	if err := session.hlClient.Send(t); err != nil {
		m.logger.Error("Error creating news bundle", "err", err)
	}

	m.PopScreen()

	// Refetch current location
	refetchPathBytes := encodeNewsPath(session.newsScreen.GetPath())
	if err := session.hlClient.Send(hotline.NewTransaction(
		hotline.TranGetNewsCatNameList,
		[2]byte{},
		hotline.NewField(hotline.FieldNewsPath, refetchPathBytes),
	)); err != nil {
		m.logger.Error("Error refetching categories", "err", err)
	}
}

func (m *Model) handleNewsCategoryCreatedMsg(msg NewsCategoryCreatedMsg) {
	session := m.activeSession()
	if session == nil {
		return
	}
	// Create category at current location
	pathBytes := encodeNewsPath(msg.Path)

	t := hotline.NewTransaction(
		hotline.TranNewNewsCat,
		[2]byte{},
		hotline.NewField(hotline.FieldNewsPath, pathBytes),
		hotline.NewField(hotline.FieldNewsCatName, []byte(msg.Name)),
	)

	if err := session.hlClient.Send(t); err != nil {
		m.logger.Error("Error creating news category", "err", err)
	}

	m.PopScreen()

	// Refetch current location
	refetchPathBytes := encodeNewsPath(session.newsScreen.GetPath())
	if err := session.hlClient.Send(hotline.NewTransaction(
		hotline.TranGetNewsCatNameList,
		[2]byte{},
		hotline.NewField(hotline.FieldNewsPath, refetchPathBytes),
	)); err != nil {
		m.logger.Error("Error refetching categories", "err", err)
	}
}

func (m *Model) handleLegacyNewsPostedMsg(msg LegacyNewsPostedMsg) {
	session := m.activeSession()
	if session == nil {
		return
	}
	// Create and send the transaction
	t := hotline.NewTransaction(
		hotline.TranOldPostNews,
		[2]byte{},
		hotline.NewField(hotline.FieldData, []byte(msg.Content)),
	)

	if err := session.hlClient.Send(t); err != nil {
		m.logger.Error("Error posting news", "err", err)
	}

	// Refresh the messageboard content
	if err := session.hlClient.Send(hotline.NewTransaction(hotline.TranGetMsgs, [2]byte{})); err != nil {
		m.logger.Error("Error refreshing messageboard", "err", err)
	}

	m.PopScreen()
}

// ServerScreen message handlers

func (m *Model) handleServerDisconnectRequestedMsg() tea.Cmd {
	m.modalScreen = NewModalScreen(ModalTypeDisconnect, "Disconnect from the server?", "", []string{"Cancel", "Exit"}, m)
	m.PushScreen(ScreenModal)
	return m.modalScreen.Init()
}

func (m *Model) handleServerSendChatMsg(msg ServerSendChatMsg) {
	session := m.activeSession()
	if session == nil {
		return
	}
	t := hotline.NewTransaction(hotline.TranChatSend, [2]byte{},
		hotline.NewField(hotline.FieldData, []byte(msg.Text)),
	)
	_ = session.hlClient.Send(t)
}

func (m *Model) handleServerOpenNewsMsg() {
	session := m.activeSession()
	if session == nil {
		return
	}
	// Request threaded news - create fresh screen (handler will initialize when response arrives)
	session.newsScreen = NewNewsScreen(m)
	if err := session.hlClient.Send(hotline.NewTransaction(hotline.TranGetNewsCatNameList, [2]byte{})); err != nil {
		m.logger.Error("Error requesting news categories", "err", err)
	}
}

func (m *Model) handleServerOpenMessageBoardMsg() {
	session := m.activeSession()
	if session == nil {
		return
	}
	// Request messageboard
	if err := session.hlClient.Send(hotline.NewTransaction(hotline.TranGetMsgs, [2]byte{})); err != nil {
		m.logger.Error("Error requesting messageboard", "err", err)
	}
}

func (m *Model) handleServerOpenFilesMsg() {
	session := m.activeSession()
	if session == nil {
		return
	}
	// Create fresh files screen
	session.filesScreen = NewFilesScreen(m)
	// Request file list (handler will push screen when response arrives)
	if err := session.hlClient.Send(hotline.NewTransaction(hotline.TranGetFileNameList, [2]byte{})); err != nil {
		m.logger.Error("Error requesting files", "err", err)
	}
}

func (m *Model) handleServerOpenAccountsMsg() {
	session := m.activeSession()
	if session == nil {
		return
	}
	// Request user accounts list
	if err := session.hlClient.Send(hotline.NewTransaction(hotline.TranListUsers, [2]byte{})); err != nil {
		m.logger.Error("Error requesting account list", "err", err)
	}
}

func (m *Model) handleServerComposeMessageMsg(msg ServerComposeMessageMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Look up target username
	targetName := ""
	for _, u := range session.userList {
		if u.ID == msg.TargetUserID {
			targetName = u.Name
			break
		}
	}

	var cmd tea.Cmd
	session.composeMessageScreen, cmd = NewComposeMessageScreen(
		msg.TargetUserID,
		targetName,
		"", // No quote when composing new message
		m,
	)
	m.PushScreen(ScreenComposeMessage)
	return cmd
}

// ComposeMessageScreen message handlers

func (m *Model) handleComposeMessageSentMsg(msg ComposeMessageSentMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Build transaction fields
	fields := []hotline.Field{
		hotline.NewField(hotline.FieldData, []byte(msg.Text)),
		hotline.NewField(hotline.FieldUserID, msg.TargetID[:]),
	}

	// Add quoted message if replying
	if msg.QuoteText != "" {
		fields = append(fields, hotline.NewField(hotline.FieldQuotingMsg, []byte(msg.QuoteText)))
	}

	t := hotline.NewTransaction(hotline.TranSendInstantMsg, [2]byte{}, fields...)
	if err := session.hlClient.Send(t); err != nil {
		m.logger.Error("Error sending private message", "err", err)
	}

	// Check if there are more pending private messages
	if len(session.privateMessages) > 0 {
		m.updatePrivateMessageModal()
		m.ReplaceScreen(ScreenModal)
		return m.modalScreen.Init()
	}

	m.PopScreen()
	return nil
}

func (m *Model) handleComposeMessageCancelledMsg() tea.Cmd {
	session := m.activeSession()
	// Check if there are more pending private messages
	if session != nil && len(session.privateMessages) > 0 {
		m.updatePrivateMessageModal()
		m.ReplaceScreen(ScreenModal)
		return m.modalScreen.Init()
	}

	m.PopScreen()
	return nil
}

func (m *Model) handleServerOpenTasksMsg() {
	m.tasksScreen = NewTasksScreen(m)
	m.PushScreen(ScreenTasks)
}

// AccountsScreen message handlers

func (m *Model) handleAccountEditRequestMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	editMsg := msg.(AccountEditRequestMsg)
	var cmd tea.Cmd
	session.accountEditScreen, cmd = NewAccountEditScreen(&editMsg.Account, session.userAccess, m)
	m.PushScreen(ScreenAccountEdit)
	return m, cmd
}

func (m *Model) handleAccountNewRequestMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	var cmd tea.Cmd
	session.accountEditScreen, cmd = NewAccountEditScreen(nil, session.userAccess, m)
	m.PushScreen(ScreenAccountEdit)
	return m, cmd
}

func (m *Model) handleAccountEditCancelledMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}

func (m *Model) handleAccountsSaveMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	saveMsg := msg.(AccountsSaveMsg)
	session := m.activeSession()
	if session == nil {
		return m, func() tea.Msg { return errorMsg{text: "No active server connection"} }
	}
	m.PopScreen()
	return m, m.submitAccountChanges(session.hlClient, saveMsg)
}

func (m *Model) handleAccountSaveSuccessMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.modalScreen = NewModalScreen(ModalTypeGeneric, "Account Saved", "", []string{"Close"}, m)
	m.PushScreen(ScreenModal)
	return m, tea.Batch(m.modalScreen.Init(), m.refreshAccountList())
}

func (m *Model) handleAccountsDeleteMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	deleteMsg := msg.(AccountsDeleteMsg)
	session := m.activeSession()
	if session == nil {
		return m, func() tea.Msg { return errorMsg{text: "No active server connection"} }
	}
	m.PopScreen()
	return m, m.deleteAccount(session.hlClient, deleteMsg.Login)
}

func (m *Model) handleAccountDeleteSuccessMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.modalScreen = NewModalScreen(ModalTypeGeneric, "Account Deleted", "", []string{"Close"}, m)
	m.PushScreen(ScreenModal)
	return m, tea.Batch(m.modalScreen.Init(), m.refreshAccountList())
}

func (m *Model) refreshAccountList() tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	client := session.hlClient
	return func() tea.Msg {
		if err := client.Send(hotline.NewTransaction(hotline.TranListUsers, [2]byte{})); err != nil {
			m.logger.Error("Error refreshing account list", "err", err)
			return errorMsg{text: fmt.Sprintf("Error refreshing account list: %v", err)}
		}
		return nil
	}
}

// FilesScreen message handlers

func (m *Model) handleFilesDownloadMsg(msg FilesDownloadMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Pop back to previous screen
	m.PopScreen()

	filePath := append([]string(nil), msg.FilePath...)
	task := &Task{
		ID:        uuid.New().String(),
		FileName:  msg.FileName,
		FilePath:  filePath,
		Status:    TaskPending,
		StartTime: time.Now(),
	}
	m.taskManager.Add(task)

	t := hotline.NewTransaction(
		hotline.TranDownloadFile,
		[2]byte{},
		hotline.NewField(hotline.FieldFileName, []byte(msg.FileName)),
	)
	if len(filePath) > 0 {
		pathStr := strings.Join(filePath, "/")
		t.Fields = append(t.Fields, hotline.NewField(hotline.FieldFilePath, hotline.EncodeFilePath(pathStr)))
	}

	session.pendingDownloads[t.ID] = task.ID
	sessionID := session.ID
	client := session.hlClient
	taskID := task.ID
	return func() tea.Msg {
		err := client.Send(t)
		if err != nil {
			m.logger.Error("Error sending download transaction", "err", err)
			err = fmt.Errorf("failed to initiate download: %w", err)
		}
		return transferRequestResultMsg{
			sessionID: sessionID,
			taskID:    taskID,
			txID:      t.ID,
			err:       err,
		}
	}
}

func (m *Model) handleFilesGetInfoMsg(msg FilesGetInfoMsg) {
	session := m.activeSession()
	if session == nil {
		return
	}
	// Create transaction with file name
	t := hotline.NewTransaction(
		hotline.TranGetFileInfo,
		[2]byte{},
		hotline.NewField(hotline.FieldFileName, []byte(msg.FileName)),
	)

	// Add file path if in subdirectory
	if len(msg.FilePath) > 0 {
		pathStr := strings.Join(msg.FilePath, "/")
		t.Fields = append(t.Fields, hotline.NewField(hotline.FieldFilePath, hotline.EncodeFilePath(pathStr)))
	}

	if err := session.hlClient.Send(t); err != nil {
		m.logger.Error("Error sending file info request", "err", err)
	}
}

func (m *Model) handleFilesUploadMsg() tea.Cmd {
	// Create file picker screen
	m.filePickerScreen = NewFilePickerScreen(m.lastPickerLocation, m)
	m.PushScreen(ScreenFilePicker)
	return m.filePickerScreen.Init()
}

func (m *Model) handleFilesNavigateMsg(msg FilesNavigateMsg) {
	session := m.activeSession()
	if session == nil {
		return
	}
	// Update files screen path
	if session.filesScreen != nil {
		session.filesScreen.SetFilePath(msg.Path)
	}
	// Request new file list for this path
	f := hotline.NewField(hotline.FieldFilePath, hotline.EncodeFilePath(strings.Join(msg.Path, "/")))
	if err := session.hlClient.Send(hotline.NewTransaction(hotline.TranGetFileNameList, [2]byte{}, f)); err != nil {
		m.logger.Error("Error requesting file list", "err", err)
	}
}

// MessageBoardScreen message handlers

func (m *Model) handleMessageBoardPostRequestedMsg() tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	screen, cmd := NewLegacyNewsPostScreen(m)
	session.legacyNewsPostScreen = screen
	m.PushScreen(ScreenLegacyNewsPost)
	return cmd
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
	return tea.Batch(cmd, fetchTrackerList(m.prefs.Tracker))
}

func (m *Model) handleHomeSettingsMsg() tea.Cmd {
	var cmd tea.Cmd
	m.settingsScreen, cmd = NewSettingsScreen(m.prefs, m)
	m.PushScreen(ScreenSettings)
	return cmd
}

// FilePickerScreen message handlers

func (m *Model) handleFilePickerFileSelectedMsg(msg FilePickerFileSelectedMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		m.PopScreen()
		return func() tea.Msg { return errorMsg{text: "No active server connection"} }
	}

	// Remember location for next time
	if m.filePickerScreen != nil {
		m.lastPickerLocation = m.filePickerScreen.GetLastLocation()
	}
	var filePath []string
	if session.filesScreen != nil {
		filePath = append([]string(nil), session.filesScreen.GetFilePath()...)
	}
	sessionID := session.ID
	localPath := msg.Path
	m.PopScreen()

	return func() tea.Msg {
		fileInfo, err := os.Stat(localPath)
		if err != nil {
			return fileUploadPreparedMsg{err: fmt.Errorf("failed to access file: %w", err)}
		}
		if fileInfo.IsDir() {
			return fileUploadPreparedMsg{err: fmt.Errorf("folder uploads not yet supported")}
		}
		return fileUploadPreparedMsg{
			sessionID: sessionID,
			localPath: localPath,
			filePath:  filePath,
			fileName:  filepath.Base(localPath),
			fileSize:  fileInfo.Size(),
		}
	}
}

func (m *Model) handleFilePickerCancelledMsg() {
	// Remember location for next time
	if m.filePickerScreen != nil {
		m.lastPickerLocation = m.filePickerScreen.GetLastLocation()
	}
	m.PopScreen()
}
