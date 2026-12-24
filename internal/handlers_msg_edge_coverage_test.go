package internal

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

func TestResizeAllScreensIncludesEveryGlobalAndSessionScreen(t *testing.T) {
	m := newTestModel(t)
	m.joinServerScreen, _ = NewJoinServerScreen(m)
	m.bookmarkScreen = NewBookmarkScreen(nil, m)
	m.trackerScreen = NewTrackerScreen(nil, m)
	m.settingsScreen, _ = NewSettingsScreen(m.prefs, m)
	m.tasksScreen = NewTasksScreen(m)
	m.logsScreen = NewLogsScreen(m.debugBuffer, m)
	m.filePickerScreen = NewFilePickerScreen(t.TempDir(), m)
	m.modalScreen = NewModalScreen(ModalTypeGeneric, "Resize", "all screens", nil, m)
	m.loadingScreen, _ = NewLoadingScreen("resizing", m)
	m.quickMenuScreen = NewQuickMenuScreen(m)

	session := newTestSession("resized")
	session.serverScreen = NewServerScreen(m)
	session.newsScreen = NewNewsScreen(m)
	session.newsArticlePostScreen, _ = NewNewsArticlePostScreen([]string{"General"}, 1, "Subject", m)
	session.newsArticleViewScreen = NewNewsArticleViewScreen(1, "Subject", "Alice", [8]byte{}, "Body", []string{"General"}, m)
	session.newsBundleFormScreen, _ = NewNewsBundleFormScreen([]string{"General"}, m)
	session.newsCategoryFormScreen, _ = NewNewsCategoryFormScreen([]string{"General"}, m)
	session.legacyNewsPostScreen, _ = NewLegacyNewsPostScreen(m)
	session.accountsScreen = NewAccountsScreen(nil, session.userAccess, m)
	session.accountEditScreen, _ = NewAccountEditScreen(nil, session.userAccess, m)
	session.filesScreen = NewFilesScreen(m)
	session.messageBoardScreen = NewMessageBoardScreen("Board", m)
	session.composeMessageScreen, _ = NewComposeMessageScreen(1, "Alice", "", m)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0

	_, cmd := m.handleWindowResize(tea.WindowSizeMsg{Width: 133, Height: 49})
	if cmd != nil || m.width != 133 || m.height != 49 {
		t.Fatalf("model resize = %dx%d, cmd=%v", m.width, m.height, cmd)
	}

	globalSizes := []struct {
		name          string
		width, height int
	}{
		{"home", m.homeScreen.width, m.homeScreen.height},
		{"join", m.joinServerScreen.width, m.joinServerScreen.height},
		{"bookmarks", m.bookmarkScreen.width, m.bookmarkScreen.height},
		{"tracker", m.trackerScreen.width, m.trackerScreen.height},
		{"settings", m.settingsScreen.width, m.settingsScreen.height},
		{"tasks", m.tasksScreen.width, m.tasksScreen.height},
		{"logs", m.logsScreen.width, m.logsScreen.height},
		{"file picker", m.filePickerScreen.width, m.filePickerScreen.height},
		{"modal", m.modalScreen.width, m.modalScreen.height},
		{"loading", m.loadingScreen.width, m.loadingScreen.height},
		{"quick menu", m.quickMenuScreen.width, m.quickMenuScreen.height},
	}
	for _, got := range globalSizes {
		if got.width != 133 || got.height != 49 {
			t.Errorf("%s size = %dx%d, want 133x49", got.name, got.width, got.height)
		}
	}

	sessionSizes := []struct {
		name          string
		width, height int
	}{
		{"server", session.serverScreen.width, session.serverScreen.height},
		{"news", session.newsScreen.width, session.newsScreen.height},
		{"article post", session.newsArticlePostScreen.width, session.newsArticlePostScreen.height},
		{"article view", session.newsArticleViewScreen.width, session.newsArticleViewScreen.height},
		{"bundle form", session.newsBundleFormScreen.width, session.newsBundleFormScreen.height},
		{"category form", session.newsCategoryFormScreen.width, session.newsCategoryFormScreen.height},
		{"legacy news", session.legacyNewsPostScreen.width, session.legacyNewsPostScreen.height},
		{"accounts", session.accountsScreen.width, session.accountsScreen.height},
		{"account edit", session.accountEditScreen.width, session.accountEditScreen.height},
		{"files", session.filesScreen.width, session.filesScreen.height},
		{"message board", session.messageBoardScreen.width, session.messageBoardScreen.height},
		{"compose", session.composeMessageScreen.width, session.composeMessageScreen.height},
	}
	// Server screens sit below the tab bar.
	for _, got := range sessionSizes {
		if got.width != 133 || got.height != 48 {
			t.Errorf("%s size = %dx%d, want 133x48", got.name, got.width, got.height)
		}
	}
}

