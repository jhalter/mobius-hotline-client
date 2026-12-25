package internal

import (
	"encoding/binary"
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

func (m *Model) handleNewNewsMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.activeSession() != nil && m.soundPlayer != nil {
		m.soundPlayer.PlayAsync(SoundNewNews)
	}
	return m, nil
}

func (m *Model) handleMessageBoardMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	m.reduceMessageBoardMessage(session, msg.(messageBoardMsg))
	return m, nil
}

func (m *Model) reduceMessageBoardMessage(session *ServerSession, messageBoardMessage messageBoardMsg) {
	if session == nil {
		return
	}
	if _, ok := m.panelAnswered(session, messageBoardMessage.txID); ok {
		session.messageBoardScreen.SetContent(messageBoardMessage.text)
	}
}

func (m *Model) handleNewsCategoriesMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	m.reduceNewsCategoriesMessage(session, msg.(newsCategoriesMsg))
	return m, nil
}

func (m *Model) reduceNewsCategoriesMessage(session *ServerSession, newsCategoriesMessage newsCategoriesMsg) {
	if session == nil {
		return
	}
	request, ok := m.panelAnswered(session, newsCategoriesMessage.txID)
	if !ok {
		return
	}
	session.leaveNewsPath(request.path)
	session.newsScreen.SetPath(request.path)
	session.newsScreen.SetCategories(newsCategoriesMessage.categories)
}

func (m *Model) handleNewsArticlesMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	m.reduceNewsArticlesMessage(session, msg.(newsArticlesMsg))
	return m, nil
}

func (m *Model) reduceNewsArticlesMessage(session *ServerSession, newsArticlesMessage newsArticlesMsg) {
	if session == nil {
		return
	}
	request, ok := m.panelAnswered(session, newsArticlesMessage.txID)
	if !ok {
		return
	}
	session.leaveNewsPath(request.path)
	session.newsScreen.SetPath(request.path)
	session.newsScreen.SetArticles(newsArticlesMessage.articles)
	if session.pendingArticle.txID != 0 {
		session.newsScreen.setLoading(true) // the list was only refreshed
	}
}

// leaveNewsPath forgets the article being opened if the news goes to another
// path, so it doesn't open there.
func (s *ServerSession) leaveNewsPath(to []string) {
	if !slices.Equal(s.newsScreen.GetPath(), to) {
		s.pendingArticle = articleRequest{}
	}
}

func (m *Model) handleNewsArticleDataMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	m.reduceNewsArticleDataMessage(session, msg.(newsArticleDataMsg))
	return m, nil
}

func (m *Model) reduceNewsArticleDataMessage(session *ServerSession, newsArticleData newsArticleDataMsg) {
	if session == nil {
		return
	}
	// Only the article asked for last opens, and only from the news: the
	// user may have gone on to something else.
	request := session.pendingArticle
	if session.newsScreen == nil || request.txID == 0 || request.txID != newsArticleData.txID {
		return
	}
	session.pendingArticle = articleRequest{}
	session.newsScreen.setLoading(false)
	if session.CurrentScreen() != ScreenNews {
		return
	}
	session.newsArticleViewScreen = NewNewsArticleViewScreen(
		request.articleID,
		newsArticleData.article.Title,
		newsArticleData.article.Poster,
		newsArticleData.article.Date,
		newsArticleData.article.Data,
		request.path,
		m,
	)
	session.newsArticleViewScreen.SetUserAccess(session.userAccess)
	m.routeSessionResponseScreen(session, ScreenNewsArticleView)
}

// articleRequest is a news article waiting for the server.
type articleRequest struct {
	txID      uint32
	articleID uint32
	path      []string
	// anyFormat is set once the server refused the article in the usual
	// format, and it was asked for without one.
	anyFormat bool
}

func (m *Model) handleNewsNavigateToCategoryMsg(msg NewsNavigateToCategoryMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	return m.requestNewsList(session, hotline.TranGetNewsArtNameList, msg.Path, "request news articles")
}

func (m *Model) handleNewsNavigateToBundleMsg(msg NewsNavigateToBundleMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	if news := session.newsScreen; news != nil && len(msg.Path) < len(news.GetPath()) &&
		(news.parentRefused || session.newsGoingUp()) {
		// The level above isn't coming, or not soon: leave the news instead.
		m.PopScreen()
		return nil
	}
	return m.requestNewsList(session, hotline.TranGetNewsCatNameList, msg.Path, "request news categories")
}

// newsGoingUp reports whether the news is waiting for the level above. A
// refresh sent before going down a level doesn't count: its answer is ignored.
func (s *ServerSession) newsGoingUp() bool {
	for _, request := range s.panelRequests {
		if request.screen == ScreenNews && s.showsPanel(request) && !request.stale() && len(request.path) < len(s.newsScreen.GetPath()) {
			return true
		}
	}
	return false
}

// requestNewsList asks for what is at path in the news, its categories or
// its articles.
func (m *Model) requestNewsList(session *ServerSession, kind hotline.TranType, path []string, action string) tea.Cmd {
	if session.newsScreen != nil {
		session.leaveNewsPath(path)
	}
	t := hotline.NewTransaction(kind)
	if len(path) > 0 {
		t.Fields = append(t.Fields, hotline.NewField(hotline.FieldNewsPath, encodeNewsPath(path)))
	}
	return m.requestPanel(session, ScreenNews, t, path, action)
}

func (m *Model) handleNewsRequestArticleMsg(msg NewsRequestArticleMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	return m.requestArticle(session, articleRequest{articleID: msg.ArticleID, path: msg.Path})
}

