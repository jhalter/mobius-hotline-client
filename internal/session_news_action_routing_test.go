package internal

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
)

type sessionNewsActionSpec struct {
	screen Screen
	msg    tea.Msg
}

func sessionNewsActionSpecs() []sessionNewsActionSpec {
	return []sessionNewsActionSpec{
		{ScreenNews, NewsCancelledMsg{}},
		{ScreenNews, NewsNavigateToCategoryMsg{}},
		{ScreenNews, NewsNavigateToBundleMsg{}},
		{ScreenNews, NewsRequestArticleMsg{}},
		{ScreenNews, NewsPostArticleMsg{}},
		{ScreenNews, NewsCreateBundleMsg{}},
		{ScreenNews, NewsCreateCategoryMsg{}},
		{ScreenNewsArticlePost, NewsArticlePostedMsg{}},
		{ScreenNewsArticlePost, NewsArticlePostCancelledMsg{}},
		{ScreenNewsArticleView, NewsArticleViewCancelledMsg{}},
		{ScreenNewsArticleView, NewsArticleViewReplyMsg{}},
		{ScreenNewsBundleForm, NewsBundleCreatedMsg{}},
		{ScreenNewsBundleForm, NewsBundleFormCancelledMsg{}},
		{ScreenNewsCategoryForm, NewsCategoryCreatedMsg{}},
		{ScreenNewsCategoryForm, NewsCategoryFormCancelledMsg{}},
		{ScreenLegacyNewsPost, LegacyNewsPostedMsg{}},
		{ScreenLegacyNewsPost, LegacyNewsPostCancelledMsg{}},
		{ScreenAccounts, AccountsCancelledMsg{}},
	}
}

func TestSessionNewsActionMessagesAreRootRegistered(t *testing.T) {
	m := newTestModel(t)

	for _, action := range sessionNewsActionSpecs() {
		actionType := reflect.TypeOf(action.msg)
		if handler, ok := m.msgHandlers[actionType]; !ok || handler == nil {
			t.Errorf("%v is not registered with the root model", actionType)
		}
	}
}

func TestSessionNewsActionMessagesIgnoreStaleSources(t *testing.T) {
	for _, action := range sessionNewsActionSpecs() {
		t.Run(reflect.TypeOf(action.msg).Name(), func(t *testing.T) {
			m := newTestModel(t)
			m.registerSessionNewsActionHandlers()
			session := newTestSession("stale")
			conn := attachRecordingClient(m, session)
			session.newsScreen = NewNewsScreen(m)
			session.newsScreen.SetPath([]string{"General"})
			session.newsArticlePostScreen, _ = NewNewsArticlePostScreen([]string{"General"}, 1, "Subject", m)
			session.newsArticleViewScreen = NewNewsArticleViewScreen(1, "Subject", "Alice", [8]byte{}, "Body", []string{"General"}, m)
			session.newsBundleFormScreen, _ = NewNewsBundleFormScreen([]string{"General"}, m)
			session.newsCategoryFormScreen, _ = NewNewsCategoryFormScreen([]string{"General"}, m)
			session.legacyNewsPostScreen, _ = NewLegacyNewsPostScreen(m)
			session.accountsScreen = NewAccountsScreen(nil, session.userAccess, m)
			session.screenHistory = []Screen{ScreenServerUI, action.screen}
			m.sessions = []*ServerSession{session}
			m.activeSessionIndex = 0
			m.screenHistory = []Screen{ScreenHome, ScreenSettings}

			beforeModelHistory := append([]Screen(nil), m.screenHistory...)
			beforeSessionHistory := append([]Screen(nil), session.screenHistory...)
			beforeArticlePost := session.newsArticlePostScreen
			beforeBundleForm := session.newsBundleFormScreen
			beforeCategoryForm := session.newsCategoryFormScreen

			_, cmd := m.Update(action.msg)

			if cmd != nil {
				t.Fatalf("stale %T returned a command", action.msg)
			}
			if !reflect.DeepEqual(m.screenHistory, beforeModelHistory) {
				t.Fatalf("stale %T changed model history from %v to %v", action.msg, beforeModelHistory, m.screenHistory)
			}
			if !reflect.DeepEqual(session.screenHistory, beforeSessionHistory) {
				t.Fatalf("stale %T changed session history from %v to %v", action.msg, beforeSessionHistory, session.screenHistory)
			}
			if session.newsArticlePostScreen != beforeArticlePost ||
				session.newsBundleFormScreen != beforeBundleForm ||
				session.newsCategoryFormScreen != beforeCategoryForm {
				t.Fatalf("stale %T replaced a session form", action.msg)
			}
			if got := conn.buffer.Len(); got != 0 {
				t.Fatalf("stale %T wrote %d network bytes", action.msg, got)
			}
		})
	}
}

