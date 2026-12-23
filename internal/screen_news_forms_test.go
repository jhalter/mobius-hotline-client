package internal

import (
	"reflect"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/jhalter/hotline"
)

func TestNewsArticlePostScreenConstructorKeysSizingAndView(t *testing.T) {
	m := newTestModel(t)
	path := []string{"General", "Projects"}
	screen, initCmd := NewNewsArticlePostScreen(path, 0, "", m)
	if initCmd == nil || screen.Init() == nil {
		t.Fatal("article post form did not return initialization commands")
	}
	path[0] = "mutated"
	if !reflect.DeepEqual(screen.path, []string{"General", "Projects"}) {
		t.Fatalf("article path shares caller storage: %q", screen.path)
	}
	if screen.width != m.width || screen.height != m.sessionScreenHeight() {
		t.Fatalf("initial size = %dx%d, want %dx%d", screen.width, screen.height, m.width, m.sessionScreenHeight())
	}
	if content := ansi.Strip(screen.View().Content); !strings.Contains(content, "New Article") {
		t.Fatalf("new article view omitted title: %q", content)
	}

	_, cmd := screen.Update(specialKey(tea.KeyEscape))
	runCommandAs[NewsArticlePostCancelledMsg](t, cmd)
	_, _ = screen.Update(tea.WindowSizeMsg{Width: 118, Height: 52})
	if screen.width != 118 || screen.height != 52 {
		t.Fatalf("window update size = %dx%d", screen.width, screen.height)
	}
	screen.SetSize(91, 33)
	if screen.width != 91 || screen.height != 33 {
		t.Fatalf("SetSize size = %dx%d", screen.width, screen.height)
	}

	reply, _ := NewNewsArticlePostScreen([]string{"General"}, 7, "Re: Status", m)
	if content := ansi.Strip(reply.View().Content); !strings.Contains(content, "Reply to Article") || !strings.Contains(content, "Re: Status") {
		t.Fatalf("reply view omitted title or prefill: %q", content)
	}
}

func TestNewsArticlePostScreenCompletesAndCancelsForm(t *testing.T) {
	m := newTestModel(t)
	m.registerSessionNewsActionHandlers()
	screen, _ := NewNewsArticlePostScreen([]string{"General"}, 42, "", m)

	newsFormEnterText(t, screen.form, "Release notes")
	newsFormAdvance(t, screen.form)
	newsFormEnterText(t, screen.form, "Everything shipped successfully.")
	newsFormAdvance(t, screen.form)
	newsFormAccept(t, screen.form)
	if screen.form.State != huh.StateCompleted {
		t.Fatalf("article form state = %v, want completed", screen.form.State)
	}
	_, cmd := screen.Update(struct{}{})
	posted := runCommandAs[NewsArticlePostedMsg](t, cmd)
	if posted.Subject != "Release notes" || posted.Body != "Everything shipped successfully." || posted.ParentID != 42 || !reflect.DeepEqual(posted.Path, []string{"General"}) {
		t.Fatalf("posted article = %#v", posted)
	}
	screen.path[0] = "changed"
	if posted.Path[0] != "General" {
		t.Fatalf("posted path shares screen storage: %q", posted.Path)
	}

	cancelled, _ := NewNewsArticlePostScreen(nil, 0, "", m)
	newsFormEnterText(t, cancelled.form, "Draft")
	newsFormAdvance(t, cancelled.form)
	newsFormEnterText(t, cancelled.form, "Not posting this")
	newsFormAdvance(t, cancelled.form)
	newsFormReject(t, cancelled.form)
	_, cmd = cancelled.Update(struct{}{})
	runCommandAs[NewsArticlePostCancelledMsg](t, cmd)

	activateTestSessionScreen(m, "article-post-cancel", ScreenNewsArticlePost)
	_, _ = m.Update(NewsArticlePostCancelledMsg{})
	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("cancel message left current screen at %v", m.CurrentScreen())
	}
	// With no active session, delegation is intentionally a harmless no-op.
	_, cmd = m.Update(NewsArticlePostedMsg{Subject: "ignored", Body: "ignored"})
	if cmd != nil {
		t.Fatal("article post delegation without a session returned a command")
	}
}

