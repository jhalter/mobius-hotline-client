package internal

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
)

func TestBookmarkScreenItemsKeysAndDeletion(t *testing.T) {
	m := newTestModel(t)
	bookmarks := []Bookmark{
		{Name: "First", Addr: "first.example:5500", Login: "alice", Password: "secret", TLS: true},
		{Name: "Second", Addr: "second.example:5500"},
	}
	screen := NewBookmarkScreen(bookmarks, m)

	if screen.Init() != nil || len(screen.list.Items()) != 2 {
		t.Fatalf("bookmark initialization: Init() = %v, items = %d", screen.Init(), len(screen.list.Items()))
	}
	item, ok := screen.list.Items()[0].(bookmarkItem)
	if !ok {
		t.Fatalf("first item has type %T, want bookmarkItem", screen.list.Items()[0])
	}
	if cells := item.Cells(); item.FilterValue() != "First first.example:5500" || !reflect.DeepEqual(cells, []string{"First 🔒", "first.example:5500", "alice"}) || item.index != 0 {
		t.Fatalf("bookmark presentation = %q / %q / %d", item.FilterValue(), cells, item.index)
	}
	if cells := screen.list.Items()[1].(bookmarkItem).Cells(); cells[2] != "guest" {
		t.Fatalf("a bookmark without a login shows %q, want guest", cells[2])
	}
	delegate := newBookmarkDelegate(bookmarks, 100)
	if len(delegate.ShortHelp()) != 5 || len(delegate.FullHelp()) != 1 {
		t.Fatalf("bookmark delegate help = %d short groups / %d full groups", len(delegate.ShortHelp()), len(delegate.FullHelp()))
	}

	for _, tt := range []struct {
		key  tea.KeyPressMsg
		want any
	}{
		{key: keyPress("enter"), want: BookmarkSelectedMsg{}},
		{key: keyPress("e"), want: BookmarkEditMsg{}},
		{key: keyPress("n"), want: BookmarkCreateMsg{}},
		{key: specialKey(tea.KeyEscape), want: BookmarkCancelledMsg{}},
	} {
		_, cmd := screen.Update(tt.key)
		switch tt.want.(type) {
		case BookmarkSelectedMsg:
			got := runCommandAs[BookmarkSelectedMsg](t, cmd)
			if got.Bookmark != bookmarks[0] {
				t.Fatalf("selected bookmark = %#v, want %#v", got.Bookmark, bookmarks[0])
			}
		case BookmarkEditMsg:
			got := runCommandAs[BookmarkEditMsg](t, cmd)
			if got.Bookmark != bookmarks[0] || got.Index != 0 {
				t.Fatalf("edit message = %#v", got)
			}
		case BookmarkCreateMsg:
			runCommandAs[BookmarkCreateMsg](t, cmd)
		case BookmarkCancelledMsg:
			runCommandAs[BookmarkCancelledMsg](t, cmd)
		}
	}

	_, cmd := screen.Update(keyPress("x"))
	if len(screen.list.Items()) != 2 {
		t.Fatalf("bookmark count before confirming = %d, want 2", len(screen.list.Items()))
	}
	deleted := runCommandAs[BookmarkDeleteRequestedMsg](t, cmd)
	if deleted.Bookmark != bookmarks[0] {
		t.Fatalf("deleted bookmark = %#v, want %#v", deleted.Bookmark, bookmarks[0])
	}
	_ = screen.deleteBookmark(deleted.Index)
	if len(screen.list.Items()) != 1 {
		t.Fatalf("bookmark count after deletion = %d, want 1", len(screen.list.Items()))
	}

	screen.list.SetItems(nil)
	for _, key := range []tea.KeyPressMsg{keyPress("enter"), keyPress("e"), keyPress("x")} {
		_, cmd = screen.Update(key)
		if cmd != nil {
			t.Fatalf("empty bookmark list key %q returned a command", key.String())
		}
	}
}

