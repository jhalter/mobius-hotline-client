package internal

import (
	"encoding/binary"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/mobius/hotline"
)

func TestFilesScreenListsAndNavigatesItems(t *testing.T) {
	m := newTestModel(t)
	screen := NewFilesScreen(m)
	folder := hotline.FileNameWithInfo{Name: []byte("Uploads")}
	copy(folder.Type[:], "fldr")
	file := hotline.FileNameWithInfo{Name: []byte("readme.txt")}
	copy(file.Type[:], "TEXT")
	binary.BigEndian.PutUint32(file.FileSize[:], 4096)

	screen.SetFiles([]hotline.FileNameWithInfo{folder, file})
	if got := len(screen.list.Items()); got != 2 {
		t.Fatalf("root item count = %d, want 2", got)
	}

	screen.list.Select(0)
	_, cmd := screen.handleKeys(keyPress("enter"))
	got := runCommandAs[FilesNavigateMsg](t, cmd)
	if !reflect.DeepEqual(got.Path, []string{"Uploads"}) {
		t.Fatalf("folder path = %q, want Uploads", got.Path)
	}

	screen.SetFiles([]hotline.FileNameWithInfo{file})
	if got := len(screen.list.Items()); got != 2 {
		t.Fatalf("nested item count = %d, want back plus file", got)
	}
	screen.list.Select(1)
	_, cmd = screen.handleKeys(keyPress("tab"))
	info := runCommandAs[FilesGetInfoMsg](t, cmd)
	if info.FileName != "readme.txt" || !reflect.DeepEqual(info.FilePath, []string{"Uploads"}) {
		t.Fatalf("file info request = %#v", info)
	}

	_, cmd = screen.handleKeys(keyPress("enter"))
	download := runCommandAs[FilesDownloadMsg](t, cmd)
	if download.FileName != "readme.txt" || !reflect.DeepEqual(download.FilePath, []string{"Uploads"}) {
		t.Fatalf("download request = %#v", download)
	}

	screen.list.Select(0)
	_, cmd = screen.handleKeys(keyPress("enter"))
	back := runCommandAs[FilesNavigateMsg](t, cmd)
	if len(back.Path) != 0 || len(screen.GetFilePath()) != 0 {
		t.Fatalf("back path = %q, screen path = %q", back.Path, screen.GetFilePath())
	}

	_, cmd = screen.handleKeys(ctrlKey('u'))
	if _, ok := cmd().(FilesUploadMsg); !ok {
		t.Fatalf("upload command returned %T", cmd())
	}
	_, cmd = screen.handleKeys(keyPress("esc"))
	if _, ok := cmd().(FilesCancelledMsg); !ok {
		t.Fatalf("escape command returned %T", cmd())
	}

	screen.SetFilePath([]string{"A", "B"})
	if !reflect.DeepEqual(screen.GetFilePath(), []string{"A", "B"}) {
		t.Fatalf("GetFilePath() = %q", screen.GetFilePath())
	}
	screen.SetSize(120, 50)
	if screen.width != 120 || screen.height != 50 {
		t.Fatalf("screen size = %dx%d", screen.width, screen.height)
	}
	if view := screen.View().Content; !strings.Contains(view, "Files") {
		t.Fatalf("files view omitted title: %q", view)
	}
}

func TestFileItemPresentationAndDelegate(t *testing.T) {
	tests := []struct {
		code string
		want string
	}{
		{code: "JPEG", want: "🖼️"},
		{code: "PDF ", want: "📄"},
		{code: "MooV", want: "🎬"},
		{code: "ZIP ", want: "📦"},
		{code: "TEXT", want: "📝"},
		{code: "HTft", want: "⏳"},
		{code: "rohd", want: "💾"},
		{code: "????", want: "📄"},
	}
	for _, tt := range tests {
		var code [4]byte
		copy(code[:], tt.code)
		if got := fileTypeEmoji(code); got != tt.want {
			t.Errorf("fileTypeEmoji(%q) = %q, want %q", tt.code, got, tt.want)
		}
	}

	folder := fileItem{name: "Folder", isFolder: true}
	if folder.FilterValue() != "Folder" || folder.Title() != "📁 Folder" || folder.Description() != "Folder" {
		t.Fatalf("folder presentation = %q / %q / %q", folder.FilterValue(), folder.Title(), folder.Description())
	}
	file := fileItem{name: "File", size: 12, fileType: [4]byte{'T', 'E', 'X', 'T'}}
	if file.Title() != "📝 File" || file.Description() != "12 KB" {
		t.Fatalf("file presentation = %q / %q", file.Title(), file.Description())
	}
	delegate := newFileDelegate()
	if len(delegate.ShortHelp()) != 3 || len(delegate.FullHelp()) != 1 {
		t.Fatal("file delegate help is incomplete")
	}
}

