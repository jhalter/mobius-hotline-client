package internal

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
)

func TestEmbeddedNewsArticleFormValidatesCompletesRejectsAndAborts(t *testing.T) {
	t.Run("required subject", func(t *testing.T) {
		screen := NewNewsScreen(newTestModel(t))
		if cmd := screen.InitArticlePostForm("", 0); cmd == nil {
			t.Fatal("InitArticlePostForm() returned a nil initialization command")
		}
		embeddedNewsEnterText(t, screen, "   ")
		embeddedNewsAdvance(t, screen)
		form := screen.GetArticlePostForm()
		if form.State != huh.StateNormal || form.GetFocusedField().GetKey() != "subject" || len(form.Errors()) == 0 {
			t.Fatalf("blank subject advanced: state=%v focused=%q errors=%v", form.State, form.GetFocusedField().GetKey(), form.Errors())
		}
	})

	t.Run("required body", func(t *testing.T) {
		screen := NewNewsScreen(newTestModel(t))
		screen.InitArticlePostForm("Subject", 0)
		embeddedNewsAdvance(t, screen)
		embeddedNewsEnterText(t, screen, "   ")
		embeddedNewsAdvance(t, screen)
		form := screen.GetArticlePostForm()
		if form.State != huh.StateNormal || form.GetFocusedField().GetKey() != "body" || len(form.Errors()) == 0 {
			t.Fatalf("blank body advanced: state=%v focused=%q errors=%v", form.State, form.GetFocusedField().GetKey(), form.Errors())
		}
	})

	t.Run("completed reply", func(t *testing.T) {
		screen := NewNewsScreen(newTestModel(t))
		screen.InitArticlePostForm("Re: Project", 77)
		if !screen.IsFormActive() || screen.GetReplyParentArticleID() != 77 {
			t.Fatalf("reply form state: active=%v parent=%d", screen.IsFormActive(), screen.GetReplyParentArticleID())
		}
		embeddedNewsAdvance(t, screen)
		embeddedNewsEnterText(t, screen, "A detailed reply")
		embeddedNewsAdvance(t, screen)
		embeddedNewsAccept(t, screen)

		form := screen.GetArticlePostForm()
		if form.State != huh.StateCompleted || form.GetString("subject") != "Re: Project" || form.GetString("body") != "A detailed reply" || !form.GetBool("confirm") {
			t.Fatalf("completed article form: state=%v subject=%q body=%q confirm=%v", form.State, form.GetString("subject"), form.GetString("body"), form.GetBool("confirm"))
		}
		if !strings.Contains(screen.RenderForm(), "New Article") {
			t.Fatal("completed article form did not remain renderable")
		}
		screen.ClearArticlePostForm()
		if screen.GetArticlePostForm() != nil || screen.GetReplyParentArticleID() != 0 {
			t.Fatal("ClearArticlePostForm() retained form or reply state")
		}
	})

	t.Run("negative confirmation", func(t *testing.T) {
		screen := NewNewsScreen(newTestModel(t))
		screen.InitArticlePostForm("Draft", 0)
		embeddedNewsAdvance(t, screen)
		embeddedNewsEnterText(t, screen, "Discard this")
		embeddedNewsAdvance(t, screen)
		embeddedNewsReject(t, screen)
		form := screen.GetArticlePostForm()
		if form.State != huh.StateCompleted || form.GetBool("confirm") {
			t.Fatalf("rejected article form: state=%v confirm=%v", form.State, form.GetBool("confirm"))
		}
	})

	t.Run("form abort", func(t *testing.T) {
		screen := NewNewsScreen(newTestModel(t))
		screen.InitArticlePostForm("Draft", 5)
		embeddedNewsDrive(t, screen, ctrlKey('c'))
		if screen.GetArticlePostForm().State != huh.StateAborted || !screen.IsFormActive() {
			t.Fatalf("aborted form state=%v active=%v", screen.GetArticlePostForm().State, screen.IsFormActive())
		}
		// The embedded API does not clear aborted forms automatically.
		screen.CancelForm()
		if screen.IsFormActive() || screen.GetReplyParentArticleID() != 0 {
			t.Fatal("CancelForm() did not clear an aborted form")
		}
	})
}