func TestNewsAndComposeFormsRejectBlankRequiredValues(t *testing.T) {
	tests := []struct {
		name     string
		newForm  func(*Model) *huh.Form
		fieldKey string
	}{
		{
			name: "article subject",
			newForm: func(m *Model) *huh.Form {
				screen, _ := NewNewsArticlePostScreen(nil, 0, "", m)
				return screen.form
			},
			fieldKey: "subject",
		},
		{
			name: "bundle name",
			newForm: func(m *Model) *huh.Form {
				screen, _ := NewNewsBundleFormScreen(nil, m)
				return screen.form
			},
			fieldKey: "bundleName",
		},
		{
			name: "category name",
			newForm: func(m *Model) *huh.Form {
				screen, _ := NewNewsCategoryFormScreen(nil, m)
				return screen.form
			},
			fieldKey: "categoryName",
		},
		{
			name: "private message",
			newForm: func(m *Model) *huh.Form {
				screen, _ := NewComposeMessageScreen(0, "Alice", "", m)
				return screen.form
			},
			fieldKey: "message",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			form := tt.newForm(newTestModel(t))
			newsFormEnterText(t, form, "   ")
			newsFormAdvance(t, form)
			if form.State != huh.StateNormal || form.GetFocusedField().GetKey() != tt.fieldKey || len(form.Errors()) == 0 {
				t.Fatalf("blank value advanced form: state=%v focused=%q errors=%v", form.State, form.GetFocusedField().GetKey(), form.Errors())
			}
		})
	}

	t.Run("article body", func(t *testing.T) {
		form := func() *huh.Form {
			screen, _ := NewNewsArticlePostScreen(nil, 0, "", newTestModel(t))
			return screen.form
		}()
		newsFormEnterText(t, form, "Valid subject")
		newsFormAdvance(t, form)
		newsFormEnterText(t, form, "   ")
		newsFormAdvance(t, form)
		if form.State != huh.StateNormal || form.GetFocusedField().GetKey() != "body" || len(form.Errors()) == 0 {
			t.Fatalf("blank body advanced form: state=%v focused=%q errors=%v", form.State, form.GetFocusedField().GetKey(), form.Errors())
		}
	})
}

func TestNewsArticleViewScreenReplyPermissionNavigationAndView(t *testing.T) {
	m := newTestModel(t)
	m.registerSessionNewsActionHandlers()
	path := []string{"General"}
	screen := NewNewsArticleViewScreen(99, "Project Update", "Alice", [8]byte{}, strings.Repeat("body ", 80), path, m)
	if screen.Init() != nil || len(screen.keys.ShortHelp()) != 3 || len(screen.keys.FullHelp()) != 2 {
		t.Fatal("article view initialization or help is incomplete")
	}
	if content := ansi.Strip(screen.View().Content); !strings.Contains(content, "News Article") || !strings.Contains(content, "Project Update") || !strings.Contains(content, "Alice") {
		t.Fatalf("article view omitted content: %q", content)
	}

	_, cmd := screen.Update(ctrlKey('r'))
	reply := runCommandAs[NewsArticleViewReplyMsg](t, cmd)
	if reply.ArticleID != 99 || reply.Subject != "Re: Project Update" || !reflect.DeepEqual(reply.Path, []string{"General"}) {
		t.Fatalf("reply message = %#v", reply)
	}
	path[0] = "mutated"
	if reply.Path[0] != "General" {
		t.Fatalf("reply path shares caller storage: %q", reply.Path)
	}

	alreadyPrefixed := NewNewsArticleViewScreen(5, "Re: Existing", "Bob", [8]byte{}, "content", nil, m)
	_, cmd = alreadyPrefixed.handleKeys(ctrlKey('r'))
	if got := runCommandAs[NewsArticleViewReplyMsg](t, cmd); got.Subject != "Re: Existing" {
		t.Fatalf("reply subject = %q, want no duplicate prefix", got.Subject)
	}

	screen.SetUserAccess(hotline.AccessBitmap{})
	if screen.keys.Reply.Enabled() {
		t.Fatal("reply binding remained enabled without post access")
	}
	_, cmd = screen.Update(ctrlKey('r'))
	if cmd != nil {
		t.Fatal("reply shortcut returned a command without post access")
	}
	access := hotline.AccessBitmap{}
	access.Set(hotline.AccessNewsPostArt)
	screen.SetUserAccess(access)
	if !screen.keys.Reply.Enabled() {
		t.Fatal("reply binding remained disabled with post access")
	}

	_, cmd = screen.Update(specialKey(tea.KeyEscape))
	runCommandAs[NewsArticleViewCancelledMsg](t, cmd)
	_, _ = screen.Update(tea.WindowSizeMsg{Width: 120, Height: 55})
	// The frame, with the title in its border, and the margin take six rows,
	// then a blank line and the help.
	if screen.width != 120 || screen.height != 55 || screen.viewport.Width() != 110 || screen.viewport.Height() != 47 {
		t.Fatalf("resized article = screen %dx%d viewport %dx%d", screen.width, screen.height, screen.viewport.Width(), screen.viewport.Height())
	}
	// Exercise viewport delegation for both direct and fallback updates.
	_, _ = screen.Update(specialKey(tea.KeyDown))
	_, _ = screen.Update(struct{}{})

	activateTestSessionScreen(m, "article-view-cancel", ScreenNewsArticleView)
	_, _ = m.Update(NewsArticleViewCancelledMsg{})
	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("article cancel left current screen at %v", m.CurrentScreen())
	}
	_, cmd = m.Update(NewsArticleViewReplyMsg{ArticleID: 1, Subject: "Re: x"})
	if cmd != nil {
		t.Fatal("reply delegation without a session returned a command")
	}
}