func TestBuildThreadTreeHandlesChildrenAndOrphans(t *testing.T) {
	articles := []newsArticleItem{
		{id: 1, title: "root"},
		{id: 2, title: "child", parentID: 1},
		{id: 3, title: "grandchild", parentID: 2},
		{id: 4, title: "orphan", parentID: 99},
	}
	got := buildThreadTree(articles)
	byID := make(map[uint32]newsArticleItem)
	for _, article := range got {
		byID[article.id] = article
	}
	if !byID[1].hasChildren || byID[1].depth != 0 {
		t.Fatalf("root = %#v", byID[1])
	}
	if !byID[2].hasChildren || byID[2].depth != 1 {
		t.Fatalf("child = %#v", byID[2])
	}
	if byID[3].depth != 2 {
		t.Fatalf("grandchild depth = %d, want 2", byID[3].depth)
	}
	if byID[4].parentID != 0 || byID[4].depth != 0 {
		t.Fatalf("orphan = %#v, want root", byID[4])
	}
	if got[0].id != 4 || got[len(got)-1].id != 1 {
		t.Fatalf("article order = %#v, want reversed", got)
	}
}

func TestNewsScreenCategoryAndArticleKeys(t *testing.T) {
	t.Run("category navigation and creation", func(t *testing.T) {
		m := newTestModel(t)
		screen := NewNewsScreen(m)
		screen.SetCategories([]newsItem{
			{name: "Bundle", isBundle: true},
			{name: "Category"},
		})

		screen.list.Select(0)
		_, cmd := screen.handleKeys(keyPress("enter"))
		bundle := runCommandAs[NewsNavigateToBundleMsg](t, cmd)
		if !reflect.DeepEqual(bundle.Path, []string{"Bundle"}) {
			t.Fatalf("bundle path = %q", bundle.Path)
		}
		_, cmd = screen.handleKeys(keyPress("esc"))
		if got := runCommandAs[NewsNavigateToBundleMsg](t, cmd); len(got.Path) != 0 {
			t.Fatalf("back path = %q, want root", got.Path)
		}

		screen.list.Select(1)
		_, cmd = screen.handleKeys(keyPress("enter"))
		category := runCommandAs[NewsNavigateToCategoryMsg](t, cmd)
		if !reflect.DeepEqual(category.Path, []string{"Category"}) {
			t.Fatalf("category path = %q", category.Path)
		}

		root := NewNewsScreen(m)
		_, cmd = root.handleKeys(ctrlKey('b'))
		runCommandAs[NewsCreateBundleMsg](t, cmd)
		_, cmd = root.handleKeys(ctrlKey('c'))
		runCommandAs[NewsCreateCategoryMsg](t, cmd)
		_, cmd = root.handleKeys(keyPress("esc"))
		runCommandAs[NewsCancelledMsg](t, cmd)
	})

	t.Run("thread expansion and article request", func(t *testing.T) {
		m := newTestModel(t)
		screen := NewNewsScreen(m)
		screen.SetPath([]string{"Category"})
		screen.SetArticles([]newsArticleItem{
			{id: 1, title: "root", poster: "Alice"},
			{id: 2, title: "child", poster: "Bob", parentID: 1},
		})
		if !screen.IsViewingCategory() || len(screen.list.Items()) != 1 {
			t.Fatalf("initial article list has %d items", len(screen.list.Items()))
		}

		_, _ = screen.handleKeys(keyPress("space"))
		if !screen.expandedArticles[1] || len(screen.list.Items()) != 2 {
			t.Fatalf("expanded articles = %#v, items = %d", screen.expandedArticles, len(screen.list.Items()))
		}
		screen.list.Select(1)
		_, cmd := screen.handleKeys(keyPress("enter"))
		request := runCommandAs[NewsRequestArticleMsg](t, cmd)
		if request.ArticleID != 2 || !reflect.DeepEqual(request.Path, []string{"Category"}) {
			t.Fatalf("article request = %#v", request)
		}
		if screen.GetPendingArticleID() != 2 {
			t.Fatalf("pending article = %d, want 2", screen.GetPendingArticleID())
		}
		screen.ClearPendingArticleID()
		if screen.GetPendingArticleID() != 0 {
			t.Fatal("pending article was not cleared")
		}

		_, cmd = screen.handleKeys(ctrlKey('p'))
		post := runCommandAs[NewsPostArticleMsg](t, cmd)
		if post.ParentID != 0 {
			t.Fatalf("new article parent = %d, want 0", post.ParentID)
		}
		_, cmd = screen.handleKeys(ctrlKey('b'))
		if cmd != nil {
			t.Fatal("bundle creation enabled while viewing articles")
		}
	})
}

