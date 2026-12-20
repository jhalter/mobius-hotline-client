package internal

import "testing"

func TestScreenRegistriesPartitionEveryScreenExactlyOnce(t *testing.T) {
	seen := make(map[Screen]string, screenCount)
	add := func(screen Screen, owner string) {
		t.Helper()
		if screen < ScreenHome || screen >= screenCount {
			t.Errorf("%s registry contains out-of-range screen %d", owner, screen)
			return
		}
		if previous, exists := seen[screen]; exists {
			t.Errorf("screen %d occurs in both %s and %s registries", screen, previous, owner)
			return
		}
		seen[screen] = owner
	}

	for _, descriptor := range globalScreenRegistry {
		add(descriptor.screen, "global")
	}
	for _, descriptor := range sessionScreenRegistry {
		add(descriptor.screen, "session")
	}

	expectedSessionScreens := map[Screen]bool{
		ScreenServerUI:         true,
		ScreenNews:             true,
		ScreenNewsArticlePost:  true,
		ScreenNewsArticleView:  true,
		ScreenNewsBundleForm:   true,
		ScreenNewsCategoryForm: true,
		ScreenLegacyNewsPost:   true,
		ScreenMessageBoard:     true,
		ScreenFiles:            true,
		ScreenAccounts:         true,
		ScreenAccountEdit:      true,
		ScreenComposeMessage:   true,
		ScreenQuickview:        true,
		ScreenChatInvite:       true,
		ScreenChatSubject:      true,
	}

	if len(seen) != int(screenCount) {
		t.Errorf("registries contain %d screens, want %d", len(seen), screenCount)
	}
	for screen := ScreenHome; screen < screenCount; screen++ {
		owner, exists := seen[screen]
		if !exists {
			t.Errorf("screen %d is missing from both registries", screen)
			continue
		}
		wantSession := expectedSessionScreens[screen]
		if got := isServerScreen(screen); got != wantSession {
			t.Errorf("isServerScreen(%d) = %t, want %t", screen, got, wantSession)
		}
		if wantSession && owner != "session" {
			t.Errorf("screen %d owner = %s, want session", screen, owner)
		}
		if !wantSession && owner != "global" {
			t.Errorf("screen %d owner = %s, want global", screen, owner)
		}
	}
	if isServerScreen(Screen(-1)) || isServerScreen(screenCount) {
		t.Fatal("out-of-range screens must not be session-owned")
	}
}

