package internal

import (
	"context"
	"strings"
	"testing"

	"github.com/jhalter/hotline"
)

type scopedCallback func(context.Context, *hotline.Client, *hotline.Transaction) ([]hotline.Transaction, error)

func TestTransactionCallbackResultsSurviveTabSwitch(t *testing.T) {
	tests := []struct {
		name    string
		handler func(*Model) scopedCallback
		tx      func() *hotline.Transaction
		prepare func(*Model, *ServerSession, *ServerSession)
		assert  func(*testing.T, *Model, *ServerSession, *ServerSession)
	}{
		{
			name:    "files",
			handler: func(m *Model) scopedCallback { return m.HandleGetFileNameList },
			prepare: func(m *Model, origin, _ *ServerSession) { awaitPanel(m, origin, ScreenFiles) },
			tx:      func() *hotline.Transaction { return &hotline.Transaction{} },
			assert: func(t *testing.T, _ *Model, origin, other *ServerSession) {
				t.Helper()
				if origin.filesScreen == nil || origin.CurrentScreen() != ScreenFiles || other.filesScreen != nil {
					t.Fatalf("files routing: origin=%p originScreen=%v other=%p", origin.filesScreen, origin.CurrentScreen(), other.filesScreen)
				}
			},
		},
		{
			name:    "message board",
			handler: func(m *Model) scopedCallback { return m.TranGetMsgs },
			prepare: func(m *Model, origin, _ *ServerSession) { awaitPanel(m, origin, ScreenMessageBoard) },
			tx: func() *hotline.Transaction {
				return &hotline.Transaction{Fields: []hotline.Field{hotline.NewField(hotline.FieldData, []byte("origin board"))}}
			},
			assert: func(t *testing.T, _ *Model, origin, other *ServerSession) {
				t.Helper()
				if origin.messageBoardScreen == nil || origin.CurrentScreen() != ScreenMessageBoard || other.messageBoardScreen != nil {
					t.Fatalf("message-board routing: origin=%p originScreen=%v other=%p", origin.messageBoardScreen, origin.CurrentScreen(), other.messageBoardScreen)
				}
			},
		},
		{
			name:    "user list",
			handler: func(m *Model) scopedCallback { return m.HandleClientGetUserNameList },
			tx: func() *hotline.Transaction {
				return &hotline.Transaction{Fields: []hotline.Field{
					hotline.NewField(hotline.FieldUsernameWithInfo, []byte{0, 1, 0, 2, 0, 0, 0, 1, 'A'}),
				}}
			},
			assert: func(t *testing.T, _ *Model, origin, other *ServerSession) {
				t.Helper()
				if len(origin.userList) != 1 || origin.userList[0].Name != "A" || len(other.userList) != 0 {
					t.Fatalf("user-list routing: origin=%v other=%v", origin.userList, other.userList)
				}
			},
		},
		{
			name:    "news categories",
			handler: func(m *Model) scopedCallback { return m.HandleGetNewsCatNameList },
			prepare: func(m *Model, origin, _ *ServerSession) { awaitPanel(m, origin, ScreenNews) },
			tx:      func() *hotline.Transaction { return &hotline.Transaction{} },
			assert: func(t *testing.T, _ *Model, origin, other *ServerSession) {
				t.Helper()
				if origin.newsScreen == nil || origin.CurrentScreen() != ScreenNews || other.newsScreen != nil {
					t.Fatalf("category routing: origin=%p originScreen=%v other=%p", origin.newsScreen, origin.CurrentScreen(), other.newsScreen)
				}
			},
		},
		{
			name:    "news articles",
			handler: func(m *Model) scopedCallback { return m.HandleGetNewsArtNameList },
			prepare: func(m *Model, origin, _ *ServerSession) { awaitPanel(m, origin, ScreenNews) },
			tx: func() *hotline.Transaction {
				return &hotline.Transaction{Fields: []hotline.Field{
					hotline.NewField(hotline.FieldNewsArtListData, []byte{0, 0, 0, 1, 0, 0, 0, 0, 0, 0}),
				}}
			},
			assert: func(t *testing.T, _ *Model, origin, other *ServerSession) {
				t.Helper()
				if origin.newsScreen == nil || origin.CurrentScreen() != ScreenNews || other.newsScreen != nil {
					t.Fatalf("article-list routing: origin=%p originScreen=%v other=%p", origin.newsScreen, origin.CurrentScreen(), other.newsScreen)
				}
			},
		},
		{
			name:    "news article data",
			handler: func(m *Model) scopedCallback { return m.HandleGetNewsArtData },
			tx: func() *hotline.Transaction {
				return &hotline.Transaction{ID: 5, Fields: []hotline.Field{
					hotline.NewField(hotline.FieldNewsArtTitle, []byte("Origin article")),
					hotline.NewField(hotline.FieldNewsArtPoster, []byte("Alice")),
					hotline.NewField(hotline.FieldNewsArtData, []byte("body")),
					hotline.NewField(hotline.FieldNewsArtDate, make([]byte, 8)),
				}}
			},
			prepare: func(m *Model, origin, other *ServerSession) {
				origin.newsScreen = NewNewsScreen(m)
				origin.PushScreen(ScreenNews)
				origin.pendingArticle = articleRequest{txID: 5, articleID: 42}
				origin.newsScreen.SetPath([]string{"Origin"})
				other.newsScreen = NewNewsScreen(m)
				other.pendingArticle = articleRequest{txID: 5, articleID: 99}
				other.newsScreen.SetPath([]string{"Other"})
			},
			assert: func(t *testing.T, _ *Model, origin, other *ServerSession) {
				t.Helper()
				if origin.newsArticleViewScreen == nil || origin.pendingArticle.articleID != 0 ||
					origin.CurrentScreen() != ScreenNewsArticleView || other.newsArticleViewScreen != nil ||
					other.pendingArticle.articleID != 99 {
					t.Fatalf("article-data routing: originView=%p originPending=%d originScreen=%v otherView=%p otherPending=%d",
						origin.newsArticleViewScreen, origin.pendingArticle.articleID, origin.CurrentScreen(),
						other.newsArticleViewScreen, other.pendingArticle.articleID)
				}
			},
		},
		{
			name:    "accounts",
			handler: func(m *Model) scopedCallback { return m.HandleListUsers },
			prepare: func(m *Model, origin, _ *ServerSession) { awaitPanel(m, origin, ScreenAccounts) },
			tx:      func() *hotline.Transaction { return &hotline.Transaction{} },
			assert: func(t *testing.T, _ *Model, origin, other *ServerSession) {
				t.Helper()
				if origin.accountsScreen == nil || origin.CurrentScreen() != ScreenAccounts || other.accountsScreen != nil {
					t.Fatalf("account routing: origin=%p originScreen=%v other=%p", origin.accountsScreen, origin.CurrentScreen(), other.accountsScreen)
				}
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := newTestModel(t)
			origin := newTestSession("callback-origin")
			other := newTestSession("callback-other")
			origin.serverScreen = NewServerScreen(m)
			other.serverScreen = NewServerScreen(m)
			m.sessions = []*ServerSession{origin, other}
			m.activeSessionIndex = 0
			m.NavigateTo(ScreenServerUI)
			if test.prepare != nil {
				test.prepare(m, origin, other)
			}

			collector := &messageCollector{}
			m.messageSink = collector.send
			callback := m.makeSessionHandler(origin.ID, test.handler(m))
			if _, err := callback(context.Background(), origin.hlClient, test.tx()); err != nil {
				t.Fatalf("callback: %v", err)
			}
			emitted := onlyMessage(t, collector.all())
			scoped, ok := emitted.(SessionMsg)
			if !ok || scoped.SessionID != origin.ID {
				t.Fatalf("emitted %#v, want origin SessionMsg", emitted)
			}

			m.screenHistory = []Screen{ScreenServerUI}
			_ = m.switchToSession(1)
			_, _ = m.Update(scoped)
			if m.activeSession() != other || m.CurrentScreen() != ScreenServerUI {
				t.Fatalf("callback changed active UI: active=%p screen=%v history=%v", m.activeSession(), m.CurrentScreen(), m.screenHistory)
			}
			test.assert(t, m, origin, other)
		})
	}
}

