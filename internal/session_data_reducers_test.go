package internal

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jhalter/hotline"
)

func TestInactiveFileAndMessageBoardReducersMutateOnlyOrigin(t *testing.T) {
	m := newTestModel(t)
	origin := newTestSession("origin")
	active := newTestSession("active")
	m.sessions = []*ServerSession{origin, active}
	m.activeSessionIndex = 1
	m.screenHistory = []Screen{ScreenHome, ScreenServerUI}
	rootHistory := append([]Screen(nil), m.screenHistory...)
	activeHistory := append([]Screen(nil), active.screenHistory...)

	awaitPanel(m, origin, ScreenFiles)
	m.reduceFilesMessage(origin, filesMsg{files: []hotline.FileNameWithInfo{{Name: []byte("origin.txt")}}})
	if origin.filesScreen == nil || len(origin.filesScreen.list.Items()) != 1 || origin.CurrentScreen() != ScreenFiles {
		t.Fatalf("origin files state = screen %p, items %d, history %v", origin.filesScreen, len(origin.filesScreen.list.Items()), origin.screenHistory)
	}
	if active.filesScreen != nil || !reflect.DeepEqual(active.screenHistory, activeHistory) {
		t.Fatalf("active session changed: screen %p, history %v", active.filesScreen, active.screenHistory)
	}
	if !reflect.DeepEqual(m.screenHistory, rootHistory) || !origin.hasUnreadActivity {
		t.Fatalf("file response changed root or missed unread: root %v, unread %v", m.screenHistory, origin.hasUnreadActivity)
	}

	origin.hasUnreadActivity = false
	awaitPanel(m, origin, ScreenMessageBoard)
	m.reduceMessageBoardMessage(origin, messageBoardMsg{text: "origin board"})
	if origin.messageBoardScreen == nil || origin.messageBoardScreen.content != "origin board" || origin.CurrentScreen() != ScreenMessageBoard {
		t.Fatalf("origin board state = %#v, history %v", origin.messageBoardScreen, origin.screenHistory)
	}
	if active.messageBoardScreen != nil || !reflect.DeepEqual(active.screenHistory, activeHistory) {
		t.Fatalf("active board state changed: screen %p, history %v", active.messageBoardScreen, active.screenHistory)
	}
	if !reflect.DeepEqual(m.screenHistory, rootHistory) || !origin.hasUnreadActivity {
		t.Fatalf("board response changed root or missed unread: root %v, unread %v", m.screenHistory, origin.hasUnreadActivity)
	}
}