func TestBookmarkScreenFilteringSizingViewAndCancellation(t *testing.T) {
	m := newTestModel(t)
	screen := NewBookmarkScreen([]Bookmark{{Name: "Example", Addr: "example.org:5500"}}, m)

	_, _ = screen.Update(keyPress("/"))
	if screen.list.FilterState() != list.Filtering {
		t.Fatalf("filter state = %v, want Filtering", screen.list.FilterState())
	}
	_, _ = screen.Update(keyPress("x"))
	if len(screen.list.Items()) != 1 {
		t.Fatal("delete shortcut removed a bookmark while the filter was active")
	}
	_, cmd := screen.Update(specialKey(tea.KeyEscape))
	if cmd != nil {
		if _, cancelled := cmd().(BookmarkCancelledMsg); cancelled {
			t.Fatal("escape cancelled the screen instead of dismissing the active filter")
		}
	}
	_, cmd = screen.Update(specialKey(tea.KeyEscape))
	runCommandAs[BookmarkCancelledMsg](t, cmd)

	_, _ = screen.Update(tea.WindowSizeMsg{Width: 118, Height: 47})
	if screen.width != 118 || screen.height != 47 {
		t.Fatalf("window update size = %dx%d", screen.width, screen.height)
	}
	screen.SetSize(120, 50)
	if screen.width != 120 || screen.height != 50 {
		t.Fatalf("explicit size = %dx%d", screen.width, screen.height)
	}
	view := ansi.Strip(screen.View().Content)
	if !strings.Contains(view, "Bookmarks") || !strings.Contains(view, "Example") {
		t.Fatalf("bookmark view omitted expected content: %q", view)
	}

	m.NavigateTo(ScreenBookmarks)
	_, _ = m.Update(BookmarkCancelledMsg{})
	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("bookmark cancellation navigated to %v, want home", m.CurrentScreen())
	}
}

func TestTrackerScreenItemsKeysFilteringAndView(t *testing.T) {
	m := newTestModel(t)
	server := hotline.ServerRecord{Name: "Secure Place", Description: "A friendly server", TLSPort: 5501}
	server.NumUsers = 7
	screen := NewTrackerScreen([]hotline.ServerRecord{server}, m)

	item, ok := screen.list.Items()[0].(trackerItem)
	if !ok {
		t.Fatalf("tracker item has type %T", screen.list.Items()[0])
	}
	cells := item.Cells()
	if item.FilterValue() != "Secure Place" || cells[0] != "🔒 Secure Place" ||
		ansi.Strip(cells[1]) != "● 7" || cells[2] != "A friendly server" {
		t.Fatalf("tracker presentation = %q / %q", item.FilterValue(), cells)
	}
	plain := trackerItem{server: hotline.ServerRecord{Name: "Plain"}}
	if cells := plain.Cells(); cells[0] != "Plain" || cells[1] != "–" {
		t.Fatalf("plain tracker cells = %q", cells)
	}
	delegate := newTrackerDelegate()
	if len(delegate.ShortHelp()) != 3 || len(delegate.FullHelp()) != 1 {
		t.Fatal("tracker delegate help is incomplete")
	}

	_, cmd := screen.Update(keyPress("enter"))
	selected := runCommandAs[TrackerServerSelectedMsg](t, cmd)
	if string(selected.Server.Name) != "Secure Place" {
		t.Fatalf("selected server = %q", selected.Server.Name)
	}
	_, cmd = screen.Update(specialKey(tea.KeyEscape))
	runCommandAs[TrackerCancelledMsg](t, cmd)

	_, _ = screen.Update(keyPress("/"))
	if screen.list.FilterState() != list.Filtering {
		t.Fatalf("tracker filter state = %v", screen.list.FilterState())
	}
	_, cmd = screen.Update(keyPress("enter"))
	if cmd != nil {
		if _, selectedWhileFiltering := cmd().(TrackerServerSelectedMsg); selectedWhileFiltering {
			t.Fatal("enter selected a tracker server while filtering")
		}
	}

	_, _ = screen.Update(tea.WindowSizeMsg{Width: 119, Height: 46})
	if screen.width != 119 || screen.height != 46 {
		t.Fatalf("tracker window size = %dx%d", screen.width, screen.height)
	}
	screen.SetSize(121, 48)
	view := ansi.Strip(screen.View().Content)
	if !strings.Contains(view, "Tracker Servers") || !strings.Contains(view, "Secure Place") {
		t.Fatalf("tracker view omitted content: %q", view)
	}
	if screen.list.Width() != 113 || screen.list.Height() != 41 {
		t.Fatalf("tracker list size after SetSize = %dx%d, want 113x41", screen.list.Width(), screen.list.Height())
	}
}

