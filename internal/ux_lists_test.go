package internal

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

func TestTypingInAccountFilter(t *testing.T) {
	m, session := newServerUITestModel(t)
	session.userAccess.Set(hotline.AccessCreateUser)
	session.accountsScreen = NewAccountsScreen([]accountItem{{login: "nora", name: "Nora"}, {login: "bob", name: "Bob"}}, session.userAccess, m)
	m.PushScreen(ScreenAccounts)
	for _, key := range []tea.Msg{keyPress("/"), keyPress("n"), specialKey(tea.KeyEnter)} {
		play(t, m, key)
	}
	if m.visibleScreen() != ScreenAccounts || session.accountsScreen.list.FilterValue() != "n" {
		t.Fatalf("typing n in the filter: screen %v, filter %q", m.visibleScreen(), session.accountsScreen.list.FilterValue())
	}
	play(t, m, specialKey(tea.KeyEscape))
	if m.visibleScreen() != ScreenAccounts || session.accountsScreen.list.FilterValue() != "" {
		t.Fatalf("esc with a filter: screen %v, filter %q, want the filter cleared", m.visibleScreen(), session.accountsScreen.list.FilterValue())
	}
	play(t, m, specialKey(tea.KeyEscape))
	if m.visibleScreen() != ScreenServerUI {
		t.Fatalf("esc without a filter stayed on %v", m.visibleScreen())
	}
}

// newsModel is a model showing the top of a server's news.
func newsModel(t *testing.T) (*Model, *ServerSession, *recordingConn) {
	t.Helper()
	m, session := newServerUITestModel(t)
	conn := attachRecordingClient(m, session)
	session.userAccess = allAccess()
	play(t, m, ServerOpenNewsMsg{})
	play(t, m, SessionMsg{SessionID: session.ID, Msg: newsCategoriesMsg{
		txID:       lastTransaction(t, conn).ID,
		categories: []newsItem{{name: "Lounge", isBundle: true}, {name: "General"}},
	}})
	if m.visibleScreen() != ScreenNews {
		t.Fatalf("screen = %v, want the news", m.visibleScreen())
	}
	return m, session, conn
}

func lastTransaction(t *testing.T, conn *recordingConn) hotline.Transaction {
	t.Helper()
	sent := conn.transactions(t)
	if len(sent) == 0 {
		t.Fatal("nothing was sent")
	}
	return sent[len(sent)-1]
}

func TestNewsFilterTakesSpaceAndEsc(t *testing.T) {
	m, session, conn := newsModel(t)
	before := len(conn.transactions(t))
	for _, key := range []tea.Msg{keyPress("/"), keyPress("g"), keyPress(" ")} {
		play(t, m, key)
	}
	if got := session.newsScreen.list.FilterValue(); got != "g " {
		t.Fatalf("filter = %q, want %q", got, "g ")
	}
	play(t, m, specialKey(tea.KeyEscape))
	if m.visibleScreen() != ScreenNews || session.newsScreen.list.FilterValue() != "" {
		t.Fatalf("esc while filtering: screen %v, filter %q", m.visibleScreen(), session.newsScreen.list.FilterValue())
	}
	if after := len(conn.transactions(t)); after != before {
		t.Fatalf("filtering sent %d requests", after-before)
	}
}

func TestNewsStaysPutWhenTheServerRefuses(t *testing.T) {
	m, session, conn := newsModel(t)
	session.newsScreen.list.Select(1)
	play(t, m, specialKey(tea.KeyEnter))
	request := lastTransaction(t, conn)
	if request.Type != hotline.TranGetNewsArtNameList {
		t.Fatalf("sent %v, want an article list request", request.Type)
	}
	if path := session.newsScreen.GetPath(); len(path) != 0 {
		t.Fatalf("path moved to %q before the server answered", path)
	}
	play(t, m, SessionMsg{SessionID: session.ID, Msg: errorMsg{text: "You can't read that."}})
	settleModal(m)
	play(t, m, specialKey(tea.KeyEscape))
	if path := session.newsScreen.GetPath(); len(path) != 0 || m.visibleScreen() != ScreenNews {
		t.Fatalf("after a refusal: path %q, screen %v", path, m.visibleScreen())
	}

	play(t, m, specialKey(tea.KeyEnter))
	play(t, m, SessionMsg{SessionID: session.ID, Msg: newsArticlesMsg{
		txID:     lastTransaction(t, conn).ID,
		articles: []newsArticleItem{{id: 7, title: "Hello"}},
	}})
	if path := session.newsScreen.GetPath(); !reflect.DeepEqual(path, []string{"General"}) || !session.newsScreen.IsViewingCategory() {
		t.Fatalf("path = %q, want General", path)
	}
	play(t, m, specialKey(tea.KeyEscape))
	play(t, m, SessionMsg{SessionID: session.ID, Msg: newsCategoriesMsg{txID: lastTransaction(t, conn).ID}})
	if path := session.newsScreen.GetPath(); len(path) != 0 {
		t.Fatalf("path after going back = %q", path)
	}
}

