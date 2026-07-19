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
