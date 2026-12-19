package internal

import (
	"encoding/binary"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/mobius/hotline"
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
	pathBytes := encodeNewsPath(msg.Path)
	return m.sendRequest(session, "request news articles", hotline.NewTransaction(
		hotline.TranGetNewsArtNameList,
		[2]byte{},
		hotline.NewField(hotline.FieldNewsPath, pathBytes),
	))
}

func (m *Model) handleNewsNavigateToBundleMsg(msg NewsNavigateToBundleMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	var fields []hotline.Field
	if len(msg.Path) > 0 {
		pathBytes := encodeNewsPath(msg.Path)
		fields = append(fields, hotline.NewField(hotline.FieldNewsPath, pathBytes))
	}
	return m.sendRequest(session, "request news categories", hotline.NewTransaction(hotline.TranGetNewsCatNameList, [2]byte{}, fields...))
}

func (m *Model) handleNewsRequestArticleMsg(msg NewsRequestArticleMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	pathBytes := encodeNewsPath(msg.Path)

	articleIDBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(articleIDBytes, msg.ArticleID)

	return m.sendRequest(session, "request article data", hotline.NewTransaction(
		hotline.TranGetNewsArtData,
		[2]byte{},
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

	t := hotline.NewTransaction(
		hotline.TranPostNewsArt,
		[2]byte{},
		hotline.NewField(hotline.FieldNewsPath, pathBytes),
		hotline.NewField(hotline.FieldNewsArtID, parentIDBytes),
		hotline.NewField(hotline.FieldNewsArtTitle, []byte(msg.Subject)),
		hotline.NewField(hotline.FieldNewsArtData, []byte(msg.Body)),
	)

	m.PopScreen()

	// Refetch the article list to show the new post. The outbox sends the
	// refetch after the post.
	refetchPathBytes := encodeNewsPath(session.newsScreen.GetPath())
	return m.queueSend(session,
		outboundTransaction{tran: t, action: "post news article"},
		outboundTransaction{
			tran: hotline.NewTransaction(
				hotline.TranGetNewsArtNameList,
				[2]byte{},
				hotline.NewField(hotline.FieldNewsPath, refetchPathBytes),
			),
			action: "refetch news articles",
		},
	)
}

func (m *Model) handleNewsBundleCreatedMsg(msg NewsBundleCreatedMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Create bundle at current location
	pathBytes := encodeNewsPath(msg.Path)

	t := hotline.NewTransaction(
		hotline.TranNewNewsFldr,
		[2]byte{},
		hotline.NewField(hotline.FieldNewsPath, pathBytes),
		hotline.NewField(hotline.FieldFileName, []byte(msg.Name)),
	)

	m.PopScreen()

	// Refetch current location
	return m.queueSend(session,
		outboundTransaction{tran: t, action: "create news bundle"},
		m.refetchNewsCategories(session),
	)
}

func (m *Model) handleNewsCategoryCreatedMsg(msg NewsCategoryCreatedMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Create category at current location
	pathBytes := encodeNewsPath(msg.Path)

	t := hotline.NewTransaction(
		hotline.TranNewNewsCat,
		[2]byte{},
		hotline.NewField(hotline.FieldNewsPath, pathBytes),
		hotline.NewField(hotline.FieldNewsCatName, []byte(msg.Name)),
	)

	m.PopScreen()

	// Refetch current location
	return m.queueSend(session,
		outboundTransaction{tran: t, action: "create news category"},
		m.refetchNewsCategories(session),
	)
}

// refetchNewsCategories requests the categories at the news screen's path.
func (m *Model) refetchNewsCategories(session *ServerSession) outboundTransaction {
	return outboundTransaction{
		tran: hotline.NewTransaction(
			hotline.TranGetNewsCatNameList,
			[2]byte{},
			hotline.NewField(hotline.FieldNewsPath, encodeNewsPath(session.newsScreen.GetPath())),
		),
		action: "refetch news categories",
	}
}

func (m *Model) handleLegacyNewsPostedMsg(msg LegacyNewsPostedMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Create and send the transaction
	t := hotline.NewTransaction(
		hotline.TranOldPostNews,
		[2]byte{},
		hotline.NewField(hotline.FieldData, []byte(msg.Content)),
	)

	m.PopScreen()

	// Post, then refresh the message board content.
	return m.queueSend(session,
		outboundTransaction{tran: t, action: "post news"},
		outboundTransaction{tran: hotline.NewTransaction(hotline.TranGetMsgs, [2]byte{}), action: "refresh message board"},
	)
}
func (m *Model) handleServerOpenNewsMsg() tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Request threaded news - create fresh screen (handler will initialize when response arrives)
	session.newsScreen = NewNewsScreen(m)
	return m.sendRequest(session, "request news categories", hotline.NewTransaction(hotline.TranGetNewsCatNameList, [2]byte{}))
}

func (m *Model) handleServerOpenMessageBoardMsg() tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Request messageboard
	return m.sendRequest(session, "request message board", hotline.NewTransaction(hotline.TranGetMsgs, [2]byte{}))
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
