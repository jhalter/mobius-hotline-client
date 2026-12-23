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
	session.messageBoardScreen = NewMessageBoardScreen(messageBoardMessage.text, m)
	session.messageBoardScreen.SetUserAccess(session.userAccess)
	m.routeSessionResponseScreen(session, ScreenMessageBoard)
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
	if session.newsScreen == nil {
		session.newsScreen = NewNewsScreen(m)
	}
	session.newsListArrived(newsCategoriesMessage.txID)
	session.newsScreen.SetCategories(newsCategoriesMessage.categories)
	m.routeSessionResponseScreen(session, ScreenNews)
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
	if session.newsScreen == nil {
		session.newsScreen = NewNewsScreen(m)
	}
	session.newsListArrived(newsArticlesMessage.txID)
	session.newsScreen.SetArticles(newsArticlesMessage.articles)
	m.routeSessionResponseScreen(session, ScreenNews)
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
		m.routeSessionResponseScreen(session, ScreenNewsArticleView)
	}
}

func (m *Model) handleNewsNavigateToCategoryMsg(msg NewsNavigateToCategoryMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	return m.queueSend(session, newsListRequest(session, hotline.TranGetNewsArtNameList, msg.Path, "request news articles"))
}

func (m *Model) handleNewsNavigateToBundleMsg(msg NewsNavigateToBundleMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	return m.queueSend(session, newsListRequest(session, hotline.TranGetNewsCatNameList, msg.Path, "request news categories"))
}

// newsListRequest asks for what is at path in the news, its categories or its
// articles, and records the path, so the news screen moves there when the
// list arrives.
func newsListRequest(session *ServerSession, kind hotline.TranType, path []string, action string) outboundTransaction {
	t := hotline.NewTransaction(kind)
	if len(path) > 0 {
		t.Fields = append(t.Fields, hotline.NewField(hotline.FieldNewsPath, encodeNewsPath(path)))
	}
	if session.pendingNewsLists == nil {
		session.pendingNewsLists = make(map[uint32][]string)
	}
	t.ID = session.newRequestID()
	session.pendingNewsLists[t.ID] = slices.Clone(path)
	return outboundTransaction{tran: t, action: action}
}

// newsListArrived moves the news screen to the path a list was asked for.
func (s *ServerSession) newsListArrived(txID uint32) {
	if path, ok := s.pendingNewsLists[txID]; ok {
		delete(s.pendingNewsLists, txID)
		s.newsScreen.SetPath(path)
	}
}

func (m *Model) handleNewsRequestArticleMsg(msg NewsRequestArticleMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	pathBytes := encodeNewsPath(msg.Path)

	articleIDBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(articleIDBytes, msg.ArticleID)

	return m.sendRequest(session, "request article data", hotline.NewTransaction(hotline.TranGetNewsArtData,
		hotline.NewField(hotline.FieldNewsPath, pathBytes),
		hotline.NewField(hotline.FieldNewsArtID, articleIDBytes),
	))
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
		hotline.NewField(hotline.FieldNewsArtTitle, []byte(msg.Subject)),
		hotline.NewField(hotline.FieldNewsArtData, []byte(msg.Body)),
	)

	return m.submit(session, t, "post the article", submission{
		screen:  ScreenNewsArticlePost,
		success: "Article posted",
		list:    ScreenNews,
		refresh: func() []outboundTransaction {
			return []outboundTransaction{newsListRequest(session, hotline.TranGetNewsArtNameList, session.newsScreen.GetPath(), "refetch news articles")}
		},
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
		hotline.NewField(hotline.FieldFileName, []byte(msg.Name)),
	)

	return m.submit(session, t, "create the bundle", submission{
		screen:  ScreenNewsBundleForm,
		success: "Bundle created",
		list:    ScreenNews,
		refresh: func() []outboundTransaction { return []outboundTransaction{refetchNewsCategories(session)} },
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
		hotline.NewField(hotline.FieldNewsCatName, []byte(msg.Name)),
	)

	return m.submit(session, t, "create the category", submission{
		screen:  ScreenNewsCategoryForm,
		success: "Category created",
		list:    ScreenNews,
		refresh: func() []outboundTransaction { return []outboundTransaction{refetchNewsCategories(session)} },
	})
}

// refetchNewsCategories requests the categories at the news screen's path.
func refetchNewsCategories(session *ServerSession) outboundTransaction {
	return newsListRequest(session, hotline.TranGetNewsCatNameList, session.newsScreen.GetPath(), "refetch news categories")
}

func (m *Model) handleLegacyNewsPostedMsg(msg LegacyNewsPostedMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Create and send the transaction
	t := hotline.NewTransaction(hotline.TranOldPostNews,
		hotline.NewField(hotline.FieldData, []byte(msg.Content)),
	)

	return m.submit(session, t, "post the message", submission{
		screen:  ScreenLegacyNewsPost,
		success: "Posted",
		list:    ScreenMessageBoard,
		refresh: func() []outboundTransaction {
			return []outboundTransaction{{tran: hotline.NewTransaction(hotline.TranGetMsgs), action: "refresh message board"}}
		},
	})
}

func (m *Model) handleServerOpenNewsMsg() tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Request threaded news - create fresh screen (handler will initialize when response arrives)
	session.newsScreen = NewNewsScreen(m)
	clear(session.pendingNewsLists)
	return m.queueSend(session, newsListRequest(session, hotline.TranGetNewsCatNameList, nil, "request news categories"))
}

func (m *Model) handleServerOpenMessageBoardMsg() tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Request messageboard
	return m.sendRequest(session, "request message board", hotline.NewTransaction(hotline.TranGetMsgs))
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