func TestInactiveNewsReducersUseOnlyOriginPendingState(t *testing.T) {
	m := newTestModel(t)
	origin := newTestSession("origin")
	active := newTestSession("active")
	origin.newsScreen = NewNewsScreen(m)
	active.newsScreen = NewNewsScreen(m)
	origin.newsScreen.SetPath([]string{"Origin"})
	active.newsScreen.SetPath([]string{"Active"})
	active.pendingArticle = articleRequest{txID: 5, articleID: 99}
	m.sessions = []*ServerSession{origin, active}
	m.activeSessionIndex = 1
	m.screenHistory = []Screen{ScreenHome, ScreenServerUI}
	rootHistory := append([]Screen(nil), m.screenHistory...)
	activeHistory := append([]Screen(nil), active.screenHistory...)

	awaitPanel(m, origin, ScreenNews)
	m.reduceNewsCategoriesMessage(origin, newsCategoriesMsg{categories: []newsItem{{name: "Origin category"}}})
	if origin.newsScreen.IsViewingCategory() || len(origin.newsScreen.list.Items()) != 1 || origin.CurrentScreen() != ScreenNews {
		t.Fatalf("origin categories state: viewing=%v items=%d history=%v", origin.newsScreen.IsViewingCategory(), len(origin.newsScreen.list.Items()), origin.screenHistory)
	}
	awaitPanel(m, origin, ScreenNews)
	m.reduceNewsArticlesMessage(origin, newsArticlesMsg{articles: []newsArticleItem{{id: 41, title: "Origin article"}}})
	if !origin.newsScreen.IsViewingCategory() || len(origin.newsScreen.list.Items()) != 1 {
		t.Fatalf("origin articles state: viewing=%v items=%d", origin.newsScreen.IsViewingCategory(), len(origin.newsScreen.list.Items()))
	}
	if len(origin.screenHistory) != 2 {
		t.Fatalf("repeated news reducers duplicated origin navigation: %v", origin.screenHistory)
	}

	origin.pendingArticle = articleRequest{txID: 5, articleID: 41}
	m.reduceNewsArticleDataMessage(origin, newsArticleDataMsg{txID: 5, article: hotline.NewsArtData{Title: "Origin article", Poster: "Alice", Data: "Body"}})
	if origin.newsArticleViewScreen == nil || origin.newsArticleViewScreen.articleID != 41 || origin.pendingArticle.txID != 0 || origin.CurrentScreen() != ScreenNewsArticleView {
		t.Fatalf("origin article state: view=%#v pending=%d history=%v", origin.newsArticleViewScreen, origin.pendingArticle.articleID, origin.screenHistory)
	}
	if active.newsArticleViewScreen != nil || active.pendingArticle.articleID != 99 || !reflect.DeepEqual(active.screenHistory, activeHistory) {
		t.Fatalf("active news state changed: view=%#v pending=%d history=%v", active.newsArticleViewScreen, active.pendingArticle.articleID, active.screenHistory)
	}
	if !reflect.DeepEqual(m.screenHistory, rootHistory) || !origin.hasUnreadActivity {
		t.Fatalf("news responses changed root or missed unread: root %v, unread %v", m.screenHistory, origin.hasUnreadActivity)
	}
}

func TestInactiveAccountReducerMutatesOnlyOrigin(t *testing.T) {
	m := newTestModel(t)
	origin := newTestSession("origin")
	active := newTestSession("active")
	active.accountsScreen = NewAccountsScreen([]accountItem{{login: "active", name: "Active"}}, active.userAccess, m)
	m.sessions = []*ServerSession{origin, active}
	m.activeSessionIndex = 1
	m.screenHistory = []Screen{ScreenHome, ScreenServerUI}
	rootHistory := append([]Screen(nil), m.screenHistory...)
	activeHistory := append([]Screen(nil), active.screenHistory...)
	activeScreen := active.accountsScreen

	awaitPanel(m, origin, ScreenAccounts)
	m.reduceAccountListMessage(origin, accountListMsg{accounts: []accountItem{{login: "origin", name: "Origin"}}})
	if origin.accountsScreen == nil || len(origin.accountsScreen.allAccounts) != 1 || origin.accountsScreen.allAccounts[0].login != "origin" || origin.CurrentScreen() != ScreenAccounts {
		t.Fatalf("origin account state: screen=%#v history=%v", origin.accountsScreen, origin.screenHistory)
	}
	if active.accountsScreen != activeScreen || active.accountsScreen.allAccounts[0].login != "active" || !reflect.DeepEqual(active.screenHistory, activeHistory) {
		t.Fatalf("active account state changed: screen=%#v history=%v", active.accountsScreen, active.screenHistory)
	}
	if !reflect.DeepEqual(m.screenHistory, rootHistory) || !origin.hasUnreadActivity {
		t.Fatalf("account response changed root or missed unread: root %v, unread %v", m.screenHistory, origin.hasUnreadActivity)
	}

	// A refresh reuses the origin's screen and does not duplicate its history.
	originScreen := origin.accountsScreen
	awaitPanel(m, origin, ScreenAccounts)
	m.reduceAccountListMessage(origin, accountListMsg{accounts: []accountItem{{login: "updated", name: "Updated"}}})
	if origin.accountsScreen != originScreen || origin.accountsScreen.allAccounts[0].login != "updated" || len(origin.screenHistory) != 2 {
		t.Fatalf("origin account refresh: screen=%#v history=%v", origin.accountsScreen, origin.screenHistory)
	}
}