func TestTrackerScreenEmptyAndDeterministicConnectionError(t *testing.T) {
	m := newTestModel(t)
	screen := NewTrackerScreen(nil, m)
	if screen.Init() != nil || len(screen.list.Items()) != 0 {
		t.Fatal("empty tracker screen initialized incorrectly")
	}
	_, cmd := screen.Update(keyPress("enter"))
	if cmd != nil {
		t.Fatal("empty tracker screen selected a server")
	}

	msg := fetchTrackerList("missing-port")()
	errMsg, ok := msg.(errorMsg)
	if !ok || !strings.Contains(errMsg.text, "not a valid tracker address") || !strings.Contains(errMsg.text, "missing port") {
		t.Fatalf("invalid tracker address returned %#v", msg)
	}

	m.NavigateTo(ScreenTracker)
	_, _ = m.Update(TrackerCancelledMsg{})
	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("tracker cancellation navigated to %v", m.CurrentScreen())
	}
}

func TestQuickMenuNavigationActionsAndView(t *testing.T) {
	m := newTestModel(t)
	screen := NewQuickMenuScreen(m)
	if screen.Init() != nil || screen.selectedIndex != 0 {
		t.Fatal("quick menu initialized incorrectly")
	}

	_, _ = screen.Update(specialKey(tea.KeyUp))
	if screen.selectedIndex != 5 {
		t.Fatalf("up wrapped to %d, want 5", screen.selectedIndex)
	}
	_, _ = screen.Update(specialKey(tea.KeyDown))
	if screen.selectedIndex != 0 {
		t.Fatalf("down wrapped to %d, want 0", screen.selectedIndex)
	}
	_, _ = screen.Update(specialKey(tea.KeyUp))
	if screen.selectedIndex != 5 {
		t.Fatalf("up wrapped to %d, want 5", screen.selectedIndex)
	}

	for _, tt := range []struct {
		key  tea.KeyPressMsg
		want any
	}{
		{key: keyPress("j"), want: QuickMenuJoinServerMsg{}},
		{key: keyPress("b"), want: QuickMenuBookmarksMsg{}},
		{key: keyPress("t"), want: QuickMenuTrackerMsg{}},
		{key: keyPress("s"), want: QuickMenuSettingsMsg{}},
		{key: specialKey(tea.KeyEscape), want: QuickMenuCancelledMsg{}},
	} {
		_, cmd := screen.Update(tt.key)
		got := cmd()
		switch tt.want.(type) {
		case QuickMenuJoinServerMsg:
			if _, ok := got.(QuickMenuJoinServerMsg); !ok {
				t.Fatalf("key %q returned %T", tt.key.String(), got)
			}
		case QuickMenuBookmarksMsg:
			if _, ok := got.(QuickMenuBookmarksMsg); !ok {
				t.Fatalf("key %q returned %T", tt.key.String(), got)
			}
		case QuickMenuTrackerMsg:
			if _, ok := got.(QuickMenuTrackerMsg); !ok {
				t.Fatalf("key %q returned %T", tt.key.String(), got)
			}
		case QuickMenuSettingsMsg:
			if _, ok := got.(QuickMenuSettingsMsg); !ok {
				t.Fatalf("key %q returned %T", tt.key.String(), got)
			}
		case QuickMenuCancelledMsg:
			if _, ok := got.(QuickMenuCancelledMsg); !ok {
				t.Fatalf("key %q returned %T", tt.key.String(), got)
			}
		}
	}

	for index, want := range []any{QuickMenuJoinServerMsg{}, QuickMenuBookmarksMsg{}, QuickMenuTrackerMsg{}, QuickMenuTransfersMsg{}, QuickMenuLogsMsg{}, QuickMenuSettingsMsg{}} {
		screen.selectedIndex = index
		_, cmd := screen.Update(keyPress("enter"))
		if got := cmd(); reflect.TypeOf(got) != reflect.TypeOf(want) {
			t.Fatalf("enter at index %d returned %T, want %T", index, got, want)
		}
	}
	screen.selectedIndex = 99
	_, cmd := screen.selectCurrent()
	if cmd != nil {
		t.Fatal("invalid quick-menu index returned a command")
	}

	_, _ = screen.Update(tea.WindowSizeMsg{Width: 88, Height: 31})
	if screen.width != 88 || screen.height != 31 {
		t.Fatalf("quick-menu size = %dx%d", screen.width, screen.height)
	}
	view := ansi.Strip(screen.View().Content)
	for _, text := range []string{"Join Server", "Bookmarks", "Browse Tracker", "Settings"} {
		if !strings.Contains(view, text) {
			t.Fatalf("quick-menu view omitted %q: %q", text, view)
		}
	}
	if !strings.Contains(ansi.Strip(screen.renderItem(1, "b", "Bookmarks")), "(b) Bookmarks") {
		t.Fatal("quick-menu item rendering omitted its hotkey or label")
	}
}