func TestNewsBundleFormScreenCompletesCancelsAndSizes(t *testing.T) {
	m := newTestModel(t)
	m.registerSessionNewsActionHandlers()
	path := []string{"Top"}
	screen, initCmd := NewNewsBundleFormScreen(path, m)
	if initCmd == nil || screen.Init() == nil {
		t.Fatal("bundle form did not return initialization commands")
	}
	path[0] = "mutated"
	if !reflect.DeepEqual(screen.path, []string{"Top"}) {
		t.Fatalf("bundle path shares caller storage: %q", screen.path)
	}
	newsFormEnterText(t, screen.form, "Engineering")
	newsFormAdvance(t, screen.form)
	newsFormAccept(t, screen.form)
	_, cmd := screen.Update(struct{}{})
	created := runCommandAs[NewsBundleCreatedMsg](t, cmd)
	if created.Name != "Engineering" || !reflect.DeepEqual(created.Path, []string{"Top"}) {
		t.Fatalf("bundle message = %#v", created)
	}
	if content := ansi.Strip(screen.View().Content); !strings.Contains(content, "New News Bundle") {
		t.Fatalf("bundle view omitted title: %q", content)
	}
	_, _ = screen.Update(tea.WindowSizeMsg{Width: 115, Height: 49})
	screen.SetSize(92, 31)
	if screen.width != 92 || screen.height != 31 {
		t.Fatalf("bundle size = %dx%d", screen.width, screen.height)
	}

	cancelled, _ := NewNewsBundleFormScreen(nil, m)
	newsFormEnterText(t, cancelled.form, "Unused")
	newsFormAdvance(t, cancelled.form)
	newsFormReject(t, cancelled.form)
	_, cmd = cancelled.Update(struct{}{})
	runCommandAs[NewsBundleFormCancelledMsg](t, cmd)
	_, cmd = cancelled.Update(specialKey(tea.KeyEscape))
	runCommandAs[NewsBundleFormCancelledMsg](t, cmd)
	activateTestSessionScreen(m, "bundle-form-cancel", ScreenNewsBundleForm)
	_, _ = m.Update(NewsBundleFormCancelledMsg{})
	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("bundle cancel left current screen at %v", m.CurrentScreen())
	}
	_, _ = m.Update(NewsBundleCreatedMsg{Name: "ignored"})
}