func TestNewsScreenVisibilityFormsAndPresentation(t *testing.T) {
	m := newTestModel(t)
	screen := NewNewsScreen(m)
	articles := buildThreadTree([]newsArticleItem{
		{id: 1, title: "root"},
		{id: 2, title: "child", parentID: 1},
	})
	if got := screen.filterVisibleArticles(articles); len(got) != 1 {
		t.Fatalf("collapsed visible count = %d, want 1", len(got))
	}
	screen.expandedArticles[1] = true
	if got := screen.filterVisibleArticles(articles); len(got) != 2 {
		t.Fatalf("expanded visible count = %d, want 2", len(got))
	}

	back := newsItem{name: "<- Back"}
	bundle := newsItem{name: "Bundle", isBundle: true}
	category := newsItem{name: "Category"}
	if back.Title() != "<- Back" || back.Description() != "" || bundle.FilterValue() != "Bundle" || !strings.Contains(bundle.Title(), "Bundle") || bundle.Description() != "Bundle" || category.Description() != "Category" {
		t.Fatal("news item presentation is incorrect")
	}
	article := newsArticleItem{title: "Subject", poster: "Alice", depth: 1, hasChildren: true}
	if article.FilterValue() != "Subject" || !strings.Contains(article.Title(), "› Subject") || !strings.Contains(article.Description(), "Alice") {
		t.Fatal("article presentation is incorrect")
	}
	article.isExpanded = true
	if !strings.Contains(article.Title(), "∨ Subject") {
		t.Fatalf("expanded title = %q", article.Title())
	}

	screen.InitArticlePostForm("Re: Subject", 42)
	if !screen.IsFormActive() || screen.GetArticlePostForm() == nil || screen.GetReplyParentArticleID() != 42 {
		t.Fatal("article form was not initialized")
	}
	if view := screen.RenderForm(); !strings.Contains(view, "New Article") {
		t.Fatalf("article form view = %q", view)
	}
	screen.ClearArticlePostForm()
	screen.InitBundleForm()
	if screen.GetBundleForm() == nil || !strings.Contains(screen.RenderForm(), "New News Bundle") {
		t.Fatal("bundle form was not initialized")
	}
	screen.ClearBundleForm()
	screen.InitCategoryForm()
	if screen.GetCategoryForm() == nil || !strings.Contains(screen.RenderForm(), "New News Category") {
		t.Fatal("category form was not initialized")
	}
	screen.CancelForm()
	if screen.IsFormActive() || screen.GetReplyParentArticleID() != 0 {
		t.Fatal("CancelForm() left form state active")
	}

	screen.SetSize(110, 45)
	if screen.width != 110 || screen.height != 45 {
		t.Fatalf("news size = %dx%d", screen.width, screen.height)
	}
	screen.SetCategories([]newsItem{{name: "General"}})
	if view := screen.View().Content; !strings.Contains(view, "News") {
		t.Fatalf("news view omitted title: %q", view)
	}
	if len(newNewsBundleDelegate().ShortHelp()) == 0 || len(newNewsArticleDelegate().FullHelp()) == 0 {
		t.Fatal("news delegate help is empty")
	}
}