func TestScreenRegistryLookupIsNilSafeAndRoutesPopulatedPointers(t *testing.T) {
	emptyModel := &Model{}
	for _, descriptor := range globalScreenRegistry {
		if got := descriptor.get(emptyModel); got != nil {
			t.Errorf("nil global screen %d produced non-nil %T", descriptor.screen, got)
		}
	}
	emptySession := &ServerSession{}
	for _, descriptor := range sessionScreenRegistry {
		if got := descriptor.get(emptySession); got != nil {
			t.Errorf("nil session screen %d produced non-nil %T", descriptor.screen, got)
		}
	}

	m := &Model{
		homeScreen:       &HomeScreen{},
		joinServerScreen: &JoinServerScreen{},
		bookmarkScreen:   &BookmarkScreen{},
		trackerScreen:    &TrackerScreen{},
		settingsScreen:   &SettingsScreen{},
		tasksScreen:      &TasksScreen{},
		logsScreen:       &LogsScreen{},
		filePickerScreen: &FilePickerScreen{},
		modalScreen:      &ModalScreen{},
		loadingScreen:    &LoadingScreen{},
		quickMenuScreen:  &QuickMenuScreen{},
	}
	globalExpected := map[Screen]ScreenModel{
		ScreenHome:       m.homeScreen,
		ScreenJoinServer: m.joinServerScreen,
		ScreenBookmarks:  m.bookmarkScreen,
		ScreenTracker:    m.trackerScreen,
		ScreenSettings:   m.settingsScreen,
		ScreenLogs:       m.logsScreen,
		ScreenModal:      m.modalScreen,
		ScreenTasks:      m.tasksScreen,
		ScreenFilePicker: m.filePickerScreen,
		ScreenLoading:    m.loadingScreen,
		ScreenQuickMenu:  m.quickMenuScreen,
	}
	for screen, want := range globalExpected {
		if got := globalScreenModel(m, screen); got != want {
			t.Errorf("global screen %d lookup = %T, want %T", screen, got, want)
		}
	}

	session := &ServerSession{
		serverScreen:           &ServerScreen{},
		newsScreen:             &NewsScreen{},
		newsArticlePostScreen:  &NewsArticlePostScreen{},
		newsArticleViewScreen:  &NewsArticleViewScreen{},
		newsBundleFormScreen:   &NewsBundleFormScreen{},
		newsCategoryFormScreen: &NewsCategoryFormScreen{},
		legacyNewsPostScreen:   &LegacyNewsPostScreen{},
		messageBoardScreen:     &MessageBoardScreen{},
		filesScreen:            &FilesScreen{},
		accountsScreen:         &AccountsScreen{},
		accountEditScreen:      &AccountEditScreen{},
		composeMessageScreen:   &ComposeMessageScreen{},
	}
	sessionExpected := map[Screen]ScreenModel{
		ScreenServerUI:         session.serverScreen,
		ScreenNews:             session.newsScreen,
		ScreenNewsArticlePost:  session.newsArticlePostScreen,
		ScreenNewsArticleView:  session.newsArticleViewScreen,
		ScreenNewsBundleForm:   session.newsBundleFormScreen,
		ScreenNewsCategoryForm: session.newsCategoryFormScreen,
		ScreenLegacyNewsPost:   session.legacyNewsPostScreen,
		ScreenMessageBoard:     session.messageBoardScreen,
		ScreenFiles:            session.filesScreen,
		ScreenAccounts:         session.accountsScreen,
		ScreenAccountEdit:      session.accountEditScreen,
		ScreenComposeMessage:   session.composeMessageScreen,
	}
	for screen, want := range sessionExpected {
		if got := sessionScreenModel(session, screen); got != want {
			t.Errorf("session screen %d lookup = %T, want %T", screen, got, want)
		}
	}

	if got := globalScreenModel(m, ScreenServerUI); got != nil {
		t.Errorf("server screen resolved through global registry as %T", got)
	}
	if got := sessionScreenModel(session, ScreenHome); got != nil {
		t.Errorf("global screen resolved through session registry as %T", got)
	}

	// Root history only establishes that the active view is session-owned. The
	// active session's own history remains authoritative for the specific model.
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.screenHistory = []Screen{ScreenServerUI}
	session.screenHistory = []Screen{ScreenNews}
	if got := m.currentScreen(); got != session.newsScreen {
		t.Fatalf("active session lookup = %T, want active session news screen", got)
	}

	m.sessions = nil
	m.activeSessionIndex = -1
	if got := m.currentScreen(); got != nil {
		t.Fatalf("server screen without active session = %T, want nil", got)
	}
}