func TestQuickMenuMessageTransitions(t *testing.T) {
	t.Run("cancel", func(t *testing.T) {
		m := newTestModel(t)
		m.PushScreen(ScreenQuickMenu)
		_, _ = m.Update(QuickMenuCancelledMsg{})
		if m.CurrentScreen() != ScreenHome {
			t.Fatalf("cancel left current screen at %v", m.CurrentScreen())
		}
	})

	t.Run("bookmarks", func(t *testing.T) {
		m := newTestModel(t)
		m.prefs.Bookmarks = []Bookmark{{Name: "Saved", Addr: "saved.example:5500"}}
		m.PushScreen(ScreenQuickMenu)
		_, cmd := m.Update(QuickMenuBookmarksMsg{})
		if cmd != nil || m.CurrentScreen() != ScreenBookmarks || m.bookmarkScreen == nil {
			t.Fatalf("bookmark transition: cmd=%v screen=%v model=%p", cmd, m.CurrentScreen(), m.bookmarkScreen)
		}
	})

	t.Run("join", func(t *testing.T) {
		m := newTestModel(t)
		m.PushScreen(ScreenQuickMenu)
		_, cmd := m.Update(QuickMenuJoinServerMsg{})
		if m.CurrentScreen() != ScreenJoinServer || m.joinServerScreen == nil || cmd == nil {
			t.Fatalf("join transition: screen=%v model=%p cmd=%v", m.CurrentScreen(), m.joinServerScreen, cmd)
		}
	})

	t.Run("tracker", func(t *testing.T) {
		m := newTestModel(t)
		m.prefs.Trackers = []string{"missing-port"}
		m.PushScreen(ScreenQuickMenu)
		_, cmd := m.Update(QuickMenuTrackerMsg{})
		if m.CurrentScreen() != ScreenLoading || m.loadingScreen == nil || cmd == nil {
			t.Fatalf("tracker transition: screen=%v model=%p cmd=%v", m.CurrentScreen(), m.loadingScreen, cmd)
		}
	})
}