func TestTasksScreenRendersTaskStatesAndHandlesEscape(t *testing.T) {
	m := newTestModel(t)
	now := time.Now()
	m.taskManager.Add(&Task{
		ID:               "active",
		FileName:         "active.bin",
		Status:           TaskActive,
		TotalBytes:       100,
		TransferredBytes: 150,
		Speed:            10,
	})
	m.taskManager.Add(&Task{
		ID:         "complete",
		FileName:   "done.bin",
		Status:     TaskCompleted,
		TotalBytes: 2048,
		StartTime:  now.Add(-2 * time.Minute),
		EndTime:    now,
	})
	m.taskManager.Add(&Task{ID: "failed", FileName: "failed.bin", Status: TaskFailed, Error: errors.New("broken")})
	m.taskManager.Add(&Task{ID: "failed-empty", FileName: "failed-empty.bin", Status: TaskFailed})

	screen := NewTasksScreen(m)
	if screen.Init() != nil || len(screen.keys.ShortHelp()) != 1 || len(screen.keys.FullHelp()) != 1 {
		t.Fatal("tasks initialization/help is incorrect")
	}
	content := screen.View().Content
	for _, want := range []string{"Active Downloads", "active.bin", "Recent Completed", "done.bin", "failed.bin"} {
		if !strings.Contains(content, want) {
			t.Fatalf("tasks view omitted %q: %q", want, content)
		}
	}
	if got := screen.renderTask(&Task{FileName: "zero", Status: TaskActive}); !strings.Contains(got, "0%") || !strings.Contains(got, "--:--") {
		t.Fatalf("zero-size task = %q", got)
	}
	if got := screen.renderCompletedTask(&Task{FileName: "failed", Status: TaskFailed}); !strings.Contains(got, "Failed") {
		t.Fatalf("failed task = %q", got)
	}

	_, _ = screen.Update(tea.WindowSizeMsg{Width: 120, Height: 50})
	if screen.width != 120 || screen.height != 50 {
		t.Fatalf("tasks size = %dx%d", screen.width, screen.height)
	}
	_, cmd := screen.handleKeys(keyPress("esc"))
	runCommandAs[TasksCancelledMsg](t, cmd)
}