func TestNewsCategoryFormScreenCompletesCancelsAndSizes(t *testing.T) {
	m := newTestModel(t)
	m.registerSessionNewsActionHandlers()
	path := []string{"Top"}
	screen, initCmd := NewNewsCategoryFormScreen(path, m)
	if initCmd == nil || screen.Init() == nil {
		t.Fatal("category form did not return initialization commands")
	}
	path[0] = "mutated"
	if !reflect.DeepEqual(screen.path, []string{"Top"}) {
		t.Fatalf("category path shares caller storage: %q", screen.path)
	}
	newsFormEnterText(t, screen.form, "Announcements")
	newsFormAdvance(t, screen.form)
	newsFormAccept(t, screen.form)
	_, cmd := screen.Update(struct{}{})
	created := runCommandAs[NewsCategoryCreatedMsg](t, cmd)
	if created.Name != "Announcements" || !reflect.DeepEqual(created.Path, []string{"Top"}) {
		t.Fatalf("category message = %#v", created)
	}
	if content := ansi.Strip(screen.View().Content); !strings.Contains(content, "New News Category") {
		t.Fatalf("category view omitted title: %q", content)
	}
	_, _ = screen.Update(tea.WindowSizeMsg{Width: 114, Height: 48})
	screen.SetSize(93, 32)
	if screen.width != 93 || screen.height != 32 {
		t.Fatalf("category size = %dx%d", screen.width, screen.height)
	}

	cancelled, _ := NewNewsCategoryFormScreen(nil, m)
	newsFormEnterText(t, cancelled.form, "Unused")
	newsFormAdvance(t, cancelled.form)
	newsFormReject(t, cancelled.form)
	_, cmd = cancelled.Update(struct{}{})
	runCommandAs[NewsCategoryFormCancelledMsg](t, cmd)
	_, cmd = cancelled.Update(specialKey(tea.KeyEscape))
	runCommandAs[NewsCategoryFormCancelledMsg](t, cmd)
	activateTestSessionScreen(m, "category-form-cancel", ScreenNewsCategoryForm)
	_, _ = m.Update(NewsCategoryFormCancelledMsg{})
	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("category cancel left current screen at %v", m.CurrentScreen())
	}
	_, _ = m.Update(NewsCategoryCreatedMsg{Name: "ignored"})
}

func TestLegacyNewsPostScreenCompletesCancelsAndSizes(t *testing.T) {
	m := newTestModel(t)
	m.registerSessionNewsActionHandlers()
	screen, initCmd := NewLegacyNewsPostScreen(m)
	if initCmd == nil || screen.Init() == nil {
		t.Fatal("legacy news form did not return initialization commands")
	}
	newsFormEnterText(t, screen.form, "A messageboard post")
	newsFormAdvance(t, screen.form)
	// Legacy news defaults its confirmation to true.
	newsFormAdvance(t, screen.form)
	_, cmd := screen.Update(struct{}{})
	posted := runCommandAs[LegacyNewsPostedMsg](t, cmd)
	if posted.Content != "A messageboard post" {
		t.Fatalf("legacy post = %#v", posted)
	}
	if content := ansi.Strip(screen.View().Content); !strings.Contains(content, "New Messageboard Post") {
		t.Fatalf("legacy view omitted title: %q", content)
	}
	_, _ = screen.Update(tea.WindowSizeMsg{Width: 113, Height: 47})
	screen.SetSize(94, 34)
	if screen.width != 94 || screen.height != 34 {
		t.Fatalf("legacy size = %dx%d", screen.width, screen.height)
	}

	cancelled, _ := NewLegacyNewsPostScreen(m)
	// Empty content with the default affirmative confirmation is a cancellation.
	newsFormAdvance(t, cancelled.form)
	newsFormAdvance(t, cancelled.form)
	_, cmd = cancelled.Update(struct{}{})
	runCommandAs[LegacyNewsPostCancelledMsg](t, cmd)

	cancelled, _ = NewLegacyNewsPostScreen(m)
	_, cmd = cancelled.Update(specialKey(tea.KeyEscape))
	runCommandAs[LegacyNewsPostCancelledMsg](t, cmd)
	activateTestSessionScreen(m, "legacy-post-cancel", ScreenLegacyNewsPost)
	_, _ = m.Update(LegacyNewsPostCancelledMsg{})
	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("legacy cancel left current screen at %v", m.CurrentScreen())
	}
	_, _ = m.Update(LegacyNewsPostedMsg{Content: "ignored"})
}

