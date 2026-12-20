package internal

// globalScreenDescriptor binds a global screen ID to the Model field that
// owns its screen model. Getters explicitly check concrete pointers before
// converting them to ScreenModel so a missing screen is returned as a truly
// nil interface.
type globalScreenDescriptor struct {
	screen Screen
	get    func(*Model) ScreenModel
}

// sessionScreenDescriptor binds a session-owned screen ID to the
// ServerSession field that owns its screen model.
type sessionScreenDescriptor struct {
	screen Screen
	get    func(*ServerSession) ScreenModel
}

var globalScreenRegistry = [...]globalScreenDescriptor{
	{ScreenHome, func(m *Model) ScreenModel {
		if m.homeScreen == nil {
			return nil
		}
		return m.homeScreen
	}},
	{ScreenJoinServer, func(m *Model) ScreenModel {
		if m.joinServerScreen == nil {
			return nil
		}
		return m.joinServerScreen
	}},
	{ScreenBookmarks, func(m *Model) ScreenModel {
		if m.bookmarkScreen == nil {
			return nil
		}
		return m.bookmarkScreen
	}},
	{ScreenTracker, func(m *Model) ScreenModel {
		if m.trackerScreen == nil {
			return nil
		}
		return m.trackerScreen
	}},
	{ScreenSettings, func(m *Model) ScreenModel {
		if m.settingsScreen == nil {
			return nil
		}
		return m.settingsScreen
	}},
	{ScreenLogs, func(m *Model) ScreenModel {
		if m.logsScreen == nil {
			return nil
		}
		return m.logsScreen
	}},
	{ScreenModal, func(m *Model) ScreenModel {
		if m.modalScreen == nil {
			return nil
		}
		return m.modalScreen
	}},
	{ScreenTasks, func(m *Model) ScreenModel {
		if m.tasksScreen == nil {
			return nil
		}
		return m.tasksScreen
	}},
	{ScreenFilePicker, func(m *Model) ScreenModel {
		if m.filePickerScreen == nil {
			return nil
		}
		return m.filePickerScreen
	}},
	{ScreenLoading, func(m *Model) ScreenModel {
		if m.loadingScreen == nil {
			return nil
		}
		return m.loadingScreen
	}},
	{ScreenQuickMenu, func(m *Model) ScreenModel {
		if m.quickMenuScreen == nil {
			return nil
		}
		return m.quickMenuScreen
	}},
}

var sessionScreenRegistry = [...]sessionScreenDescriptor{
	{ScreenServerUI, func(s *ServerSession) ScreenModel {
		if s.serverScreen == nil {
			return nil
		}
		return s.serverScreen
	}},
	{ScreenNews, func(s *ServerSession) ScreenModel {
		if s.newsScreen == nil {
			return nil
		}
		return s.newsScreen
	}},
	{ScreenNewsArticlePost, func(s *ServerSession) ScreenModel {
		if s.newsArticlePostScreen == nil {
			return nil
		}
		return s.newsArticlePostScreen
	}},
	{ScreenNewsArticleView, func(s *ServerSession) ScreenModel {
		if s.newsArticleViewScreen == nil {
			return nil
		}
		return s.newsArticleViewScreen
	}},
	{ScreenNewsBundleForm, func(s *ServerSession) ScreenModel {
		if s.newsBundleFormScreen == nil {
			return nil
		}
		return s.newsBundleFormScreen
	}},
	{ScreenNewsCategoryForm, func(s *ServerSession) ScreenModel {
		if s.newsCategoryFormScreen == nil {
			return nil
		}
		return s.newsCategoryFormScreen
	}},
	{ScreenLegacyNewsPost, func(s *ServerSession) ScreenModel {
		if s.legacyNewsPostScreen == nil {
			return nil
		}
		return s.legacyNewsPostScreen
	}},
	{ScreenMessageBoard, func(s *ServerSession) ScreenModel {
		if s.messageBoardScreen == nil {
			return nil
		}
		return s.messageBoardScreen
	}},
	{ScreenFiles, func(s *ServerSession) ScreenModel {
		if s.filesScreen == nil {
			return nil
		}
		return s.filesScreen
	}},
	{ScreenAccounts, func(s *ServerSession) ScreenModel {
		if s.accountsScreen == nil {
			return nil
		}
		return s.accountsScreen
	}},
	{ScreenAccountEdit, func(s *ServerSession) ScreenModel {
		if s.accountEditScreen == nil {
			return nil
		}
		return s.accountEditScreen
	}},
	{ScreenComposeMessage, func(s *ServerSession) ScreenModel {
		if s.composeMessageScreen == nil {
			return nil
		}
		return s.composeMessageScreen
	}},
	{ScreenQuickview, func(s *ServerSession) ScreenModel {
		if s.quickviewScreen == nil {
			return nil
		}
		return s.quickviewScreen
	}},
	{ScreenChatInvite, func(s *ServerSession) ScreenModel {
		if s.chatInviteScreen == nil {
			return nil
		}
		return s.chatInviteScreen
	}},
	{ScreenChatSubject, func(s *ServerSession) ScreenModel {
		if s.chatSubjectScreen == nil {
			return nil
		}
		return s.chatSubjectScreen
	}},
}

func globalScreenModel(m *Model, screen Screen) ScreenModel {
	for _, descriptor := range globalScreenRegistry {
		if descriptor.screen == screen {
			return descriptor.get(m)
		}
	}
	return nil
}

func sessionScreenModel(s *ServerSession, screen Screen) ScreenModel {
	for _, descriptor := range sessionScreenRegistry {
		if descriptor.screen == screen {
			return descriptor.get(s)
		}
	}
	return nil
}

func resizeGlobalScreens(m *Model, width, height int) {
	for _, descriptor := range globalScreenRegistry {
		if screen := descriptor.get(m); screen != nil {
			screen.SetSize(width, height)
		}
	}
}

func resizeSessionScreens(s *ServerSession, width, height int) {
	for _, descriptor := range sessionScreenRegistry {
		if screen := descriptor.get(s); screen != nil {
			screen.SetSize(width, height)
		}
	}
}

// isServerScreen reports whether a screen is owned by a server session rather
// than by the global model. The registry is the sole ownership declaration.
func isServerScreen(screen Screen) bool {
	for _, descriptor := range sessionScreenRegistry {
		if descriptor.screen == screen {
			return true
		}
	}
	return false
}