func TestReplyFromTheArticleList(t *testing.T) {
	m, session, conn := newsModel(t)
	session.newsScreen.list.Select(1)
	play(t, m, specialKey(tea.KeyEnter))
	play(t, m, SessionMsg{SessionID: session.ID, Msg: newsArticlesMsg{
		txID:     lastTransaction(t, conn).ID,
		articles: []newsArticleItem{{id: 7, title: "Hello"}},
	}})
	play(t, m, ctrlKey('r'))
	if m.visibleScreen() != ScreenNewsArticlePost {
		t.Fatalf("ctrl+r left the screen at %v, want a reply form", m.visibleScreen())
	}
	form := session.newsArticlePostScreen
	if form.parentID != 7 || !reflect.DeepEqual(form.path, []string{"General"}) || !strings.Contains(screenText(m), "Re: Hello") {
		t.Fatalf("reply form = parent %d, path %q:\n%s", form.parentID, form.path, screenText(m))
	}
}

// The bookmarks can change behind an open edit form.
func TestEditingABookmarkSavesThatOne(t *testing.T) {
	a, b := Bookmark{Name: "A", Addr: "a:1"}, Bookmark{Name: "B", Addr: "b:1", Login: "bee", Password: "bpw"}
	c := Bookmark{Name: "C", Addr: "c:1", Password: "cpw"}
	for _, tt := range []struct {
		name   string
		remove int
		want   []Bookmark
	}{
		{"an earlier one deleted", 0, []Bookmark{{Name: "B2", Addr: "b:1", Login: "bee", Password: "bpw"}, c}},
		{"itself deleted", 1, []Bookmark{a, c, {Name: "B2", Addr: "b:1", Login: "bee", Password: "bpw"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := newTestModel(t)
			m.width, m.height = 100, 30
			m.preferencesWriter = func(string, Settings) error { return nil }
			m.prefs.Bookmarks = []Bookmark{a, b, c}
			play(t, m, HomeBookmarksMsg{})
			m.bookmarkScreen.list.Select(1)
			play(t, m, keyPress("e"))
			play(t, m, ctrlKey('k'))
			play(t, m, keyPress("b"))
			m.bookmarkScreen.list.Select(tt.remove)
			play(t, m, keyPress("x"))
			play(t, m, specialKey(tea.KeyRight))
			play(t, m, specialKey(tea.KeyEnter))
			finishPreferenceSaves(t, m)
			play(t, m, specialKey(tea.KeyEscape))
			if m.CurrentScreen() != ScreenJoinServer {
				t.Fatalf("on screen %v, want the form", m.CurrentScreen())
			}
			typeText(t, m, "2")
			play(t, m, specialKey(tea.KeyEnter))
			finishPreferenceSaves(t, m)
			if !slices.Equal(m.prefs.Bookmarks, tt.want) {
				t.Fatalf("bookmarks = %v, want %v", m.prefs.Bookmarks, tt.want)
			}
		})
	}
}

func TestSavingFromTheJoinFormRefreshesTheBookmarkList(t *testing.T) {
	m := newTestModel(t)
	m.width, m.height = 100, 30
	m.preferencesWriter = func(string, Settings) error { return nil }
	m.networkDial = (&rejoinDialer{}).dial
	m.prefs.Bookmarks = []Bookmark{{Name: "A", Addr: "a:1", Login: "me", Password: "old"}}
	play(t, m, HomeBookmarksMsg{})
	play(t, m, keyPress("o"))
	play(t, m, JoinServerConnectMsg{Name: "A", Addr: "a:1", Login: "me", Password: "new", Save: true})
	finishPreferenceSaves(t, m)
	if got := m.bookmarkScreen.list.Items()[0].(bookmarkItem).bookmark; got != m.prefs.Bookmarks[0] || got.Password != "new" {
		t.Fatalf("the list has %v, saved is %v", got, m.prefs.Bookmarks[0])
	}
}

func TestSavingABookmarkUnderAnotherName(t *testing.T) {
	saved := Bookmark{Name: "Server", Addr: "a:5500", Login: "me", Password: "old"}
	for _, tt := range []struct {
		name, as string
		want     []Bookmark
	}{
		{"same name", "Server", []Bookmark{{Name: "Server", Addr: "a:5500", Login: "me", Password: "new"}}},
		{"no name", "", []Bookmark{{Name: "Server", Addr: "a:5500", Login: "me", Password: "new"}}},
		{"new name", "Work", []Bookmark{saved, {Name: "Work", Addr: "a:5500", Login: "me", Password: "new"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			settings := Settings{Bookmarks: []Bookmark{saved}}
			settings.saveBookmark(Bookmark{Name: tt.as, Addr: "a:5500", Login: "me", Password: "new"})
			if !slices.Equal(settings.Bookmarks, tt.want) {
				t.Fatalf("bookmarks = %v, want %v", settings.Bookmarks, tt.want)
			}
		})
	}
}