func TestModalScreenDefaultsEscapeSizingAndView(t *testing.T) {
	m := newTestModel(t)
	screen := NewModalScreen(ModalTypeError, "Problem", strings.Repeat("details ", 20), nil, m)
	if screen.modalType != ModalTypeError || screen.GetTitle() != "Problem" || len(screen.buttons) != 1 || screen.buttons[0] != "OK" || screen.form == nil {
		t.Fatalf("modal initialization = type %v title %q buttons %#v form %p", screen.modalType, screen.GetTitle(), screen.buttons, screen.form)
	}
	if screen.Init() == nil {
		t.Fatal("modal form initialization command is nil")
	}
	_, cmd := screen.Update(specialKey(tea.KeyEscape))
	runCommandAs[ModalCancelledMsg](t, cmd)

	_, _ = screen.Update(tea.WindowSizeMsg{Width: 91, Height: 29})
	if screen.width != 91 || screen.height != 29 {
		t.Fatalf("modal size = %dx%d", screen.width, screen.height)
	}
	view := ansi.Strip(screen.View().Content)
	for _, text := range []string{"Problem", "details", "OK"} {
		if !strings.Contains(view, text) {
			t.Fatalf("modal view omitted %q: %q", text, view)
		}
	}
}

func TestModalScreenFormCompletionMessages(t *testing.T) {
	m := newTestModel(t)

	for _, tt := range []struct {
		name      string
		modalType ModalType
		title     string
		buttons   []string
		want      string
	}{
		{name: "single button", modalType: ModalTypeError, title: "Problem", buttons: nil, want: "OK"},
		{name: "affirmative button", modalType: ModalTypeDisconnect, title: "Disconnect?", buttons: []string{"Stay", "Leave"}, want: "Leave"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			screen := NewModalScreen(tt.modalType, tt.title, "content", tt.buttons, m)
			clicked := completeModal(t, screen)
			if clicked.Title != tt.title || clicked.ButtonClicked != tt.want || clicked.Type != tt.modalType {
				t.Fatalf("modal completion = %#v", clicked)
			}
		})
	}
}

func completeModal(t *testing.T, screen *ModalScreen) ModalButtonClickedMsg {
	t.Helper()

	_, cmd := screen.Update(keyPress("enter"))
	if cmd == nil {
		t.Fatal("enter did not advance the modal form")
	}
	for attempts := 0; attempts < 4; attempts++ {
		msg := cmd()
		if clicked, ok := msg.(ModalButtonClickedMsg); ok {
			return clicked
		}
		_, cmd = screen.Update(msg)
		if cmd == nil {
			break
		}
	}
	t.Fatal("modal form did not produce a button-clicked message")
	return ModalButtonClickedMsg{}
}

func TestFilePickerScreenSelectsFileAndTracksLocation(t *testing.T) {
	dir := t.TempDir()
	filePath := dir + string(os.PathSeparator) + "upload.txt"
	if err := os.WriteFile(filePath, []byte("payload"), 0o600); err != nil {
		t.Fatalf("create picker fixture: %v", err)
	}
	m := newTestModel(t)
	screen := NewFilePickerScreen(dir, m)
	if screen.filePicker.CurrentDirectory != dir || screen.GetLastLocation() != dir || screen.filePicker.ShowHidden || screen.filePicker.ShowPermissions {
		t.Fatal("file picker initialization did not preserve its requested settings")
	}

	cmd := screen.Init()
	if cmd == nil {
		t.Fatal("file picker initialization command is nil")
	}
	_, _ = screen.Update(cmd())
	if view := ansi.Strip(screen.View().Content); !strings.Contains(view, "Select file or folder to upload") || !strings.Contains(view, "upload.txt") {
		t.Fatalf("file-picker view omitted fixture: %q", view)
	}
	_, cmd = screen.Update(keyPress("enter"))
	selected := runCommandAs[FilePickerFileSelectedMsg](t, cmd)
	if selected.Path != filePath || screen.GetLastLocation() != dir {
		t.Fatalf("selection = %q, last location = %q", selected.Path, screen.GetLastLocation())
	}

	_, cmd = screen.Update(specialKey(tea.KeyEscape))
	runCommandAs[FilePickerCancelledMsg](t, cmd)
	_, _ = screen.Update(tea.WindowSizeMsg{Width: 101, Height: 42})
	// The frame, with the title in its border, and the margin take six rows,
	// then a blank line and the help.
	if screen.width != 101 || screen.height != 42 || screen.filePicker.Height() != 34 {
		t.Fatalf("file-picker size = %dx%d, component height = %d", screen.width, screen.height, screen.filePicker.Height())
	}
}