func TestServerOpenHandlersIgnoreMissingSessionAndPermissionKeys(t *testing.T) {
	m := newTestModel(t)
	m.handleServerSendChatMsg(ServerSendChatMsg{Text: "ignored"})
	m.handleServerOpenNewsMsg()
	m.handleServerOpenMessageBoardMsg()
	m.handleServerOpenFilesMsg()
	m.handleServerOpenAccountsMsg()
	if len(m.sessions) != 0 || m.CurrentScreen() != ScreenHome {
		t.Fatal("server actions without a session changed model state")
	}

	screen := NewServerScreen(m)
	screen.SetUserAccess(hotline.AccessBitmap{})
	for _, key := range []tea.KeyPressMsg{ctrlKey('n'), ctrlKey('a')} {
		_, cmd := screen.handleKeys(key)
		if cmd != nil {
			t.Fatalf("permission-gated key %q returned a command without access", key.String())
		}
	}
	for _, tt := range []struct {
		key  tea.KeyPressMsg
		want tea.Msg
	}{
		{key: ctrlKey('b'), want: ServerOpenMessageBoardMsg{}},
		{key: ctrlKey('f'), want: ServerOpenFilesMsg{}},
	} {
		_, cmd := screen.handleKeys(tt.key)
		var got tea.Msg
		if cmd != nil {
			got = cmd()
		}
		if reflect.TypeOf(got) != reflect.TypeOf(tt.want) {
			t.Fatalf("unrestricted key %q returned %T, want %T", tt.key.String(), got, tt.want)
		}
	}
	access := hotline.AccessBitmap{}
	access.Set(hotline.AccessNewsReadArt)
	access.Set(hotline.AccessOpenUser)
	screen.SetUserAccess(access)
	for _, tt := range []struct {
		key  tea.KeyPressMsg
		want tea.Msg
	}{
		{key: ctrlKey('n'), want: ServerOpenNewsMsg{}},
		{key: ctrlKey('a'), want: ServerOpenAccountsMsg{}},
	} {
		_, cmd := screen.handleKeys(tt.key)
		var got tea.Msg
		if cmd != nil {
			got = cmd()
		}
		if reflect.TypeOf(got) != reflect.TypeOf(tt.want) {
			t.Fatalf("authorized key %q returned %T, want %T", tt.key.String(), got, tt.want)
		}
	}
}

func TestServerOpenAndNewsNavigationHandlersHandleWriteErrors(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("write-errors")
	session.hlClient = loggedInClient(m, &handlerWriteErrorConn{err: errors.New("connection unavailable")})
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0

	m.handleServerOpenNewsMsg()
	m.handleServerOpenMessageBoardMsg()
	m.handleServerOpenFilesMsg()
	m.handleServerOpenAccountsMsg()
	m.handleNewsNavigateToCategoryMsg(NewsNavigateToCategoryMsg{Path: []string{"General"}})
	m.handleNewsNavigateToBundleMsg(NewsNavigateToBundleMsg{Path: []string{"Top"}})
	m.handleNewsNavigateToBundleMsg(NewsNavigateToBundleMsg{})
	m.handleNewsRequestArticleMsg(NewsRequestArticleMsg{Path: []string{"General"}, ArticleID: 7})
	m.handleNewsArticlePostedMsg(NewsArticlePostedMsg{Path: []string{"General"}, Subject: "Post", Body: "Body"})
	m.handleNewsBundleCreatedMsg(NewsBundleCreatedMsg{Path: []string{"Top"}, Name: "Bundle"})
	m.handleNewsCategoryCreatedMsg(NewsCategoryCreatedMsg{Path: []string{"Top"}, Name: "Category"})
	m.handleLegacyNewsPostedMsg(LegacyNewsPostedMsg{Content: "Legacy"})
	if session.newsScreen == nil || session.filesScreen == nil {
		t.Fatal("open handlers failed to prepare screens before reporting write errors")
	}
}