// requestArticle asks for a news article. Hotline Server 1.9.1 only gives an
// article to a request that names the format it was posted in. Ours had none
// up to v0.10.0, so an article that is refused is asked for again without one.
func (m *Model) requestArticle(session *ServerSession, request articleRequest) tea.Cmd {
	articleIDBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(articleIDBytes, request.articleID)

	t := hotline.NewTransaction(hotline.TranGetNewsArtData,
		hotline.NewField(hotline.FieldNewsPath, encodeNewsPath(request.path)),
		hotline.NewField(hotline.FieldNewsArtID, articleIDBytes),
	)
	if !request.anyFormat {
		t.Fields = append(t.Fields, hotline.NewField(hotline.FieldNewsArtDataFlav, []byte(hotline.NewsFlavor)))
	}
	t.ID = session.newRequestID()
	request.txID = t.ID
	session.pendingArticle = request
	session.newsScreen.setLoading(true)
	return m.sendRequest(session, "request article data", t)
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

// News form screen handlers

func (m *Model) handleNewsArticlePostedMsg(msg NewsArticlePostedMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Create transaction with all required fields
	pathBytes := encodeNewsPath(msg.Path)

	// Parent article ID: 0 for new post, or stored ID for replies
	parentIDBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(parentIDBytes, msg.ParentID)

	t := hotline.NewTransaction(hotline.TranPostNewsArt,
		hotline.NewField(hotline.FieldNewsPath, pathBytes),
		hotline.NewField(hotline.FieldNewsArtID, parentIDBytes),
		hotline.NewField(hotline.FieldNewsArtTitle, session.encoding.encode(msg.Subject)),
		hotline.NewField(hotline.FieldNewsArtFlags, []byte{0, 0}),
		// Without its format, the original clients can't open the article.
		hotline.NewField(hotline.FieldNewsArtDataFlav, []byte(hotline.NewsFlavor)),
		hotline.NewField(hotline.FieldNewsArtData, session.encoding.encode(msg.Body)),
	)

	return m.submit(session, t, "post the article", submission{
		screen:  ScreenNewsArticlePost,
		success: "Article posted",
		list:    ScreenNews,
		refresh: m.refreshNews(session, hotline.TranGetNewsArtNameList, msg.Path),
	})
}

func (m *Model) handleNewsBundleCreatedMsg(msg NewsBundleCreatedMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Create bundle at current location
	pathBytes := encodeNewsPath(msg.Path)

	t := hotline.NewTransaction(hotline.TranNewNewsFldr,
		hotline.NewField(hotline.FieldNewsPath, pathBytes),
		hotline.NewField(hotline.FieldFileName, session.encoding.encode(msg.Name)),
	)

	return m.submit(session, t, "create the bundle", submission{
		screen:  ScreenNewsBundleForm,
		success: "Bundle created",
		list:    ScreenNews,
		refresh: m.refreshNews(session, hotline.TranGetNewsCatNameList, msg.Path),
	})
}

func (m *Model) handleNewsCategoryCreatedMsg(msg NewsCategoryCreatedMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Create category at current location
	pathBytes := encodeNewsPath(msg.Path)

	t := hotline.NewTransaction(hotline.TranNewNewsCat,
		hotline.NewField(hotline.FieldNewsPath, pathBytes),
		hotline.NewField(hotline.FieldNewsCatName, session.encoding.encode(msg.Name)),
	)

	return m.submit(session, t, "create the category", submission{
		screen:  ScreenNewsCategoryForm,
		success: "Category created",
		list:    ScreenNews,
		refresh: m.refreshNews(session, hotline.TranGetNewsCatNameList, msg.Path),
	})
}

// refreshNews asks again for the list at path, if the news is still there.
func (m *Model) refreshNews(session *ServerSession, kind hotline.TranType, path []string) func() tea.Cmd {
	return func() tea.Cmd {
		if !slices.Equal(session.newsScreen.GetPath(), path) {
			return nil
		}
		return m.requestNewsList(session, kind, path, "refresh the news")
	}
}

func (m *Model) handleLegacyNewsPostedMsg(msg LegacyNewsPostedMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Create and send the transaction
	t := hotline.NewTransaction(hotline.TranOldPostNews,
		hotline.NewField(hotline.FieldData, session.encoding.encode(msg.Content)),
	)

	return m.submit(session, t, "post the message", submission{
		screen:  ScreenLegacyNewsPost,
		success: "Posted",
		list:    ScreenMessageBoard,
		refresh: func() tea.Cmd {
			return m.requestPanel(session, ScreenMessageBoard, hotline.NewTransaction(hotline.TranGetMsgs), nil, "refresh message board")
		},
	})
}

func (m *Model) handleServerOpenNewsMsg() tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	session.newsScreen = NewNewsScreen(m)
	session.pendingArticle = articleRequest{} // of an earlier visit
	session.newsScreen.SetUserAccess(session.userAccess)
	m.PushScreen(ScreenNews)
	return m.requestNewsList(session, hotline.TranGetNewsCatNameList, nil, "request news categories")
}

func (m *Model) handleServerOpenMessageBoardMsg() tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	session.messageBoardScreen = NewMessageBoardScreen("", m)
	session.messageBoardScreen.SetUserAccess(session.userAccess)
	m.PushScreen(ScreenMessageBoard)
	return m.requestPanel(session, ScreenMessageBoard, hotline.NewTransaction(hotline.TranGetMsgs), nil, "request message board")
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