func TestScopedFileInfoWaitsForOriginSession(t *testing.T) {
	m := newTestModel(t)
	origin := newTestSession("file-info-origin")
	other := newTestSession("file-info-other")
	m.sessions = []*ServerSession{origin, other}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	collector := &messageCollector{}
	m.messageSink = collector.send
	callback := m.makeSessionHandler(origin.ID, m.HandleGetFileInfo)
	tx := &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldFileName, []byte("origin.txt")),
		hotline.NewField(hotline.FieldFileComment, []byte("origin-only details")),
	}}

	if _, err := callback(context.Background(), nil, tx); err != nil {
		t.Fatalf("file-info callback: %v", err)
	}
	_ = m.switchToSession(1)
	_, cmd := m.Update(onlyMessage(t, collector.all()).(SessionMsg))
	if cmd != nil || m.CurrentScreen() == ScreenModal || len(origin.deferredModals) != 1 || !origin.hasUnreadActivity {
		t.Fatalf("background file info: cmd=%v screen=%v deferred=%v unread=%v", cmd != nil, m.CurrentScreen(), origin.deferredModals, origin.hasUnreadActivity)
	}

	showCmd := m.switchToSession(0)
	if showCmd == nil || !m.isShowingDeferredSessionModalForSession(origin.ID) ||
		!strings.Contains(m.modalScreen.content, "origin.txt") || !strings.Contains(m.modalScreen.content, "origin-only details") {
		t.Fatalf("origin file-info modal: cmd=%v modal=%#v", showCmd != nil, m.modalScreen)
	}
}

func TestScopedTransactionErrorSurvivesTabSwitch(t *testing.T) {
	m, origin, other, sound, _ := newTwoSessionNotificationModel(t)
	collector := &messageCollector{}
	m.messageSink = collector.send
	callback := m.makeSessionHandler(origin.ID, m.HandleGetFileNameList)
	tx := &hotline.Transaction{
		ErrorCode: 1,
		Fields:    []hotline.Field{hotline.NewField(hotline.FieldError, []byte("origin request failed"))},
	}

	if _, err := callback(context.Background(), nil, tx); err != nil {
		t.Fatalf("error callback: %v", err)
	}
	_ = m.switchToSession(1)
	_, _ = m.Update(onlyMessage(t, collector.all()).(SessionMsg))
	if m.activeSession() != other || len(origin.deferredModals) != 1 || !origin.hasUnreadActivity ||
		m.CurrentScreen() == ScreenModal || len(sound.eventSnapshot()) != 0 {
		t.Fatalf("transaction error routing: active=%p deferred=%v unread=%v screen=%v sound=%v",
			m.activeSession(), origin.deferredModals, origin.hasUnreadActivity, m.CurrentScreen(), sound.eventSnapshot())
	}
}