func TestComposeMessageScreenCompletesCancelsSizesAndViewsQuote(t *testing.T) {
	m := newTestModel(t)
	targetID := hotline.ClientID(4660)
	screen, initCmd := NewComposeMessageScreen(targetID, "Alice", "Earlier message", m)
	if initCmd == nil || screen.Init() == nil {
		t.Fatal("compose form did not return initialization commands")
	}
	if content := ansi.Strip(screen.View().Content); !strings.Contains(content, "Message to Alice") || !strings.Contains(content, "> Earlier message") {
		t.Fatalf("compose view omitted target or quote: %q", content)
	}
	if content := ansi.Strip(screen.View().Content); strings.Contains(content, "Cancel") || !strings.Contains(content, "enter send") {
		t.Fatalf("compose view should send on enter, without buttons: %q", content)
	}
	newsFormEnterText(t, screen.form, "Hello Alice")
	// Typing then pressing enter sends: there is nothing to tab to.
	_, cmd := screen.Update(specialKey(tea.KeyEnter))
	var sent ComposeMessageSentMsg
	for steps := 0; sent.Text == ""; steps++ {
		if steps > 20 {
			t.Fatal("enter did not send the message")
		}
		var next []tea.Cmd
		for _, msg := range runCommands(t, cmd) {
			if message, ok := msg.(ComposeMessageSentMsg); ok {
				sent = message
				continue
			}
			_, c := screen.Update(msg)
			next = append(next, c)
		}
		cmd = tea.Batch(next...)
	}
	// It may not go out, so the form still has it.
	if view := ansi.Strip(screen.View().Content); !strings.Contains(view, "Hello Alice") {
		t.Fatalf("the message is gone from the form:\n%s", view)
	}
	if sent.TargetID != targetID || sent.Text != "Hello Alice" || sent.QuoteText != "Earlier message" {
		t.Fatalf("compose message = %#v", sent)
	}
	_, _ = screen.Update(tea.WindowSizeMsg{Width: 112, Height: 46})
	screen.SetSize(95, 35)
	if screen.width != 95 || screen.height != 35 {
		t.Fatalf("compose size = %dx%d", screen.width, screen.height)
	}

	cancelled, _ := NewComposeMessageScreen(targetID, "Alice", "", m)
	// Enter on an empty message explains why rather than sending.
	_, cmd = cancelled.Update(specialKey(tea.KeyEnter))
	for _, msg := range runCommands(t, cmd) {
		_, _ = cancelled.Update(msg)
	}
	if cancelled.form.State != huh.StateNormal || !strings.Contains(ansi.Strip(cancelled.View().Content), "message cannot be empty") {
		t.Fatalf("empty message state %v: %q", cancelled.form.State, ansi.Strip(cancelled.View().Content))
	}
	_, cmd = cancelled.Update(specialKey(tea.KeyEscape))
	runCommandAs[ComposeMessageCancelledMsg](t, cmd)
	activateTestSessionScreen(m, "compose-cancel", ScreenComposeMessage)
	_, cmd = m.Update(ComposeMessageCancelledMsg{})
	if cmd != nil || m.CurrentScreen() != ScreenHome {
		t.Fatalf("compose cancellation returned %v or left current screen at %v", cmd != nil, m.CurrentScreen())
	}
	_, cmd = m.Update(ComposeMessageSentMsg{TargetID: targetID, Text: "ignored"})
	if cmd != nil {
		t.Fatal("compose send delegation without a session returned a command")
	}
}

// newsFormDrive executes only huh's internal transition messages. Cursor blink
// and other asynchronous component commands are irrelevant to deterministic
// form progression and deliberately ignored.
func newsFormDrive(t *testing.T, form *huh.Form, msg tea.Msg) {
	t.Helper()
	_, cmd := form.Update(msg)
	queue := []tea.Cmd{cmd}
	for steps := 0; len(queue) > 0; steps++ {
		if steps > 100 {
			t.Fatal("huh form command processing did not converge")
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
		if typ.PkgPath() != "charm.land/huh/v2" {
			continue
		}
		_, next := form.Update(produced)
		queue = append(queue, next)
	}
}

func newsFormEnterText(t *testing.T, form *huh.Form, value string) {
	t.Helper()
	newsFormDrive(t, form, tea.PasteMsg{Content: value})
}

func newsFormAdvance(t *testing.T, form *huh.Form) {
	t.Helper()
	newsFormDrive(t, form, specialKey(tea.KeyEnter))
}

func newsFormAccept(t *testing.T, form *huh.Form) {
	t.Helper()
	newsFormDrive(t, form, keyPress("y"))
}

func newsFormReject(t *testing.T, form *huh.Form) {
	t.Helper()
	newsFormDrive(t, form, keyPress("n"))
}