func TestFileInfoReducerReturnsOwnedNoticeWithoutPresentingIt(t *testing.T) {
	m := newTestModel(t)
	origin := newTestSession("origin")
	active := newTestSession("active")
	m.sessions = []*ServerSession{origin, active}
	m.activeSessionIndex = 1
	m.screenHistory = []Screen{ScreenHome, ScreenServerUI}
	rootHistory := append([]Screen(nil), m.screenHistory...)

	notice := m.reduceFileInfoMessage(origin, fileInfoMsg{
		fileName:    "origin.txt",
		createDate:  hotline.NewFileTime(time.Unix(0, 0)),
		modifyDate:  hotline.NewFileTime(time.Unix(0, 0)),
		comment:     "origin details",
		fileSize:    2048,
		hasFileSize: true,
	})
	if notice.modalType != ModalTypeGeneric || notice.title != "File Information" || !reflect.DeepEqual(notice.buttons, []string{"Close"}) ||
		!strings.Contains(notice.content, "origin.txt") || !strings.Contains(notice.content, "origin details") {
		t.Fatalf("file notice = %#v", notice)
	}
	if m.modalScreen != nil || !reflect.DeepEqual(m.screenHistory, rootHistory) || !origin.hasUnreadActivity || active.hasUnreadActivity {
		t.Fatalf("file notice mutated presentation state: modal=%#v root=%v origin unread=%v active unread=%v", m.modalScreen, m.screenHistory, origin.hasUnreadActivity, active.hasUnreadActivity)
	}
}

func TestActiveResponseUnderModalPreservesGlobalOverlay(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("active")
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.screenHistory = []Screen{ScreenServerUI, ScreenModal}
	rootHistory := append([]Screen(nil), m.screenHistory...)

	awaitPanel(m, session, ScreenFiles)
	m.reduceFilesMessage(session, filesMsg{})
	if !reflect.DeepEqual(m.screenHistory, rootHistory) || session.CurrentScreen() != ScreenFiles {
		t.Fatalf("file response replaced modal: root=%v session=%v", m.screenHistory, session.screenHistory)
	}

	awaitPanel(m, session, ScreenMessageBoard)
	m.reduceMessageBoardMessage(session, messageBoardMsg{text: "updated"})
	firstLength := len(session.screenHistory)
	awaitPanel(m, session, ScreenMessageBoard)
	m.reduceMessageBoardMessage(session, messageBoardMsg{text: "updated again"})
	if !reflect.DeepEqual(m.screenHistory, rootHistory) || session.CurrentScreen() != ScreenMessageBoard || len(session.screenHistory) != firstLength {
		t.Fatalf("board response replaced modal or duplicated navigation: root=%v session=%v", m.screenHistory, session.screenHistory)
	}
}

func TestActiveResponseDoesNotReplaceGlobalScreen(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("active-global")
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.screenHistory = []Screen{ScreenSettings}

	awaitPanel(m, session, ScreenNews)
	m.reduceNewsCategoriesMessage(session, newsCategoriesMsg{})
	if m.CurrentScreen() != ScreenSettings || session.CurrentScreen() != ScreenNews || len(m.screenHistory) != 1 {
		t.Fatalf("session response replaced global screen: root=%v session=%v", m.screenHistory, session.screenHistory)
	}

	// A repeat refresh must update in place without duplicating the session path.
	awaitPanel(m, session, ScreenNews)
	m.reduceNewsCategoriesMessage(session, newsCategoriesMsg{})
	if m.CurrentScreen() != ScreenSettings || session.CurrentScreen() != ScreenNews || len(session.screenHistory) != 2 {
		t.Fatalf("repeat session response duplicated navigation: root=%v session=%v", m.screenHistory, session.screenHistory)
	}
}