func TestScreenRegistryResizeVisitsEveryAllocatedScreen(t *testing.T) {
	m := newTestModel(t)
	m.joinServerScreen, _ = NewJoinServerScreen(m)
	m.bookmarkScreen = NewBookmarkScreen(nil, m)
	m.trackerScreen = NewTrackerScreen(nil, m)
	m.settingsScreen, _ = NewSettingsScreen(m.prefs, m)
	m.tasksScreen = NewTasksScreen(m)
	m.logsScreen = NewLogsScreen(m.debugBuffer, m)
	m.filePickerScreen = NewFilePickerScreen(t.TempDir(), m)
	m.modalScreen = NewModalScreen(ModalTypeGeneric, "Resize", "registry", nil, m)
	m.loadingScreen, _ = NewLoadingScreen("resizing", m)
	m.quickMenuScreen = NewQuickMenuScreen(m)

	session := newTestSession("registry-resize")
	session.serverScreen = NewServerScreen(m)
	session.newsScreen = NewNewsScreen(m)
	session.newsArticlePostScreen, _ = NewNewsArticlePostScreen(nil, 0, "", m)
	session.newsArticleViewScreen = NewNewsArticleViewScreen(1, "Title", "Alice", [8]byte{}, "Body", nil, m)
	session.newsBundleFormScreen, _ = NewNewsBundleFormScreen(nil, m)
	session.newsCategoryFormScreen, _ = NewNewsCategoryFormScreen(nil, m)
	session.legacyNewsPostScreen, _ = NewLegacyNewsPostScreen(m)
	session.messageBoardScreen = NewMessageBoardScreen("Board", m)
	session.filesScreen = NewFilesScreen(m)
	session.accountsScreen = NewAccountsScreen(nil, session.userAccess, m)
	session.accountEditScreen, _ = NewAccountEditScreen(nil, session.userAccess, m)
	session.composeMessageScreen, _ = NewComposeMessageScreen([2]byte{}, "Alice", "", m)
	m.sessions = []*ServerSession{session}

	m.resizeAllScreens(141, 53)

	globalSizes := map[string][2]int{
		"home":        {m.homeScreen.width, m.homeScreen.height},
		"join":        {m.joinServerScreen.width, m.joinServerScreen.height},
		"bookmarks":   {m.bookmarkScreen.width, m.bookmarkScreen.height},
		"tracker":     {m.trackerScreen.width, m.trackerScreen.height},
		"settings":    {m.settingsScreen.width, m.settingsScreen.height},
		"logs":        {m.logsScreen.width, m.logsScreen.height},
		"modal":       {m.modalScreen.width, m.modalScreen.height},
		"tasks":       {m.tasksScreen.width, m.tasksScreen.height},
		"file picker": {m.filePickerScreen.width, m.filePickerScreen.height},
		"loading":     {m.loadingScreen.width, m.loadingScreen.height},
		"quick menu":  {m.quickMenuScreen.width, m.quickMenuScreen.height},
	}
	for name, got := range globalSizes {
		if got != [2]int{141, 53} {
			t.Errorf("%s size = %v, want [141 53]", name, got)
		}
	}

	sessionSizes := map[string][2]int{
		"server":          {session.serverScreen.width, session.serverScreen.height},
		"news":            {session.newsScreen.width, session.newsScreen.height},
		"article post":    {session.newsArticlePostScreen.width, session.newsArticlePostScreen.height},
		"article view":    {session.newsArticleViewScreen.width, session.newsArticleViewScreen.height},
		"bundle":          {session.newsBundleFormScreen.width, session.newsBundleFormScreen.height},
		"category":        {session.newsCategoryFormScreen.width, session.newsCategoryFormScreen.height},
		"legacy":          {session.legacyNewsPostScreen.width, session.legacyNewsPostScreen.height},
		"message board":   {session.messageBoardScreen.width, session.messageBoardScreen.height},
		"files":           {session.filesScreen.width, session.filesScreen.height},
		"accounts":        {session.accountsScreen.width, session.accountsScreen.height},
		"account edit":    {session.accountEditScreen.width, session.accountEditScreen.height},
		"compose message": {session.composeMessageScreen.width, session.composeMessageScreen.height},
	}
	// Server screens sit below the tab bar.
	for name, got := range sessionSizes {
		if got != [2]int{141, 52} {
			t.Errorf("%s size = %v, want [141 52]", name, got)
		}
	}
}

func TestScreenRegistryPreservesNavigationOwnership(t *testing.T) {
	session := &ServerSession{screenHistory: []Screen{ScreenServerUI}}
	m := &Model{
		screenHistory:      []Screen{ScreenHome},
		sessions:           []*ServerSession{session},
		activeSessionIndex: 0,
	}

	m.PushScreen(ScreenNews)
	if m.CurrentScreen() != ScreenNews || session.CurrentScreen() != ScreenNews {
		t.Fatalf("push session screen: model=%v session=%v", m.screenHistory, session.screenHistory)
	}

	m.PushScreen(ScreenModal)
	if m.CurrentScreen() != ScreenModal || session.CurrentScreen() != ScreenNews {
		t.Fatalf("push global screen: model=%v session=%v", m.screenHistory, session.screenHistory)
	}
	if got := m.PopScreen(); got != ScreenNews || session.CurrentScreen() != ScreenNews {
		t.Fatalf("pop global screen: got=%v model=%v session=%v", got, m.screenHistory, session.screenHistory)
	}
	if got := m.PopScreen(); got != ScreenHome || session.CurrentScreen() != ScreenServerUI {
		t.Fatalf("pop session screen: got=%v model=%v session=%v", got, m.screenHistory, session.screenHistory)
	}

	m.PushScreen(ScreenNews)
	m.ReplaceScreen(ScreenFiles)
	if m.CurrentScreen() != ScreenFiles || session.CurrentScreen() != ScreenFiles {
		t.Fatalf("replace session screen: model=%v session=%v", m.screenHistory, session.screenHistory)
	}
	m.ReplaceScreen(ScreenSettings)
	if m.CurrentScreen() != ScreenSettings || session.CurrentScreen() != ScreenFiles {
		t.Fatalf("replace global screen: model=%v session=%v", m.screenHistory, session.screenHistory)
	}

	m.NavigateTo(ScreenServerUI)
	if m.CurrentScreen() != ScreenServerUI || session.CurrentScreen() != ScreenServerUI {
		t.Fatalf("navigate session screen: model=%v session=%v", m.screenHistory, session.screenHistory)
	}
	m.NavigateTo(ScreenHome)
	if m.CurrentScreen() != ScreenHome || session.CurrentScreen() != ScreenServerUI {
		t.Fatalf("navigate global screen: model=%v session=%v", m.screenHistory, session.screenHistory)
	}
}