func TestServerScreenKeysChatUsersAndView(t *testing.T) {
	m := newTestModel(t)
	screen := NewServerScreen(m)
	access := hotline.AccessBitmap{}
	access.Set(hotline.AccessNewsReadArt)
	access.Set(hotline.AccessOpenUser)
	screen.SetUserAccess(access)
	screen.SetServerName("Test Server")
	screen.SetUserList([]hotline.User{
		{ID: [2]byte{0, 1}, Name: "Alice", Flags: []byte{0, 0}},
		{ID: [2]byte{0, 2}, Name: "Bob", Flags: []byte{0, 3}},
	})
	if len(screen.keys.ShortHelp()) == 0 || len(screen.keys.FullHelp()) != 1 {
		t.Fatal("server help is empty")
	}

	for _, test := range []struct {
		key  tea.KeyPressMsg
		want tea.Msg
	}{
		{key: keyPress("esc"), want: ServerDisconnectRequestedMsg{}},
		{key: ctrlKey('n'), want: ServerOpenNewsMsg{}},
		{key: ctrlKey('b'), want: ServerOpenMessageBoardMsg{}},
		{key: ctrlKey('f'), want: ServerOpenFilesMsg{}},
		{key: ctrlKey('a'), want: ServerOpenAccountsMsg{}},
		{key: ctrlKey('t'), want: ServerOpenTasksMsg{}},
	} {
		_, cmd := screen.handleKeys(test.key)
		if cmd == nil || reflect.TypeOf(cmd()) != reflect.TypeOf(test.want) {
			t.Fatalf("key %q returned %T, want %T", test.key.String(), cmd(), test.want)
		}
	}

	screen.chatInput.SetValue("hello")
	_, cmd := screen.handleKeys(keyPress("enter"))
	if got := runCommandAs[ServerSendChatMsg](t, cmd); got.Text != "hello" || screen.chatInput.Value() != "" {
		t.Fatalf("chat send = %#v, remaining input %q", got, screen.chatInput.Value())
	}

	_, _ = screen.handleKeys(keyPress("tab"))
	if !screen.focusOnUserList {
		t.Fatal("tab did not focus user list")
	}
	_, _ = screen.handleKeys(specialKey(tea.KeyDown))
	if screen.selectedUserIdx != 1 {
		t.Fatalf("selected user = %d, want 1", screen.selectedUserIdx)
	}
	_, cmd = screen.handleKeys(keyPress("enter"))
	if got := runCommandAs[ServerComposeMessageMsg](t, cmd); got.TargetUserID != ([2]byte{0, 2}) {
		t.Fatalf("compose target = %v", got.TargetUserID)
	}
	_, _ = screen.handleKeys(specialKey(tea.KeyUp))
	if screen.selectedUserIdx != 0 {
		t.Fatalf("selected user after up = %d", screen.selectedUserIdx)
	}
	_, _ = screen.handleKeys(keyPress("tab"))
	if screen.focusOnUserList {
		t.Fatal("second tab did not focus chat")
	}

	screen.AddChatMessage("Alice: a long message that should be retained and wrapped")
	screen.SetSize(90, 35)
	if !strings.Contains(screen.chatContent, "Alice:") || !strings.Contains(screen.wrapChatMessage("hello"), "hello") {
		t.Fatalf("chat content = %q", screen.chatContent)
	}
	if view := screen.View().Content; !strings.Contains(view, "Alice") || !strings.Contains(view, "Bob") {
		t.Fatalf("server view omitted users: %q", view)
	}

	screen.SetUserList(nil)
	if screen.selectedUserIdx != 0 {
		t.Fatalf("empty user list selected index = %d, want 0", screen.selectedUserIdx)
	}
	screen.SetUserAccess(hotline.AccessBitmap{})
	_, cmd = screen.handleKeys(ctrlKey('n'))
	if cmd != nil {
		t.Fatal("news shortcut enabled without access")
	}
	_, cmd = screen.handleKeys(ctrlKey('a'))
	if cmd != nil {
		t.Fatal("accounts shortcut enabled without access")
	}
}

func TestTabBarRendering(t *testing.T) {
	m := newTestModel(t)
	if m.RenderTabBar() != "" || m.TabBarHeight() != 0 {
		t.Fatal("empty model rendered a tab bar")
	}
	m.sessions = []*ServerSession{
		{DisplayName: "A very long active server display name"},
		{Address: "example.org:5500", hasUnreadActivity: true},
	}
	m.activeSessionIndex = 0
	m.width = 100
	bar := ansi.Strip(m.RenderTabBar())
	for _, want := range []string{"Mobius", "F1", "A very long active ser...", "F2", "example.org:...", "*", "ctrl+k +"} {
		if !strings.Contains(bar, want) {
			t.Fatalf("tab bar omitted %q: %q", want, bar)
		}
	}
	if m.TabBarHeight() != 1 {
		t.Fatalf("TabBarHeight() = %d, want 1", m.TabBarHeight())
	}
	updateTabBarStyles()
}

func keyPress(text string) tea.KeyPressMsg {
	return tea.KeyPressMsg(tea.Key{Code: []rune(text)[0], Text: text})
}

func ctrlKey(code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg(tea.Key{Code: code, Mod: tea.ModCtrl})
}

func specialKey(code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg(tea.Key{Code: code})
}

func runCommandAs[T any](t *testing.T, cmd tea.Cmd) T {
	t.Helper()
	var zero T
	if cmd == nil {
		t.Fatalf("command is nil, want %T", zero)
	}
	msg := cmd()
	got, ok := msg.(T)
	if !ok {
		t.Fatalf("command returned %T, want %T", msg, zero)
	}
	return got
}