func TestSessionNewsActionsOnlyMutateActiveSession(t *testing.T) {
	t.Run("open article post", func(t *testing.T) {
		m := newTestModel(t)
		m.registerSessionNewsActionHandlers()
		inactive := newTestSession("inactive")
		active := newTestSession("active")
		inactive.newsScreen = NewNewsScreen(m)
		active.newsScreen = NewNewsScreen(m)
		inactive.newsScreen.SetPath([]string{"Inactive"})
		active.newsScreen.SetPath([]string{"Active"})
		inactive.screenHistory = []Screen{ScreenServerUI, ScreenNews}
		active.screenHistory = []Screen{ScreenServerUI, ScreenNews}
		m.sessions = []*ServerSession{inactive, active}
		m.activeSessionIndex = 1
		m.screenHistory = []Screen{ScreenHome, ScreenNews}

		_, cmd := m.Update(NewsPostArticleMsg{ParentID: 7, Subject: "Subject"})

		if cmd == nil {
			t.Fatal("opening article post did not preserve the form initialization command")
		}
		if inactive.newsArticlePostScreen != nil {
			t.Fatal("inactive session received an article post screen")
		}
		if !reflect.DeepEqual(inactive.screenHistory, []Screen{ScreenServerUI, ScreenNews}) {
			t.Fatalf("inactive history = %v", inactive.screenHistory)
		}
		if active.newsArticlePostScreen == nil || !reflect.DeepEqual(active.newsArticlePostScreen.path, []string{"Active"}) {
			t.Fatalf("active article post screen = %#v", active.newsArticlePostScreen)
		}
		if active.CurrentScreen() != ScreenNewsArticlePost || m.CurrentScreen() != ScreenNewsArticlePost {
			t.Fatalf("article post navigation: model=%v active=%v", m.screenHistory, active.screenHistory)
		}
	})

	t.Run("cancel accounts", func(t *testing.T) {
		m := newTestModel(t)
		m.registerSessionNewsActionHandlers()
		inactive := newTestSession("inactive")
		active := newTestSession("active")
		inactive.screenHistory = []Screen{ScreenServerUI, ScreenAccounts}
		active.screenHistory = []Screen{ScreenServerUI, ScreenAccounts}
		m.sessions = []*ServerSession{inactive, active}
		m.activeSessionIndex = 1
		m.screenHistory = []Screen{ScreenHome, ScreenAccounts}

		_, cmd := m.Update(AccountsCancelledMsg{})

		if cmd != nil {
			t.Fatal("accounts cancellation returned a command")
		}
		if !reflect.DeepEqual(inactive.screenHistory, []Screen{ScreenServerUI, ScreenAccounts}) {
			t.Fatalf("inactive history = %v", inactive.screenHistory)
		}
		if active.CurrentScreen() != ScreenServerUI || m.CurrentScreen() != ScreenHome {
			t.Fatalf("accounts cancellation: model=%v active=%v", m.screenHistory, active.screenHistory)
		}
	})
}

func TestSessionNewsActionAdaptersPreserveFormCommands(t *testing.T) {
	tests := []struct {
		name       string
		screen     Screen
		action     tea.Msg
		wantScreen Screen
	}{
		{"article post", ScreenNews, NewsPostArticleMsg{}, ScreenNewsArticlePost},
		{"bundle form", ScreenNews, NewsCreateBundleMsg{}, ScreenNewsBundleForm},
		{"category form", ScreenNews, NewsCreateCategoryMsg{}, ScreenNewsCategoryForm},
		{"article reply", ScreenNewsArticleView, NewsArticleViewReplyMsg{}, ScreenNewsArticlePost},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := newTestModel(t)
			m.registerSessionNewsActionHandlers()
			session := newTestSession("commands")
			session.newsScreen = NewNewsScreen(m)
			session.newsScreen.SetPath([]string{"General"})
			session.screenHistory = []Screen{ScreenServerUI, test.screen}
			m.sessions = []*ServerSession{session}
			m.activeSessionIndex = 0
			m.screenHistory = []Screen{ScreenHome, test.screen}

			_, cmd := m.Update(test.action)

			if cmd == nil {
				t.Fatal("form action did not return its initialization command")
			}
			if got := m.CurrentScreen(); got != test.wantScreen {
				t.Fatalf("current screen = %v, want %v", got, test.wantScreen)
			}
		})
	}
}