func TestEmbeddedBundleAndCategoryFormsValidateCompleteRejectAndClear(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
		title string
		init  func(*NewsScreen) tea.Cmd
		get   func(*NewsScreen) *huh.Form
		clear func(*NewsScreen)
	}{
		{
			name:  "bundle",
			key:   "bundleName",
			value: "Engineering",
			title: "New News Bundle",
			init:  func(screen *NewsScreen) tea.Cmd { return screen.InitBundleForm() },
			get:   func(screen *NewsScreen) *huh.Form { return screen.GetBundleForm() },
			clear: func(screen *NewsScreen) { screen.ClearBundleForm() },
		},
		{
			name:  "category",
			key:   "categoryName",
			value: "Announcements",
			title: "New News Category",
			init:  func(screen *NewsScreen) tea.Cmd { return screen.InitCategoryForm() },
			get:   func(screen *NewsScreen) *huh.Form { return screen.GetCategoryForm() },
			clear: func(screen *NewsScreen) { screen.ClearCategoryForm() },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name+" required name", func(t *testing.T) {
			screen := NewNewsScreen(newTestModel(t))
			if cmd := tt.init(screen); cmd == nil {
				t.Fatalf("Init%sForm() returned nil", tt.name)
			}
			embeddedNewsEnterText(t, screen, "   ")
			embeddedNewsAdvance(t, screen)
			form := tt.get(screen)
			if form.State != huh.StateNormal || form.GetFocusedField().GetKey() != tt.key || len(form.Errors()) == 0 {
				t.Fatalf("blank name advanced: state=%v focused=%q errors=%v", form.State, form.GetFocusedField().GetKey(), form.Errors())
			}
		})

		t.Run(tt.name+" completion", func(t *testing.T) {
			screen := NewNewsScreen(newTestModel(t))
			tt.init(screen)
			embeddedNewsEnterText(t, screen, tt.value)
			embeddedNewsAdvance(t, screen)
			embeddedNewsAccept(t, screen)
			form := tt.get(screen)
			if form.State != huh.StateCompleted || form.GetString(tt.key) != tt.value || !form.GetBool("confirm") {
				t.Fatalf("completed form: state=%v value=%q confirm=%v", form.State, form.GetString(tt.key), form.GetBool("confirm"))
			}
			if !strings.Contains(screen.RenderForm(), tt.title) {
				t.Fatalf("render omitted %q", tt.title)
			}
			tt.clear(screen)
			if tt.get(screen) != nil {
				t.Fatal("clear retained form")
			}
		})

		t.Run(tt.name+" rejection", func(t *testing.T) {
			screen := NewNewsScreen(newTestModel(t))
			tt.init(screen)
			embeddedNewsEnterText(t, screen, tt.value)
			embeddedNewsAdvance(t, screen)
			embeddedNewsReject(t, screen)
			form := tt.get(screen)
			if form.State != huh.StateCompleted || form.GetBool("confirm") {
				t.Fatalf("rejected form: state=%v confirm=%v", form.State, form.GetBool("confirm"))
			}
		})
	}
}

func TestEmbeddedNewsFormRenderingPriorityAndNoActiveUpdate(t *testing.T) {
	screen := NewNewsScreen(newTestModel(t))
	if cmd := screen.UpdateForm(struct{}{}); cmd != nil {
		t.Fatal("UpdateForm() returned a command without an active form")
	}

	screen.InitCategoryForm()
	screen.InitBundleForm()
	screen.InitArticlePostForm("Top priority", 9)
	if got := screen.RenderForm(); !strings.Contains(got, "New Article") || strings.Contains(got, "New News Bundle") {
		t.Fatalf("article form did not have render priority: %q", got)
	}
	screen.ClearArticlePostForm()
	if got := screen.RenderForm(); !strings.Contains(got, "New News Bundle") || strings.Contains(got, "New News Category") {
		t.Fatalf("bundle form did not have render priority: %q", got)
	}
	screen.ClearBundleForm()
	if got := screen.RenderForm(); !strings.Contains(got, "New News Category") {
		t.Fatalf("category form did not render: %q", got)
	}
	screen.ClearCategoryForm()
	if screen.IsFormActive() {
		t.Fatal("all forms were cleared but IsFormActive() is true")
	}
	if got := screen.RenderForm(); strings.Contains(got, "New Article") || strings.Contains(got, "New News Bundle") || strings.Contains(got, "New News Category") {
		t.Fatalf("inactive RenderForm() retained a form title: %q", got)
	}
}

func TestNewsScreenUpdateDispatchAndNavigationEdges(t *testing.T) {
	t.Run("message dispatch without session", func(t *testing.T) {
		m := newTestModel(t)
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
		_, _ = screen.Update(NewsCancelledMsg{})
		if m.CurrentScreen() != ScreenHome {
			t.Fatalf("NewsCancelledMsg left current screen at %v", m.CurrentScreen())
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
		if !strings.Contains(leaf.Title(), "leaf") || strings.Contains(leaf.Title(), "›") || strings.Contains(leaf.Title(), "∨") {
			t.Fatalf("leaf title = %q", leaf.Title())
		}
	})
}

// embeddedNewsDrive routes only Huh's deterministic internal transition
// messages back through NewsScreen.UpdateForm. Cursor timers are deliberately
// ignored so these state-machine tests remain fast and deterministic.
func embeddedNewsDrive(t *testing.T, screen *NewsScreen, msg tea.Msg) {
	t.Helper()
	cmd := screen.UpdateForm(msg)
	queue := []tea.Cmd{cmd}
	for steps := 0; len(queue) > 0; steps++ {
		if steps > 100 {
			t.Fatal("embedded news form command processing did not converge")
		}
		cmd = queue[0]
		queue = queue[1:]
		if cmd == nil {
			continue
		}
		produced := cmd()
		if produced == nil {
			continue
		}
		if batch, ok := produced.(tea.BatchMsg); ok {
			queue = append(queue, batch...)
			continue
		}
		typ := reflect.TypeOf(produced)
		if typ.PkgPath() == "charm.land/huh/v2" {
			queue = append(queue, screen.UpdateForm(produced))
		}
	}
}

func embeddedNewsEnterText(t *testing.T, screen *NewsScreen, value string) {
	t.Helper()
	embeddedNewsDrive(t, screen, tea.PasteMsg{Content: value})
}

func embeddedNewsAdvance(t *testing.T, screen *NewsScreen) {
	t.Helper()
	embeddedNewsDrive(t, screen, specialKey(tea.KeyEnter))
}

func embeddedNewsAccept(t *testing.T, screen *NewsScreen) {
	t.Helper()
	embeddedNewsDrive(t, screen, keyPress("y"))
}

func embeddedNewsReject(t *testing.T, screen *NewsScreen) {
	t.Helper()
	embeddedNewsDrive(t, screen, keyPress("n"))
}