func TestNewsAndFileResponseHandlersCoverNoSessionAndReuseEdges(t *testing.T) {
	m := newTestModel(t)
	_, _ = m.handleFilesMsg(filesMsg{})
	_, _ = m.handleNewsCategoriesMsg(newsCategoriesMsg{})
	_, _ = m.handleNewsArticlesMsg(newsArticlesMsg{})
	_, _ = m.handleNewsArticleDataMsg(newsArticleDataMsg{})
	m.handleNewsNavigateToCategoryMsg(NewsNavigateToCategoryMsg{})
	m.handleNewsNavigateToBundleMsg(NewsNavigateToBundleMsg{})
	m.handleNewsRequestArticleMsg(NewsRequestArticleMsg{})
	m.handleNewsArticlePostedMsg(NewsArticlePostedMsg{})
	m.handleNewsBundleCreatedMsg(NewsBundleCreatedMsg{})
	m.handleNewsCategoryCreatedMsg(NewsCategoryCreatedMsg{})
	m.handleLegacyNewsPostedMsg(LegacyNewsPostedMsg{})

	session := newTestSession("responses")
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	articles := []newsArticleItem{{id: 1, title: "First"}}
	awaitPanel(m, session, ScreenNews)
	_, _ = m.handleNewsArticlesMsg(newsArticlesMsg{articles: articles})
	if session.newsScreen == nil || m.CurrentScreen() != ScreenNews || len(session.newsScreen.list.Items()) != 1 {
		t.Fatal("article response did not create and open a news screen")
	}
	historyLen := len(m.screenHistory)
	awaitPanel(m, session, ScreenNews)
	_, _ = m.handleNewsArticlesMsg(newsArticlesMsg{articles: articles})
	if len(m.screenHistory) != historyLen {
		t.Fatal("repeat article response pushed a duplicate news screen")
	}
	awaitPanel(m, session, ScreenNews)
	_, _ = m.handleNewsCategoriesMsg(newsCategoriesMsg{categories: []newsItem{{name: "General"}}})
	if len(m.screenHistory) != historyLen || session.newsScreen.IsViewingCategory() {
		t.Fatal("category response failed to reuse the visible news screen")
	}

	m.NavigateTo(ScreenServerUI)
	session.newsScreen = nil
	_, _ = m.handleNewsArticleDataMsg(newsArticleDataMsg{article: hotline.NewsArticle{Title: "Ignored"}})
	if session.newsArticleViewScreen != nil || m.CurrentScreen() != ScreenServerUI {
		t.Fatal("article data without a news screen opened a view")
	}
	session.newsScreen = NewNewsScreen(m)
	session.newsScreen.SetPath([]string{"General"})
	session.pendingArticle = articleRequest{txID: 5, articleID: 22}
	m.PushScreen(ScreenNews)
	_, _ = m.handleNewsArticleDataMsg(newsArticleDataMsg{txID: 5, article: hotline.NewsArticle{Title: "Article", Poster: "Alice", Data: "Body"}})
	if session.newsArticleViewScreen == nil || session.newsArticleViewScreen.articleID != 22 || session.newsArticleViewScreen.keys.Reply.Enabled() || m.CurrentScreen() != ScreenNewsArticleView {
		t.Fatalf("article view without post access = %#v", session.newsArticleViewScreen)
	}

	m.NavigateTo(ScreenServerUI)
	awaitPanel(m, session, ScreenFiles)
	_, _ = m.handleFilesMsg(filesMsg{})
	historyLen = len(m.screenHistory)
	awaitPanel(m, session, ScreenFiles)
	_, _ = m.handleFilesMsg(filesMsg{})
	if len(m.screenHistory) != historyLen || session.filesScreen == nil {
		t.Fatal("repeat file response pushed a duplicate files screen")
	}
}

func TestChatAndNewNewsReducersWithoutAudio(t *testing.T) {
	m := newTestModel(t)
	m.prefs.EnableBell = false
	if _, cmd := m.handleChatMsgfunc(chatMsg{text: "Nobody: ignored"}); cmd != nil {
		t.Fatal("chat without a session returned a command")
	}
	if _, cmd := m.handleNewNewsMsg(newNewsMsg{}); cmd != nil {
		t.Fatal("new-news reducer returned a command")
	}

	session := newTestSession("chat")
	session.serverScreen = NewServerScreen(m)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	_, _ = m.handleChatMsgfunc(chatMsg{text: "Alice: hello"})
	_, _ = m.handleChatMsgfunc(chatMsg{text: " <<< system notice >>>"})
	if len(session.serverScreen.publicRoom().messages) != 2 {
		t.Fatalf("chat message count = %d, want 2", len(session.serverScreen.publicRoom().messages))
	}
	if !strings.Contains(session.serverScreen.chatContent, "Alice:") || !strings.Contains(session.serverScreen.chatContent, "system notice") {
		t.Fatalf("chat content = %q", session.serverScreen.chatContent)
	}
}
