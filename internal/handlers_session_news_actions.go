package internal

import tea "charm.land/bubbletea/v2"

// registerSessionNewsActionHandlers routes visible news and accounts screen
// actions through the root update loop. The guarded registrations reject stale
// messages emitted by screens that are no longer current.
func (m *Model) registerSessionNewsActionHandlers() {
	m.registerScreenActionHandler(ScreenNews, NewsCancelledMsg{}, m.handleNewsCancelledAction)
	m.registerScreenActionHandler(ScreenNews, NewsNavigateToCategoryMsg{}, m.handleNewsNavigateToCategoryAction)
	m.registerScreenActionHandler(ScreenNews, NewsNavigateToBundleMsg{}, m.handleNewsNavigateToBundleAction)
	m.registerScreenActionHandler(ScreenNews, NewsRequestArticleMsg{}, m.handleNewsRequestArticleAction)
	m.registerScreenActionHandler(ScreenNews, NewsPostArticleMsg{}, m.handleNewsPostArticleAction)
	m.registerScreenActionHandler(ScreenNews, NewsCreateBundleMsg{}, m.handleNewsCreateBundleAction)
	m.registerScreenActionHandler(ScreenNews, NewsCreateCategoryMsg{}, m.handleNewsCreateCategoryAction)

	m.registerScreenActionHandler(ScreenNewsArticlePost, NewsArticlePostedMsg{}, m.handleNewsArticlePostedAction)
	m.registerScreenActionHandler(ScreenNewsArticlePost, NewsArticlePostCancelledMsg{}, m.handleNewsArticlePostCancelledAction)

	m.registerScreenActionHandler(ScreenNewsArticleView, NewsArticleViewCancelledMsg{}, m.handleNewsArticleViewCancelledAction)
	m.registerScreenActionHandler(ScreenNewsArticleView, NewsArticleViewReplyMsg{}, m.handleNewsArticleViewReplyAction)

	m.registerScreenActionHandler(ScreenNewsBundleForm, NewsBundleCreatedMsg{}, m.handleNewsBundleCreatedAction)
	m.registerScreenActionHandler(ScreenNewsBundleForm, NewsBundleFormCancelledMsg{}, m.handleNewsBundleFormCancelledAction)

	m.registerScreenActionHandler(ScreenNewsCategoryForm, NewsCategoryCreatedMsg{}, m.handleNewsCategoryCreatedAction)
	m.registerScreenActionHandler(ScreenNewsCategoryForm, NewsCategoryFormCancelledMsg{}, m.handleNewsCategoryFormCancelledAction)

	m.registerScreenActionHandler(ScreenLegacyNewsPost, LegacyNewsPostedMsg{}, m.handleLegacyNewsPostedAction)
	m.registerScreenActionHandler(ScreenLegacyNewsPost, LegacyNewsPostCancelledMsg{}, m.handleLegacyNewsPostCancelledAction)

	m.registerScreenActionHandler(ScreenAccounts, AccountsCancelledMsg{}, m.handleAccountsCancelledAction)
}

func (m *Model) handleNewsCancelledAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}

func (m *Model) handleNewsNavigateToCategoryAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.handleNewsNavigateToCategoryMsg(msg.(NewsNavigateToCategoryMsg))
	return m, nil
}

func (m *Model) handleNewsNavigateToBundleAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.handleNewsNavigateToBundleMsg(msg.(NewsNavigateToBundleMsg))
	return m, nil
}

func (m *Model) handleNewsRequestArticleAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.handleNewsRequestArticleMsg(msg.(NewsRequestArticleMsg))
	return m, nil
}

func (m *Model) handleNewsPostArticleAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleNewsPostArticleMsg(msg.(NewsPostArticleMsg))
}

func (m *Model) handleNewsCreateBundleAction(tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleNewsCreateBundleMsg()
}

func (m *Model) handleNewsCreateCategoryAction(tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleNewsCreateCategoryMsg()
}

func (m *Model) handleNewsArticlePostedAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.handleNewsArticlePostedMsg(msg.(NewsArticlePostedMsg))
	return m, nil
}

func (m *Model) handleNewsArticlePostCancelledAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}

func (m *Model) handleNewsArticleViewCancelledAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}

func (m *Model) handleNewsArticleViewReplyAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleNewsArticleViewReplyMsg(msg.(NewsArticleViewReplyMsg))
}

func (m *Model) handleNewsBundleCreatedAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.handleNewsBundleCreatedMsg(msg.(NewsBundleCreatedMsg))
	return m, nil
}

func (m *Model) handleNewsBundleFormCancelledAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}

func (m *Model) handleNewsCategoryCreatedAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.handleNewsCategoryCreatedMsg(msg.(NewsCategoryCreatedMsg))
	return m, nil
}

func (m *Model) handleNewsCategoryFormCancelledAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}

func (m *Model) handleLegacyNewsPostedAction(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.handleLegacyNewsPostedMsg(msg.(LegacyNewsPostedMsg))
	return m, nil
}

func (m *Model) handleLegacyNewsPostCancelledAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}

func (m *Model) handleAccountsCancelledAction(tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}