func TestFilePickerScreenDelegatesCancellationAndMissingSessionSelection(t *testing.T) {
	m := newTestModel(t)
	screen := NewFilePickerScreen(t.TempDir(), m)
	m.filePickerScreen = screen
	m.PushScreen(ScreenFilePicker)
	_, _ = m.Update(FilePickerCancelledMsg{})
	if m.CurrentScreen() != ScreenHome || m.lastPickerLocation != screen.GetLastLocation() {
		t.Fatalf("picker cancellation: screen=%v last=%q", m.CurrentScreen(), m.lastPickerLocation)
	}

	m.PushScreen(ScreenFilePicker)
	_, cmd := m.Update(FilePickerFileSelectedMsg{Path: "not-used-without-session"})
	msg := runCommandAs[errorMsg](t, cmd)
	if msg.text != "No active server connection" || m.CurrentScreen() != ScreenHome {
		t.Fatalf("missing-session selection returned %#v on screen %v", msg, m.CurrentScreen())
	}
}

func TestLogsScreenContentScrollingSizingAndCancellation(t *testing.T) {
	m := newTestModel(t)
	buffer := &DebugBuffer{}
	_, _ = buffer.Write([]byte(strings.Repeat("initial log line\n", 60)))
	screen := NewLogsScreen(buffer, m)
	if screen.Init() != nil || len(screen.keys.ShortHelp()) != 2 || len(screen.keys.FullHelp()) != 2 {
		t.Fatal("logs initialization or help is incomplete")
	}
	screen.SetSize(80, 20)
	if screen.viewport.Width() != 70 || screen.viewport.Height() != 11 {
		t.Fatalf("logs viewport size = %dx%d", screen.viewport.Width(), screen.viewport.Height())
	}
	if !strings.Contains(ansi.Strip(screen.View().Content), "Logs") {
		t.Fatal("logs view omitted title")
	}

	before := screen.viewport.YOffset()
	_, _ = screen.Update(specialKey(tea.KeyUp))
	if screen.viewport.YOffset() >= before {
		t.Fatalf("up did not scroll logs: before=%d after=%d", before, screen.viewport.YOffset())
	}
	_, _ = screen.Update(specialKey(tea.KeyDown))

	_, _ = buffer.Write([]byte("new tail marker\n"))
	screen.RefreshContent()
	if !strings.Contains(screen.viewport.View(), "new tail marker") || screen.viewport.ScrollPercent() != 1 {
		t.Fatal("RefreshContent did not replace content and move to the bottom")
	}
	_, cmd := screen.Update(specialKey(tea.KeyEscape))
	runCommandAs[LogsCancelledMsg](t, cmd)
	_, _ = screen.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	if screen.width != 90 || screen.height != 30 {
		t.Fatalf("logs window size = %dx%d", screen.width, screen.height)
	}

	m.PushScreen(ScreenLogs)
	_, _ = m.Update(LogsCancelledMsg{})
	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("logs cancellation left screen at %v", m.CurrentScreen())
	}
}

