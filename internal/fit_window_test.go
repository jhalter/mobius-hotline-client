package internal

import (
	"fmt"
	"image"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// long is text far wider than any window, to catch screens that let
// content push their frame past the edge.
var long = strings.Repeat("A very long name that keeps on going ", 8)

// screenCase opens one screen, with content, on a model that is already
// showing a server.
type screenCase struct {
	name string
	open func(t *testing.T, m *Model, s *ServerSession)
}

func fitCases() []screenCase {
	push := func(m *Model, screen Screen) { m.PushScreen(screen) }
	return []screenCase{
		{"home", func(t *testing.T, m *Model, s *ServerSession) {
			m.sessions, m.activeSessionIndex = nil, -1
			m.homeScreen = NewHomeScreen(m)
			m.NavigateTo(ScreenHome)
		}},
		{"home without a name", func(t *testing.T, m *Model, s *ServerSession) {
			m.sessions, m.activeSessionIndex = nil, -1
			m.prefs.Username = ""
			m.homeScreen = NewHomeScreen(m)
			m.NavigateTo(ScreenHome)
		}},
		{"files loading", func(t *testing.T, m *Model, s *ServerSession) {
			attachRecordingClient(m, s)
			_, _ = m.Update(ServerOpenFilesMsg{})
		}},
		{"news loading", func(t *testing.T, m *Model, s *ServerSession) {
			attachRecordingClient(m, s)
			_, _ = m.Update(ServerOpenNewsMsg{})
		}},
		{"message board loading", func(t *testing.T, m *Model, s *ServerSession) {
			attachRecordingClient(m, s)
			_, _ = m.Update(ServerOpenMessageBoardMsg{})
		}},
		{"accounts loading", func(t *testing.T, m *Model, s *ServerSession) {
			attachRecordingClient(m, s)
			_, _ = m.Update(ServerOpenAccountsMsg{})
		}},
		{"finished tasks", func(t *testing.T, m *Model, s *ServerSession) {
			for i := range 20 {
				m.taskManager.Add(&Task{ID: fmt.Sprint("task", i), FileName: long, LocalPath: "/" + long + "/" + long, Status: TaskCompleted, TotalBytes: 100, TransferredBytes: 100})
			}
			m.tasksScreen = NewTasksScreen(m)
			push(m, ScreenTasks)
		}},
		{"join server", func(t *testing.T, m *Model, s *ServerSession) {
			m.joinServerScreen, _ = NewJoinServerScreen(m)
			push(m, ScreenJoinServer)
		}},
		{"join server without an address", func(t *testing.T, m *Model, s *ServerSession) {
			m.joinServerScreen, _ = NewJoinServerScreen(m)
			_, _ = m.joinServerScreen.Update(specialKey(tea.KeyEnter))
			push(m, ScreenJoinServer)
		}},
		{"bookmarks", func(t *testing.T, m *Model, s *ServerSession) {
			var bookmarks []Bookmark
			for i := range 30 {
				bookmarks = append(bookmarks, Bookmark{Name: fmt.Sprint(i, long), Addr: long + ":5500", Login: long})
			}
			m.bookmarkScreen = NewBookmarkScreen(bookmarks, m)
			push(m, ScreenBookmarks)
		}},
		{"tracker", func(t *testing.T, m *Model, s *ServerSession) {
			var servers []hotline.ServerRecord
			for range 30 {
				servers = append(servers, hotline.ServerRecord{Name: long, Description: long})
			}
			m.trackerScreen = NewTrackerScreen(servers, m)
			push(m, ScreenTracker)
		}},
		{"settings", func(t *testing.T, m *Model, s *ServerSession) {
			m.prefs.DownloadDir = "/" + long
			m.settingsScreen, _ = NewSettingsScreen(m.prefs, m)
			push(m, ScreenSettings)
		}},
		{"icon picker", func(t *testing.T, m *Model, s *ServerSession) {
			m.settingsScreen, _ = NewSettingsScreen(m.prefs, m)
			m.settingsScreen.openPicker()
			push(m, ScreenSettings)
		}},
		{"icon picker with pictures", func(t *testing.T, m *Model, s *ServerSession) {
			m.imageCellsKnown = true
			m.settingsScreen, _ = NewSettingsScreen(m.prefs, m)
			m.settingsScreen.openPicker()
			m.settingsScreen.picker.search.SetValue(long)
			m.settingsScreen.picker.updateSearch()
			push(m, ScreenSettings)
		}},
		{"logs", func(t *testing.T, m *Model, s *ServerSession) {
			for range 80 {
				_, _ = m.debugBuffer.Write([]byte(long + "\n"))
			}
			m.logsScreen = NewLogsScreen(m.debugBuffer, m)
			push(m, ScreenLogs)
		}},
		{"tasks", func(t *testing.T, m *Model, s *ServerSession) {
			for i := range 20 {
				id := fmt.Sprint("task", i)
				m.taskManager.Add(&Task{ID: id, FileName: long, Status: TaskActive, TotalBytes: 100, TransferredBytes: 30, Speed: 1 << 20})
				m.taskProgress[id] = newTaskProgress(20)
			}
			m.tasksScreen = NewTasksScreen(m)
			push(m, ScreenTasks)
		}},
		{"file picker", func(t *testing.T, m *Model, s *ServerSession) {
			m.filePickerScreen = NewFilePickerScreen(t.TempDir(), m)
			push(m, ScreenFilePicker)
		}},
		{"error dialog", func(t *testing.T, m *Model, s *ServerSession) {
			m.modalScreen = NewModalScreen(ModalTypeError, "Connection Error", strings.Repeat(long, 4), []string{"OK"}, m)
			push(m, ScreenModal)
		}},
		{"long agreement", func(t *testing.T, m *Model, s *ServerSession) {
			m.modalScreen = NewModalScreen(ModalTypeAgreement, "Server Agreement", strings.Repeat(long+"\n", 60), []string{"Disagree", "Agree"}, m)
			m.modalScreen.setAgreementNotice(strings.Repeat(long, 2))
			push(m, ScreenModal)
		}},
		{"private message", func(t *testing.T, m *Model, s *ServerSession) {
			_ = m.reducePrivateMessage(s, serverMsgMsg{from: long + long, text: strings.Repeat(long+" ", 30), time: long})
		}},
		{"delete account", func(t *testing.T, m *Model, s *ServerSession) {
			_, _ = m.handleAccountsDeleteMsg(AccountsDeleteMsg{Login: long + long})
		}},
		{"article being sent", func(t *testing.T, m *Model, s *ServerSession) {
			s.newsArticlePostScreen, _ = NewNewsArticlePostScreen([]string{long}, 1, long, m)
			s.newsArticlePostScreen.setSending(true)
			push(m, ScreenNewsArticlePost)
		}},
		{"connecting", func(t *testing.T, m *Model, s *ServerSession) {
			m.loadingScreen, _ = NewConnectingScreen(long, long, true, m)
			push(m, ScreenLoading)
		}},
		{"quick menu", func(t *testing.T, m *Model, s *ServerSession) {
			m.quickMenuScreen = NewQuickMenuScreen(m)
			push(m, ScreenQuickMenu)
		}},
		{"server", func(t *testing.T, m *Model, s *ServerSession) {
			for range 40 {
				m.addChatMessage(s, "alice: "+long)
			}
		}},
		{"disconnected", func(t *testing.T, m *Model, s *ServerSession) {
			s.DisplayName = long
			for range 40 {
				m.addChatMessage(s, "alice: "+long)
			}
			s.disconnectMessage = long + long
			_ = m.dropSession(s)
			m.PopScreen() // the dialog with the server's reason
		}},
		{"waiting to reconnect", func(t *testing.T, m *Model, s *ServerSession) {
			m.prefs.AutoReconnect = true
			_ = m.dropSession(s)
		}},
		{"reconnecting with private chats", func(t *testing.T, m *Model, s *ServerSession) {
			m.openPrivateChat(s, &privateChat{id: 1, subject: long})
			_ = m.dropSession(s)
			_ = m.reconnect(s)
		}},
		{"news categories", func(t *testing.T, m *Model, s *ServerSession) {
			s.newsScreen = NewNewsScreen(m)
			var items []newsItem
			for range 30 {
				items = append(items, newsItem{name: long, isBundle: true})
			}
			s.newsScreen.SetPath([]string{long, long})
			s.newsScreen.SetCategories(items)
			push(m, ScreenNews)
		}},
		{"news articles", func(t *testing.T, m *Model, s *ServerSession) {
			s.newsScreen = NewNewsScreen(m)
			var items []newsArticleItem
			for i := range 30 {
				items = append(items, newsArticleItem{id: uint32(i + 1), title: long, poster: long, depth: i % 4})
			}
			s.newsScreen.SetPath([]string{long})
			s.newsScreen.SetArticles(items)
			push(m, ScreenNews)
		}},
		{"news article", func(t *testing.T, m *Model, s *ServerSession) {
			s.newsArticleViewScreen = NewNewsArticleViewScreen(1, long, long, [8]byte{}, strings.Repeat(long+"\n", 40), []string{long}, m)
			push(m, ScreenNewsArticleView)
		}},
		{"news post", func(t *testing.T, m *Model, s *ServerSession) {
			s.newsArticlePostScreen, _ = NewNewsArticlePostScreen([]string{long}, 0, long, m)
			push(m, ScreenNewsArticlePost)
		}},
		{"news bundle form", func(t *testing.T, m *Model, s *ServerSession) {
			s.newsBundleFormScreen, _ = NewNewsBundleFormScreen([]string{long}, m)
			push(m, ScreenNewsBundleForm)
		}},
		{"news category form", func(t *testing.T, m *Model, s *ServerSession) {
			s.newsCategoryFormScreen, _ = NewNewsCategoryFormScreen([]string{long}, m)
			push(m, ScreenNewsCategoryForm)
		}},
		{"legacy news post", func(t *testing.T, m *Model, s *ServerSession) {
			s.legacyNewsPostScreen, _ = NewLegacyNewsPostScreen(m)
			push(m, ScreenLegacyNewsPost)
		}},
		{"message board", func(t *testing.T, m *Model, s *ServerSession) {
			s.messageBoardScreen = NewMessageBoardScreen(strings.Repeat(long+"\n", 60), m)
			push(m, ScreenMessageBoard)
		}},
		{"files", func(t *testing.T, m *Model, s *ServerSession) {
			s.filesScreen = NewFilesScreen(m)
			var files []hotline.FileNameWithInfo
			for range 30 {
				files = append(files, hotline.FileNameWithInfo{Name: []byte(long)})
			}
			s.filesScreen.SetFilePath([]string{long, long})
			s.filesScreen.SetFiles(files)
			push(m, ScreenFiles)
		}},
		{"quickview loading", func(t *testing.T, m *Model, s *ServerSession) {
			s.quickviewScreen = NewQuickviewScreen(m, 1, long, 1<<20)
			push(m, ScreenQuickview)
		}},
		{"quickview text", func(t *testing.T, m *Model, s *ServerSession) {
			s.quickviewScreen = NewQuickviewScreen(m, 1, long, 1<<20)
			s.quickviewScreen.SetContent(s.ID, quickviewContent{kind: quickviewText, text: strings.Repeat(long+"\n", 40), truncated: true})
			push(m, ScreenQuickview)
		}},
		{"quickview picture", func(t *testing.T, m *Model, s *ServerSession) {
			s.quickviewScreen = NewQuickviewScreen(m, 1, long, 1<<20)
			s.quickviewScreen.SetContent(s.ID, quickviewContent{
				kind:    quickviewImage,
				picture: serverBanner{frames: []image.Image{image.NewRGBA(image.Rect(0, 0, 1600, 1200))}},
				format:  "png",
				bounds:  image.Pt(1600, 1200),
			})
			push(m, ScreenQuickview)
		}},
		{"quickview error", func(t *testing.T, m *Model, s *ServerSession) {
			s.quickviewScreen = NewQuickviewScreen(m, 1, long, 1<<20)
			s.quickviewScreen.SetError(long + long)
			push(m, ScreenQuickview)
		}},
		{"accounts", func(t *testing.T, m *Model, s *ServerSession) {
			var accounts []accountItem
			for i := range 30 {
				accounts = append(accounts, accountItem{login: fmt.Sprint(i, long), name: long, index: i})
			}
			s.accountsScreen = NewAccountsScreen(accounts, s.userAccess, m)
			push(m, ScreenAccounts)
		}},
		{"account edit", func(t *testing.T, m *Model, s *ServerSession) {
			s.accountEditScreen, _ = NewAccountEditScreen(&accountItem{login: long, name: long}, s.userAccess, m)
			push(m, ScreenAccountEdit)
		}},
		{"compose message", func(t *testing.T, m *Model, s *ServerSession) {
			s.composeMessageScreen, _ = NewComposeMessageScreen(1, long, long, m)
			push(m, ScreenComposeMessage)
		}},
		{"server with private chats", func(t *testing.T, m *Model, s *ServerSession) {
			for i := range 4 {
				id := hotline.ChatID(i + 1)
				var members []hotline.User
				for j := range 30 {
					members = append(members, hotline.User{ID: hotline.ClientID(i<<8 | j), Name: long})
				}
				m.openPrivateChat(s, &privateChat{id: id, subject: long, members: members})
				for range 40 {
					_ = m.reduceChatMessage(s, chatMsg{text: "alice: " + long, chatID: id})
				}
			}
			for range 40 {
				m.addChatMessage(s, "alice: "+long)
			}
		}},
		{"ended private chats", func(t *testing.T, m *Model, s *ServerSession) {
			for i := range 3 {
				id := hotline.ChatID(i + 1)
				m.openPrivateChat(s, &privateChat{id: id, subject: long, members: []hotline.User{{Name: long}}})
				for range 40 {
					_ = m.reduceChatMessage(s, chatMsg{text: "alice: " + long, chatID: id})
				}
			}
			m.endPrivateChats(s)
		}},
		{"chat invite", func(t *testing.T, m *Model, s *ServerSession) {
			var users []hotline.User
			for i := range 30 {
				users = append(users, hotline.User{ID: hotline.ClientID(i), Name: long})
			}
			s.chatInviteScreen = NewChatInviteScreen(hotline.ChatID(1), long, users, m)
			push(m, ScreenChatInvite)
		}},
		{"chat subject", func(t *testing.T, m *Model, s *ServerSession) {
			s.chatSubjectScreen, _ = NewChatSubjectScreen(hotline.ChatID(1), long, m)
			push(m, ScreenChatSubject)
		}},
		{"leave chat", func(t *testing.T, m *Model, s *ServerSession) {
			m.openPrivateChat(s, &privateChat{id: hotline.ChatID(1), subject: long + long})
			_, _ = m.handleServerLeavePrivateChatAction(ServerLeavePrivateChatMsg{ChatID: hotline.ChatID(1)})
		}},
		{"chat invitation", func(t *testing.T, m *Model, s *ServerSession) {
			s.chatInvites = append(s.chatInvites, chatInvite{chatID: hotline.ChatID(1), fromName: long}, chatInvite{chatID: hotline.ChatID(2), fromName: long})
			_ = m.showChatInviteModal(s)
		}},
	}
}

// overflow describes how view exceeds a width × height window, or is "".
func overflow(view string, width, height int) string {
	lines := strings.Split(view, "\n")
	var problems []string
	if len(lines) > height {
		problems = append(problems, fmt.Sprintf("%d rows in a %d-row window", len(lines), height))
	}
	for i, line := range lines {
		if w := ansi.StringWidth(line); w > width {
			problems = append(problems, fmt.Sprintf("row %d is %d wide in a %d-column window", i, w, width))
			break
		}
	}
	return strings.Join(problems, "; ")
}

var fitSizes = [][2]int{{60, 18}, {80, 24}, {100, 30}, {160, 45}}

func TestEveryScreenFitsTheWindow(t *testing.T) {
	for _, c := range fitCases() {
		for _, size := range fitSizes {
			for _, resized := range []bool{false, true} {
				name := fmt.Sprintf("%s/%dx%d", c.name, size[0], size[1])
				if resized {
					name += "/resized"
				}
				t.Run(name, func(t *testing.T) {
					var clipped []string
					style.OnSubscreenClip = func(title string) { clipped = append(clipped, title) }
					t.Cleanup(func() { style.OnSubscreenClip = nil })
					m, session := newServerUITestModel(t)
					m.imageCellsKnown = false
					width, height := size[0], size[1]
					if resized {
						// Open at another size, then resize the window, as
						// the program does.
						width, height = 120, 36
					}
					_, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
					c.open(t, m, session)
					if resized {
						_, _ = m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					}
					view := m.View().Content
					if problem := overflow(view, size[0], size[1]); problem != "" {
						t.Errorf("%s:\n%s", problem, ansi.Strip(view))
					}
					// The frame clips what does not fit, so content cut off
					// there is a screen that did not size itself.
					if len(clipped) > 0 {
						t.Errorf("%q was clipped to fit:\n%s", clipped[0], ansi.Strip(view))
					}
				})
			}
		}
	}
}

// resetThenText matches text drawn straight after an attribute reset, which
// shows the terminal's background rather than the dialog's.
var resetThenText = regexp.MustCompile(`\x1b\[0?m[^\x1b]`)

func TestDialogsFillTheirBackground(t *testing.T) {
	m := newTestModel(t)
	for _, modal := range []*ModalScreen{
		NewModalScreen(ModalTypeDisconnect, "Disconnect from the server?", "", []string{"Cancel", "Disconnect"}, m),
		NewModalScreen(ModalTypeError, "Connection Error", "it broke", []string{"OK"}, m),
	} {
		for i, line := range strings.Split(modal.View().Content, "\n") {
			if resetThenText.MatchString(line) {
				t.Fatalf("%q row %d has text off the dialog background: %q", modal.title, i, line)
			}
		}
	}
}

func TestFullWindowScreensSitOnASolidPanel(t *testing.T) {
	for _, c := range fitCases() {
		switch c.name {
		case "home", "home without a name", "server", "server with private chats", "ended private chats", "disconnected", "waiting to reconnect", "reconnecting with private chats":
			continue // not drawn in a subscreen frame
		}
		t.Run(c.name, func(t *testing.T) {
			m, session := newServerUITestModel(t)
			m.imageCellsKnown = false
			_, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
			c.open(t, m, session)
			lines := strings.Split(m.View().Content, "\n")
			top := 0
			if isServerScreen(m.visibleScreen()) {
				top = tabBarRows
			}
			for _, row := range []int{top, len(lines) - 1} {
				if !dimmed(lines[row]) {
					t.Fatalf("panel reaches row %d, leaving no margin: %q", row, lines[row])
				}
			}
			for i, line := range lines {
				if loc := resetThenText.FindStringIndex(line); loc != nil {
					t.Fatalf("row %d has text off the panel background at %d: %q", i, loc[0], line)
				}
			}
		})
	}
}

// dimmed reports whether a line, 100 columns wide, is the backdrop. The help
// beneath may be cut short, which resets the color it is already in.
func dimmed(line string) bool {
	return strings.ReplaceAll(line, "\x1b[39m", "") == style.Backdrop(ansi.Strip(line), 100)
}

func TestPanelsSitOverTheDimmedScreenBeneath(t *testing.T) {
	m, session := newServerUITestModel(t)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	session.messageBoardScreen = NewMessageBoardScreen("hello", m)
	m.PushScreen(ScreenMessageBoard)

	lines := strings.Split(m.View().Content, "\n")
	if len(lines) != 30 {
		t.Fatalf("view is %d rows, want 30", len(lines))
	}
	if ansi.Strip(lines[0]) != ansi.Strip(m.RenderTabBar()) || lines[0] == style.Backdrop(ansi.Strip(lines[0]), 100) {
		t.Fatalf("tab bar was not drawn live over the panel: %q", lines[0])
	}
	plain := ansi.Strip(m.View().Content)
	if strings.Contains(plain, style.CurrentTheme.BackgroundChar) {
		t.Fatal("panel drawn on the background pattern, not the screen beneath")
	}
	// The server screen's help line shows, dimmed, below the panel.
	bottom := lines[len(lines)-1]
	if !strings.Contains(bottom, "ctrl+b board") || !dimmed(bottom) {
		t.Fatalf("screen beneath not shown dimmed: %q", bottom)
	}
	panel := session.messageBoardScreen.View().Content
	x := (100 - lipgloss.Width(panel)) / 2
	y := tabBarRows + (m.sessionScreenHeight()-lipgloss.Height(panel))/2
	if row := []rune(ansi.Strip(lines[y])); len(row) <= x || row[x] != '╭' {
		t.Fatalf("panel corner not at (%d,%d): %q", x, y, string(row))
	}
}
