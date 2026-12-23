package internal

import (
	"errors"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"charm.land/bubbles/v2/progress"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestHomeScreenLifecycleAndPresentation(t *testing.T) {
	m := newTestModel(t)
	m.welcomeBanner = "Welcome Test Banner"
	screen := NewHomeScreen(m)
	if screen.Init() != nil {
		t.Fatal("home Init unexpectedly returned a command")
	}
	if screen.width != m.width || screen.height != m.height || screen.welcomeBanner != m.welcomeBanner {
		t.Fatalf("home constructor state = %#v", screen)
	}
	view := screen.View()
	for _, want := range []string{"Welcome Test Banner", "Join Server", "Bookmarks", "Browse Tracker", "Settings", "Quit"} {
		if !strings.Contains(ansi.Strip(view.Content), want) {
			t.Fatalf("home view omitted %q: %q", want, ansi.Strip(view.Content))
		}
	}

	updated, cmd := screen.Update(tea.WindowSizeMsg{Width: 78, Height: 26})
	if updated != screen || cmd != nil || screen.width != 78 || screen.height != 26 {
		t.Fatalf("home resize = model %T, cmd %v, size %dx%d", updated, cmd != nil, screen.width, screen.height)
	}
	screen.SetSize(64, 22)
	if screen.width != 64 || screen.height != 22 {
		t.Fatalf("home SetSize = %dx%d", screen.width, screen.height)
	}
	_, cmd = screen.Update(struct{}{})
	if cmd != nil {
		t.Fatal("home unknown message returned a command")
	}
	_, cmd = screen.handleKeys(keyPress("x"))
	if cmd != nil {
		t.Fatal("home unknown key returned a command")
	}
}

func TestHomeRootRoutesActionsAndNavigation(t *testing.T) {
	t.Run("join server", func(t *testing.T) {
		m := newTestModel(t)
		_, cmd := m.Update(HomeJoinServerMsg{})
		if cmd == nil || m.joinServerScreen == nil || m.CurrentScreen() != ScreenJoinServer {
			t.Fatalf("join action = cmd %v, screen model %v, current %v", cmd != nil, m.joinServerScreen != nil, m.CurrentScreen())
		}
	})

	t.Run("bookmarks", func(t *testing.T) {
		m := newTestModel(t)
		m.prefs.Bookmarks = []Bookmark{{Name: "Saved", Addr: "saved.example:5500"}}
		_, cmd := m.Update(HomeBookmarksMsg{})
		if cmd != nil || m.bookmarkScreen == nil || m.CurrentScreen() != ScreenBookmarks || len(m.bookmarkScreen.list.Items()) != 1 {
			t.Fatalf("bookmarks action = cmd %v, screen model %v, current %v", cmd != nil, m.bookmarkScreen != nil, m.CurrentScreen())
		}
	})

	t.Run("tracker", func(t *testing.T) {
		m := newTestModel(t)
		m.prefs.Trackers = []string{"tracker.invalid"}
		_, cmd := m.Update(HomeTrackerMsg{})
		if cmd == nil || m.loadingScreen == nil || m.CurrentScreen() != ScreenLoading || m.loadingScreen.message != "Connecting to tracker..." {
			t.Fatalf("tracker action = cmd %v, loading %v, current %v", cmd != nil, m.loadingScreen != nil, m.CurrentScreen())
		}
		// The batch is intentionally not executed: it contains the external
		// tracker request. This test covers the synchronous navigation state.
	})

	t.Run("settings", func(t *testing.T) {
		m := newTestModel(t)
		m.prefs.Username = "Alice"
		_, cmd := m.Update(HomeSettingsMsg{})
		if cmd == nil || m.settingsScreen == nil || m.CurrentScreen() != ScreenSettings || m.settingsScreen.username != "Alice" {
			t.Fatalf("settings action = cmd %v, settings %v, current %v", cmd != nil, m.settingsScreen != nil, m.CurrentScreen())
		}
	})

	t.Run("quit", func(t *testing.T) {
		m := newTestModel(t)
		_, cmd := m.Update(HomeQuitMsg{})
		if cmd == nil {
			t.Fatal("quit action returned no command")
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatalf("quit command returned %T", cmd())
		}
	})

	t.Run("refresh banner", func(t *testing.T) {
		m := newTestModel(t)
		m.bannerPicker = func() (string, error) { return "fresh banner", nil }
		m.welcomeBanner = "stale sentinel"
		m.homeScreen.welcomeBanner = m.welcomeBanner
		_, cmd := m.Update(HomeRefreshBannerMsg{})
		if cmd != nil || m.homeScreen.welcomeBanner == "stale sentinel" || m.homeScreen.welcomeBanner == "" {
			t.Fatalf("refreshed banner = %q, cmd %v", m.homeScreen.welcomeBanner, cmd != nil)
		}
		if m.welcomeBanner != m.homeScreen.welcomeBanner {
			t.Fatalf("model banner %q differs from screen banner %q", m.welcomeBanner, m.homeScreen.welcomeBanner)
		}
	})
}

func TestLoadingScreenLifecycleAnimationAndCancellation(t *testing.T) {
	m := newTestModel(t)
	screen, initialCmd := NewLoadingScreen("Connecting safely", m)
	if screen.message != "Connecting safely" || screen.width != m.width || screen.height != m.height || initialCmd == nil || screen.Init() == nil {
		t.Fatalf("loading constructor state = %#v, command %v", screen, initialCmd != nil)
	}
	if screen.spinner.Spinner.Frames[0] == "" {
		t.Fatal("loading spinner has no frames")
	}
	view := ansi.Strip(screen.View().Content)
	if !strings.Contains(view, "Loading") || !strings.Contains(view, "Connecting safely") {
		t.Fatalf("loading view omitted content: %q", view)
	}

	before := screen.spinner.View()
	updated, cmd := screen.Update(screen.spinner.Tick())
	after := screen.spinner.View()
	if updated != screen || cmd == nil || before == after {
		t.Fatalf("spinner update = model %T, cmd %v, before %q, after %q", updated, cmd != nil, before, after)
	}
	_, cmd = screen.Update(spinner.TickMsg{ID: screen.spinner.ID() + 1})
	if cmd != nil {
		t.Fatal("loading screen accepted another spinner's tick")
	}

	_, cmd = screen.Update(keyPress("x"))
	if cmd != nil {
		t.Fatal("loading ordinary key returned a command")
	}
	_, cmd = screen.Update(struct{}{})
	if cmd != nil {
		t.Fatal("loading unknown message returned a command")
	}
	_, cmd = screen.Update(tea.WindowSizeMsg{Width: 76, Height: 28})
	if cmd != nil || screen.width != 76 || screen.height != 28 {
		t.Fatalf("loading resize = cmd %v, size %dx%d", cmd != nil, screen.width, screen.height)
	}
	screen.SetSize(62, 21)
	if screen.width != 62 || screen.height != 21 {
		t.Fatalf("loading SetSize = %dx%d", screen.width, screen.height)
	}

	m.loadingScreen = screen
	m.screenHistory = []Screen{ScreenHome, ScreenLoading}
	_, cmd = screen.Update(specialKey(tea.KeyEscape))
	cancelled := runCommandAs[LoadingCancelledMsg](t, cmd)
	_, cmd = m.Update(cancelled)
	if cmd != nil || m.CurrentScreen() != ScreenHome {
		t.Fatalf("loading cancellation = cmd %v, screen %v", cmd != nil, m.CurrentScreen())
	}
}

func TestTasksScreenLifecycleAndNavigation(t *testing.T) {
	m := newTestModel(t)
	screen := NewTasksScreen(m)
	if screen.model != m || screen.width != m.width || screen.height != m.height || screen.Init() != nil {
		t.Fatalf("tasks constructor state = %#v", screen)
	}
	if len(screen.keys.ShortHelp()) != 3 || len(screen.keys.FullHelp()) != 1 || !screen.keys.Back.Enabled() {
		t.Fatalf("tasks key help = short %#v, full %#v", screen.keys.ShortHelp(), screen.keys.FullHelp())
	}
	view := screen.View()
	if !strings.Contains(ansi.Strip(view.Content), "Transfers") || !strings.Contains(ansi.Strip(view.Content), "No active transfers") || strings.Contains(ansi.Strip(view.Content), "Recently Completed") {
		t.Fatalf("empty tasks view = %q", ansi.Strip(view.Content))
	}

	updated, cmd := screen.Update(tea.WindowSizeMsg{Width: 88, Height: 33})
	if updated != screen || cmd != nil || screen.width != 88 || screen.height != 33 {
		t.Fatalf("tasks resize = model %T, cmd %v, size %dx%d", updated, cmd != nil, screen.width, screen.height)
	}
	screen.SetSize(70, 25)
	if screen.width != 70 || screen.height != 25 {
		t.Fatalf("tasks SetSize = %dx%d", screen.width, screen.height)
	}
	_, cmd = screen.Update(keyPress("x"))
	if cmd != nil {
		t.Fatal("tasks ordinary key returned a command")
	}
	_, cmd = screen.Update(struct{}{})
	if cmd != nil {
		t.Fatal("tasks unknown message returned a command")
	}

	m.tasksScreen = screen
	m.screenHistory = []Screen{ScreenHome, ScreenTasks}
	_, cmd = screen.Update(specialKey(tea.KeyEscape))
	cancelled := runCommandAs[TasksCancelledMsg](t, cmd)
	_, cmd = m.Update(cancelled)
	if cmd != nil || m.CurrentScreen() != ScreenHome {
		t.Fatalf("task key cancellation = cmd %v, screen %v", cmd != nil, m.CurrentScreen())
	}

	m.screenHistory = []Screen{ScreenHome, ScreenTasks}
	_, cmd = m.Update(TasksCancelledMsg{})
	if cmd != nil || m.CurrentScreen() != ScreenHome {
		t.Fatalf("direct task cancellation = cmd %v, screen %v", cmd != nil, m.CurrentScreen())
	}
}

func TestTasksScreenFansOutProgressFrames(t *testing.T) {
	m := newTestModel(t)
	screen := NewTasksScreen(m)
	first := progress.New()
	second := progress.New()
	frameCmd := first.SetPercent(0.75)
	_ = second.SetPercent(0.50)
	m.taskProgress["first"] = first
	m.taskProgress["second"] = second
	firstBefore := first.View()
	secondBefore := second.View()

	frame, ok := frameCmd().(progress.FrameMsg)
	if !ok {
		t.Fatalf("progress frame command returned %T", frameCmd())
	}
	updated, cmd := screen.Update(frame)
	if updated != screen || cmd == nil {
		t.Fatalf("progress update = model %T, cmd %v", updated, cmd != nil)
	}
	if got := m.taskProgress["first"].View(); got == firstBefore {
		t.Fatalf("matching progress model did not advance: %q", got)
	}
	if got := m.taskProgress["second"].View(); got != secondBefore {
		t.Fatalf("nonmatching progress model advanced from %q to %q", secondBefore, got)
	}
	if len(m.taskProgress) != 2 {
		t.Fatalf("progress fan-out changed map size to %d", len(m.taskProgress))
	}

	emptyModel := newTestModel(t)
	emptyScreen := NewTasksScreen(emptyModel)
	_, cmd = emptyScreen.Update(frame)
	if cmd != nil {
		t.Fatal("empty progress fan-out returned a command")
	}
}

func TestTasksScreenRendersProgressBoundariesAndResults(t *testing.T) {
	m := newTestModel(t)
	now := time.Now()
	m.taskManager.Add(&Task{ID: "pending", FileName: "queued.bin", Status: TaskPending, TotalBytes: 10})
	m.taskManager.Add(&Task{
		ID:               "over",
		FileName:         "over.bin",
		Status:           TaskActive,
		TotalBytes:       100,
		TransferredBytes: 150,
		Speed:            10,
	})
	m.taskManager.Add(&Task{
		ID:         "done",
		FileName:   "done.bin",
		Status:     TaskCompleted,
		TotalBytes: 2048,
		StartTime:  now.Add(-90 * time.Second),
		EndTime:    now,
	})
	m.taskManager.Add(&Task{ID: "failed", FileName: "failed.bin", Status: TaskFailed, Error: errors.New("disk full")})
	m.taskManager.Add(&Task{ID: "failed-generic", FileName: "generic.bin", Status: TaskFailed})
	screen := NewTasksScreen(m)

	view := ansi.Strip(screen.View().Content)
	for _, want := range []string{"Active Transfers", "queued.bin", "over.bin", "Recently Completed", "done.bin", "failed.bin", "disk full", "generic.bin", "Failed"} {
		if !strings.Contains(view, want) {
			t.Fatalf("tasks view omitted %q: %q", want, view)
		}
	}

	zero := screen.renderTask(&Task{FileName: "zero.bin", Status: TaskActive}, 80)
	if !strings.Contains(zero, "0%") || !strings.Contains(zero, "0 B / 0 B") || !strings.Contains(zero, "ETA: --:--") || lipgloss.Width(strings.Split(zero, "\n")[1]) != 40 {
		t.Fatalf("zero-size task = %q", zero)
	}
	over := screen.renderTask(m.taskManager.Get("over"), 80)
	if !strings.Contains(over, "100%") || lipgloss.Width(strings.Split(over, "\n")[1]) != 40 || strings.Contains(over, "ETA: -") || !strings.Contains(over, "ETA: 0:00") {
		t.Fatalf("over-complete task = %q", over)
	}
}
