package internal

import (
	"testing"

	"github.com/jhalter/mobius/hotline"
)

func TestSessionReplaceScreenInitializesEmptyHistory(t *testing.T) {
	session := newTestSession("replace-empty")
	session.screenHistory = nil
	session.ReplaceScreen(ScreenNews)
	if len(session.screenHistory) != 1 || session.CurrentScreen() != ScreenNews {
		t.Fatalf("ReplaceScreen() history = %v", session.screenHistory)
	}
	session.ReplaceScreen(ScreenFiles)
	if len(session.screenHistory) != 1 || session.CurrentScreen() != ScreenFiles {
		t.Fatalf("second ReplaceScreen() history = %v", session.screenHistory)
	}
}

func TestSessionResizeAllScreensUpdatesEveryConstructedScreen(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("resize")
	session.serverScreen = NewServerScreen(m)
	session.newsScreen = NewNewsScreen(m)
	session.newsArticlePostScreen, _ = NewNewsArticlePostScreen(nil, 0, "", m)
	session.newsArticleViewScreen = NewNewsArticleViewScreen(1, "Title", "Alice", [8]byte{}, "Body", nil, m)
	session.newsBundleFormScreen, _ = NewNewsBundleFormScreen(nil, m)
	session.newsCategoryFormScreen, _ = NewNewsCategoryFormScreen(nil, m)
	session.legacyNewsPostScreen, _ = NewLegacyNewsPostScreen(m)
	session.accountsScreen = NewAccountsScreen(nil, hotline.AccessBitmap{}, m)
	session.accountEditScreen, _ = NewAccountEditScreen(nil, hotline.AccessBitmap{}, m)
	session.filesScreen = NewFilesScreen(m)
	session.messageBoardScreen = NewMessageBoardScreen("Board", m)
	session.composeMessageScreen, _ = NewComposeMessageScreen([2]byte{}, "Alice", "", m)

	session.resizeAllScreens(123, 57)
	for name, size := range map[string][2]int{
		"server":       {session.serverScreen.width, session.serverScreen.height},
		"news":         {session.newsScreen.width, session.newsScreen.height},
		"article post": {session.newsArticlePostScreen.width, session.newsArticlePostScreen.height},
		"article view": {session.newsArticleViewScreen.width, session.newsArticleViewScreen.height},
		"bundle":       {session.newsBundleFormScreen.width, session.newsBundleFormScreen.height},
		"category":     {session.newsCategoryFormScreen.width, session.newsCategoryFormScreen.height},
		"legacy":       {session.legacyNewsPostScreen.width, session.legacyNewsPostScreen.height},
		"accounts":     {session.accountsScreen.width, session.accountsScreen.height},
		"account edit": {session.accountEditScreen.width, session.accountEditScreen.height},
		"files":        {session.filesScreen.width, session.filesScreen.height},
		"board":        {session.messageBoardScreen.width, session.messageBoardScreen.height},
		"compose":      {session.composeMessageScreen.width, session.composeMessageScreen.height},
	} {
		if size != [2]int{123, 57} {
			t.Errorf("%s screen size = %dx%d, want 123x57", name, size[0], size[1])
		}
	}
}

func TestSessionResizeAndDisconnectAreSafeWithNoAllocatedResources(t *testing.T) {
	session := &ServerSession{}
	session.resizeAllScreens(80, 24)
	session.Disconnect()
	if !session.clientDisconnecting || session.connectionCtx != nil || session.connectionCtxCancel != nil {
		t.Fatalf("empty disconnected session = %#v", session)
	}
	// Cleanup remains safe if requested more than once.
	session.Disconnect()
}
