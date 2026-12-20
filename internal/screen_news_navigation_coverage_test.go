package internal

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestNewsScreenUpdateDispatchAndNavigationEdges(t *testing.T) {
	t.Run("message dispatch without session", func(t *testing.T) {
		m := newTestModel(t)
		m.registerSessionNewsActionHandlers()
		screen := NewNewsScreen(m)
		for _, msg := range []tea.Msg{
			NewsNavigateToCategoryMsg{Path: []string{"General"}},
			NewsNavigateToBundleMsg{Path: []string{"Top"}},
			NewsRequestArticleMsg{Path: []string{"General"}, ArticleID: 5},
			NewsPostArticleMsg{Subject: "Subject"},
			NewsCreateBundleMsg{},
			NewsCreateCategoryMsg{},
		} {
			updated, cmd := screen.Update(msg)
			if updated != screen || cmd != nil {
				t.Fatalf("Update(%T) = (%T, %v), want same screen and nil command", msg, updated, cmd != nil)
			}
		}
		m.PushScreen(ScreenNews)
		_, _ = m.Update(NewsCancelledMsg{})
		if m.CurrentScreen() != ScreenNews {
			t.Fatalf("stale NewsCancelledMsg changed current screen to %v", m.CurrentScreen())
		}
		_, _ = screen.Update(struct{}{})
	})

	t.Run("disabled actions and empty selection", func(t *testing.T) {
		screen := NewNewsScreen(newTestModel(t))
		if _, cmd := screen.handleKeys(ctrlKey('p')); cmd != nil {
			t.Fatal("article posting was enabled at bundle root")
		}
		if _, cmd := screen.handleKeys(keyPress("enter")); cmd != nil {
			t.Fatal("enter on an empty list returned a command")
		}
		screen.SetArticles(nil)
		if _, cmd := screen.handleKeys(ctrlKey('b')); cmd != nil {
			t.Fatal("bundle creation was enabled in a category")
		}
		if _, cmd := screen.handleKeys(ctrlKey('c')); cmd != nil {
			t.Fatal("category creation was enabled in a category")
		}
		_, _ = screen.handleKeys(keyPress("x"))
	})

	t.Run("back item at root", func(t *testing.T) {
		screen := NewNewsScreen(newTestModel(t))
		screen.SetCategories([]newsItem{{name: "<- Back"}})
		_, cmd := screen.handleKeys(keyPress("enter"))
		if got := runCommandAs[NewsNavigateToBundleMsg](t, cmd); len(got.Path) != 0 {
			t.Fatalf("root back path = %q, want empty", got.Path)
		}
	})

	t.Run("article expansion collapse and parent chain", func(t *testing.T) {
		screen := NewNewsScreen(newTestModel(t))
		screen.SetPath([]string{"General"})
		screen.SetArticles([]newsArticleItem{
			{id: 1, title: "root"},
			{id: 2, title: "child", parentID: 1},
			{id: 3, title: "grandchild", parentID: 2},
		})
		_, _ = screen.handleKeys(keyPress("space"))
		if !screen.expandedArticles[1] || len(screen.list.Items()) != 2 {
			t.Fatalf("root expansion = %#v, items=%d", screen.expandedArticles, len(screen.list.Items()))
		}
		_, _ = screen.handleKeys(keyPress("space"))
		if screen.expandedArticles[1] || len(screen.list.Items()) != 1 {
			t.Fatalf("root collapse = %#v, items=%d", screen.expandedArticles, len(screen.list.Items()))
		}

		screen.expandedArticles[1] = true
		screen.expandedArticles[2] = true
		screen.refreshArticleList()
		screen.list.Select(2)
		_, cmd := screen.handleKeys(keyPress("enter"))
		request := runCommandAs[NewsRequestArticleMsg](t, cmd)
		if request.ArticleID != 3 || !screen.expandedArticles[1] || !screen.expandedArticles[2] {
			t.Fatalf("grandchild request=%#v expansions=%#v", request, screen.expandedArticles)
		}

		leaf := newsArticleItem{title: "leaf"}
		if !strings.Contains(leaf.subject(), "leaf") || strings.Contains(leaf.subject(), "›") || strings.Contains(leaf.subject(), "∨") {
			t.Fatalf("leaf title = %q", leaf.subject())
		}
	})
}