func TestMessageBoardScreenContentKeysAccessAndSizing(t *testing.T) {
	m := newTestModel(t)
	content := strings.Repeat("board message line\n", 50)
	screen := NewMessageBoardScreen(content, m)
	if screen.Init() != nil || screen.content != content || len(screen.keys.ShortHelp()) != 3 || len(screen.keys.FullHelp()) != 2 {
		t.Fatal("message-board initialization or help is incomplete")
	}
	if screen.width != m.width || screen.height != m.sessionScreenHeight() {
		t.Fatalf("initial message-board size = %dx%d, want %dx%d", screen.width, screen.height, m.width, m.sessionScreenHeight())
	}
	screen.SetSize(82, 22)
	// The frame, with the title in its border, and the margin take six rows,
	// then a blank line and the help.
	if screen.viewport.Width() != 72 || screen.viewport.Height() != 14 {
		t.Fatalf("message-board viewport size = %dx%d", screen.viewport.Width(), screen.viewport.Height())
	}
	view := ansi.Strip(screen.View().Content)
	if !strings.Contains(view, "Message Board") || !strings.Contains(view, "board message") {
		t.Fatalf("message-board view omitted expected content: %q", view)
	}

	before := screen.viewport.YOffset()
	_, _ = screen.Update(specialKey(tea.KeyDown))
	if screen.viewport.YOffset() <= before {
		t.Fatalf("down did not scroll message board: before=%d after=%d", before, screen.viewport.YOffset())
	}
	_, cmd := screen.Update(specialKey(tea.KeyEscape))
	runCommandAs[MessageBoardCancelledMsg](t, cmd)

	access := hotline.AccessBitmap{}
	screen.SetUserAccess(access)
	if screen.keys.Post.Enabled() {
		t.Fatal("post binding remained enabled without news-post access")
	}
	_, cmd = screen.Update(ctrlKey('p'))
	if cmd != nil {
		t.Fatal("ctrl+p requested a post without news-post access")
	}
	access.Set(hotline.AccessNewsPostArt)
	screen.SetUserAccess(access)
	if !screen.keys.Post.Enabled() {
		t.Fatal("post binding remained disabled with news-post access")
	}
	_, cmd = screen.Update(ctrlKey('p'))
	runCommandAs[MessageBoardPostRequestedMsg](t, cmd)

	_, _ = screen.Update(tea.WindowSizeMsg{Width: 96, Height: 34})
	if screen.width != 96 || screen.height != 34 {
		t.Fatalf("message-board window size = %dx%d", screen.width, screen.height)
	}
}

func TestMessageBoardScreenMessageTransitions(t *testing.T) {
	m := newTestModel(t)
	activateTestSessionScreen(m, "message-board-transitions", ScreenMessageBoard)
	_, _ = m.Update(MessageBoardCancelledMsg{})
	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("message-board cancellation left screen at %v", m.CurrentScreen())
	}

	_, cmd := m.Update(MessageBoardPostRequestedMsg{})
	if cmd != nil || m.CurrentScreen() != ScreenHome {
		t.Fatalf("post without an active session returned cmd=%v or changed screen to %v", cmd, m.CurrentScreen())
	}
}

func TestMessageBoardHandlerPropagatesEstablishedAccess(t *testing.T) {
	for _, tt := range []struct {
		name    string
		allowed bool
	}{
		{name: "post denied"},
		{name: "post allowed", allowed: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := newTestModel(t)
			session := newTestSession("message-board-access")
			if tt.allowed {
				session.userAccess.Set(hotline.AccessNewsPostArt)
			}
			m.sessions = []*ServerSession{session}
			m.activeSessionIndex = 0

			awaitPanel(m, session, ScreenMessageBoard)
			_, _ = m.handleMessageBoardMsg(messageBoardMsg{text: "existing content"})
			if session.messageBoardScreen == nil {
				t.Fatal("message-board handler did not create a screen")
			}
			if got := session.messageBoardScreen.keys.Post.Enabled(); got != tt.allowed {
				t.Fatalf("post binding enabled = %v, want %v", got, tt.allowed)
			}
		})
	}
}
