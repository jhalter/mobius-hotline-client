package internal

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

func TestModelNavigationKeepsSessionHistoryInSync(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("one")
	m.sessions = append(m.sessions, session)
	m.activeSessionIndex = 0

	m.PushScreen(ScreenNews)
	if got := m.CurrentScreen(); got != ScreenNews {
		t.Fatalf("CurrentScreen() = %v, want %v", got, ScreenNews)
	}
	if got := session.CurrentScreen(); got != ScreenNews {
		t.Fatalf("session.CurrentScreen() = %v, want %v", got, ScreenNews)
	}

	m.ReplaceScreen(ScreenFiles)
	if got := m.CurrentScreen(); got != ScreenFiles {
		t.Fatalf("CurrentScreen() after replace = %v, want %v", got, ScreenFiles)
	}
	if got := session.CurrentScreen(); got != ScreenFiles {
		t.Fatalf("session.CurrentScreen() after replace = %v, want %v", got, ScreenFiles)
	}

	if got := m.PopScreen(); got != ScreenHome {
		t.Fatalf("PopScreen() = %v, want %v", got, ScreenHome)
	}
	if got := session.CurrentScreen(); got != ScreenServerUI {
		t.Fatalf("session.CurrentScreen() after pop = %v, want %v", got, ScreenServerUI)
	}
}

func TestSessionMessagesUpdateOnlyOriginatingSession(t *testing.T) {
	m := newTestModel(t)
	one := newTestSession("one")
	two := newTestSession("two")
	one.userList = []hotline.User{{ID: 1, Name: "Before"}}
	two.userList = []hotline.User{{ID: 2, Name: "Other"}}
	m.sessions = []*ServerSession{one, two}
	m.activeSessionIndex = 1

	_, _ = m.Update(SessionMsg{
		SessionID: one.ID,
		Msg: userChangedMsg{user: hotline.User{
			ID:   1,
			Name: "After",
		}},
	})

	if got := one.userList[0].Name; got != "After" {
		t.Fatalf("originating session user name = %q, want After", got)
	}
	if got := two.userList[0].Name; got != "Other" {
		t.Fatalf("active, non-originating session changed to %q", got)
	}

	wantAccess := hotline.AccessBitmap{0x80, 0x01}
	_, _ = m.Update(SessionMsg{SessionID: one.ID, Msg: userAccessMsg{access: wantAccess}})
	if one.userAccess != wantAccess {
		t.Fatalf("originating session access = %v, want %v", one.userAccess, wantAccess)
	}
	if two.userAccess != (hotline.AccessBitmap{}) {
		t.Fatalf("non-originating session access changed to %v", two.userAccess)
	}

	_, _ = m.Update(SessionMsg{SessionID: one.ID, Msg: userDeletedMsg{userID: 1}})
	if len(one.userList) != 0 {
		t.Fatalf("originating session has %d users after delete, want 0", len(one.userList))
	}
	if len(two.userList) != 1 {
		t.Fatalf("non-originating session has %d users, want 1", len(two.userList))
	}
}

func TestUnknownSessionMessageIsIgnored(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("one")
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0

	_, cmd := m.Update(SessionMsg{
		SessionID: "missing",
		Msg:       userChangedMsg{user: hotline.User{Name: "Nobody"}},
	})
	if cmd != nil {
		t.Fatal("unknown session message returned a command")
	}
	if len(session.userList) != 0 {
		t.Fatalf("known session received %d users, want 0", len(session.userList))
	}
}

func TestTaskMessagesAreReducedByModelUpdate(t *testing.T) {
	m := newTestModel(t)
	task := &Task{
		ID:         "task-1",
		Status:     TaskActive,
		TotalBytes: 100,
		StartTime:  time.Now(),
	}
	m.taskManager.Add(task)

	_, _ = m.Update(taskProgressMsg{taskID: task.ID, bytes: 40})
	if task.TransferredBytes != 40 {
		t.Fatalf("TransferredBytes = %d, want 40", task.TransferredBytes)
	}
	if _, ok := m.taskProgress[task.ID]; !ok {
		t.Fatal("active task did not receive a progress model")
	}

	wantErr := errors.New("transfer stopped")
	_, _ = m.Update(taskStatusMsg{
		taskID: task.ID,
		status: TaskFailed,
		err:    wantErr,
		path:   "/tmp/partial",
	})
	if task.Status != TaskFailed {
		t.Fatalf("Status = %v, want %v", task.Status, TaskFailed)
	}
	if !errors.Is(task.Error, wantErr) {
		t.Fatalf("Error = %v, want %v", task.Error, wantErr)
	}
	if task.LocalPath != "/tmp/partial" {
		t.Fatalf("LocalPath = %q, want /tmp/partial", task.LocalPath)
	}
	if task.EndTime.IsZero() {
		t.Fatal("failed task has no EndTime")
	}
	if _, ok := m.taskProgress[task.ID]; ok {
		t.Fatal("completed progress model was not removed")
	}
}

func TestWindowResizeUpdatesModelAndHomeScreen(t *testing.T) {
	m := newTestModel(t)

	_, cmd := m.Update(tea.WindowSizeMsg{Width: 132, Height: 48})
	if cmd != nil {
		t.Fatal("window resize returned an unexpected command")
	}
	if m.width != 132 || m.height != 48 {
		t.Fatalf("model size = %dx%d, want 132x48", m.width, m.height)
	}
	if m.homeScreen.width != 132 || m.homeScreen.height != 48 {
		t.Fatalf("home screen size = %dx%d, want 132x48", m.homeScreen.width, m.homeScreen.height)
	}
}

func TestSessionSwitchingAndRemoval(t *testing.T) {
	m := newTestModel(t)
	one := newTestSession("one")
	two := newTestSession("two")
	three := newTestSession("three")
	m.sessions = []*ServerSession{one, two, three}
	m.activeSessionIndex = 0
	two.hasUnreadActivity = true
	three.hasUnreadActivity = true

	m.switchToNextSession()
	if m.activeSession() != two || two.hasUnreadActivity {
		t.Fatalf("next session = %#v, unread = %v", m.activeSession(), two.hasUnreadActivity)
	}
	m.switchToPreviousSession()
	if m.activeSession() != one {
		t.Fatalf("previous session = %#v, want one", m.activeSession())
	}
	m.switchToPreviousSession()
	if m.activeSession() != three || three.hasUnreadActivity {
		t.Fatalf("wrapped previous session = %#v, unread = %v", m.activeSession(), three.hasUnreadActivity)
	}

	m.removeSession(1)
	if len(m.sessions) != 2 || m.sessions[0] != one || m.sessions[1] != three {
		t.Fatalf("sessions after removal = %#v", m.sessions)
	}
	if m.activeSessionIndex != 1 {
		t.Fatalf("activeSessionIndex = %d, want 1", m.activeSessionIndex)
	}

	m.removeSession(1)
	m.removeSession(0)
	if m.activeSessionIndex != -1 || m.hasActiveSessions() {
		t.Fatalf("empty sessions active index = %d", m.activeSessionIndex)
	}
}

func TestConnectionAttemptIsInstalledByUpdate(t *testing.T) {
	m := newTestModel(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	session := newTestSession("connected")
	session.connectionCtx = ctx
	attachRecordingClient(m, session)

	_, cmd := m.Update(serverConnectionAttemptMsg{attemptID: startTestConnectAttempt(m), session: session})
	if len(m.sessions) != 1 || m.sessions[0] != session {
		t.Fatalf("sessions = %#v, want connected session", m.sessions)
	}
	if len(m.connectAttempts) != 0 || m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("after logging in: attempts=%d screen=%v", len(m.connectAttempts), m.CurrentScreen())
	}
	if m.activeSessionIndex != 0 {
		t.Fatalf("activeSessionIndex = %d, want 0", m.activeSessionIndex)
	}
	if cmd == nil {
		t.Fatal("connection attempt did not start a disconnect watcher")
	}
}

func TestConnectionAttemptWithoutSessionReturnsErrorMessage(t *testing.T) {
	m := newTestModel(t)
	m.PushScreen(ScreenLoading)

	_, cmd := m.Update(serverConnectionAttemptMsg{attemptID: startTestConnectAttempt(m)})
	if cmd == nil || m.CurrentScreen() != ScreenModal || m.modalScreen == nil || m.modalScreen.GetTitle() != "Connection Error" ||
		m.modalScreen.content != "Connection completed without a session" || countScreen(m.screenHistory, ScreenLoading) != 0 ||
		countScreen(m.screenHistory, ScreenModal) != 1 {
		t.Fatalf("missing-session connection result: cmd=%v modal=%#v history=%v", cmd != nil, m.modalScreen, m.screenHistory)
	}
}

func TestServerConnectedInitializesOnlyNamedSession(t *testing.T) {
	m := newTestModel(t)
	one := newTestSession("one")
	one.DisplayName = "Server One"
	two := newTestSession("two")
	two.DisplayName = "Server Two"
	m.sessions = []*ServerSession{one, two}
	m.activeSessionIndex = 1

	_, _ = m.Update(serverConnectedMsg{sessionID: one.ID})
	if one.serverScreen == nil || one.serverName != "Server One" {
		t.Fatalf("named session was not initialized: %#v", one)
	}
	if two.serverScreen != nil {
		t.Fatal("active, non-originating session was initialized")
	}
	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("background connection navigated to %v, want home", m.CurrentScreen())
	}

	_, _ = m.Update(serverConnectedMsg{sessionID: two.ID})
	if two.serverScreen == nil || two.serverName != "Server Two" {
		t.Fatalf("active session was not initialized: %#v", two)
	}
	if m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("active connection screen = %v, want server UI", m.CurrentScreen())
	}
}

func TestTransferRequestFailureRollsBackPendingState(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("one")
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	txID := uint32(16909060)
	session.pendingDownloads[txID] = "task-1"
	task := &Task{ID: "task-1", Status: TaskPending}
	m.taskManager.Add(task)
	wantErr := errors.New("send failed")

	_, cmd := m.Update(transferRequestResultMsg{
		sessionID: session.ID,
		taskID:    task.ID,
		txID:      txID,
		err:       wantErr,
	})
	if _, ok := session.pendingDownloads[txID]; ok {
		t.Fatal("failed transaction remained in pending downloads")
	}
	if task.Status != TaskFailed || !errors.Is(task.Error, wantErr) || task.EndTime.IsZero() {
		t.Fatalf("failed task = %#v", task)
	}
	if cmd == nil || cmd().(errorMsg).text != wantErr.Error() {
		t.Fatal("failure did not return its error message")
	}
}

func TestPreparedUploadCreatesPendingTaskInUpdate(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("one")
	attachRecordingClient(m, session)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0

	_, cmd := m.Update(fileUploadPreparedMsg{
		sessionID: session.ID,
		localPath: "/tmp/upload.txt",
		filePath:  []string{"Uploads"},
		fileName:  "upload.txt",
		fileSize:  123,
	})
	if cmd == nil {
		t.Fatal("prepared upload did not return a send command")
	}
	active := m.taskManager.GetActive()
	if len(active) != 1 {
		t.Fatalf("active tasks = %#v, want one", active)
	}
	task := active[0]
	if task.FileName != "upload.txt" || task.TotalBytes != 123 || task.Status != TaskPending || task.LocalPath != "/tmp/upload.txt" {
		t.Fatalf("upload task = %#v", task)
	}
	if len(session.pendingUploads) != 1 {
		t.Fatalf("pending uploads = %#v, want one", session.pendingUploads)
	}
}

func TestModelViewComposesHomeAndServerScreens(t *testing.T) {
	m := newTestModel(t)
	home := m.View()
	if !home.AltScreen || !strings.Contains(home.Content, "Join Server") {
		t.Fatalf("home view = %#v", home)
	}

	session := newTestSession("one")
	session.DisplayName = "Server One"
	session.serverScreen = NewServerScreen(m)
	session.serverScreen.SetUserList([]hotline.User{{Name: "Alice", Flags: 0}})
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	server := m.View()
	if !server.AltScreen || !strings.Contains(server.Content, "F1") || !strings.Contains(server.Content, "Alice") {
		t.Fatalf("server view omitted tab or content: %q", server.Content)
	}

	m.screenHistory = []Screen{Screen(999)}
	empty := m.View()
	if !empty.AltScreen || empty.Content != "" {
		t.Fatalf("unknown screen view = %#v", empty)
	}
}

func TestModelAndSessionScreenHistoryDefaults(t *testing.T) {
	m := newTestModel(t)
	m.screenHistory = nil
	if m.CurrentScreen() != ScreenHome || m.PreviousScreen() != ScreenHome {
		t.Fatal("empty model history did not default home")
	}
	m.NavigateTo(ScreenSettings)
	if m.CurrentScreen() != ScreenSettings || m.PreviousScreen() != ScreenHome {
		t.Fatal("NavigateTo() did not reset model history")
	}
	m.PushScreen(ScreenBookmarks)
	if m.PreviousScreen() != ScreenSettings {
		t.Fatalf("PreviousScreen() = %v, want settings", m.PreviousScreen())
	}

	session := newTestSession("one")
	session.screenHistory = nil
	if session.CurrentScreen() != ScreenServerUI || session.PreviousScreen() != ScreenServerUI {
		t.Fatal("empty session history did not default server UI")
	}
	session.NavigateTo(ScreenNews)
	session.PushScreen(ScreenNewsArticleView)
	if session.PreviousScreen() != ScreenNews {
		t.Fatalf("session PreviousScreen() = %v, want news", session.PreviousScreen())
	}
}

func TestSessionCurrentScreenModelRoutesEveryServerScreen(t *testing.T) {
	session := newTestSession("one")
	session.serverScreen = &ServerScreen{}
	session.newsScreen = &NewsScreen{}
	session.newsArticlePostScreen = &NewsArticlePostScreen{}
	session.newsArticleViewScreen = &NewsArticleViewScreen{}
	session.newsBundleFormScreen = &NewsBundleFormScreen{}
	session.newsCategoryFormScreen = &NewsCategoryFormScreen{}
	session.legacyNewsPostScreen = &LegacyNewsPostScreen{}
	session.accountsScreen = &AccountsScreen{}
	session.accountEditScreen = &AccountEditScreen{}
	session.filesScreen = &FilesScreen{}
	session.messageBoardScreen = &MessageBoardScreen{}
	session.composeMessageScreen = &ComposeMessageScreen{}

	tests := []struct {
		screen Screen
		want   ScreenModel
	}{
		{ScreenServerUI, session.serverScreen},
		{ScreenNews, session.newsScreen},
		{ScreenNewsArticlePost, session.newsArticlePostScreen},
		{ScreenNewsArticleView, session.newsArticleViewScreen},
		{ScreenNewsBundleForm, session.newsBundleFormScreen},
		{ScreenNewsCategoryForm, session.newsCategoryFormScreen},
		{ScreenLegacyNewsPost, session.legacyNewsPostScreen},
		{ScreenAccounts, session.accountsScreen},
		{ScreenAccountEdit, session.accountEditScreen},
		{ScreenFiles, session.filesScreen},
		{ScreenMessageBoard, session.messageBoardScreen},
		{ScreenComposeMessage, session.composeMessageScreen},
	}
	for _, tt := range tests {
		session.NavigateTo(tt.screen)
		if got := session.currentScreenModel(); got != tt.want {
			t.Errorf("screen %v model = %T, want %T", tt.screen, got, tt.want)
		}
	}
	session.NavigateTo(ScreenHome)
	if got := session.currentScreenModel(); got != nil {
		t.Fatalf("non-server screen model = %T, want nil", got)
	}
}

func TestSessionDisconnectCancelsContextAndClosesConnection(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("one")
	conn := attachRecordingClient(m, session)
	ctx, cancel := context.WithCancel(context.Background())
	session.connectionCtx = ctx
	session.connectionCtxCancel = cancel

	session.Disconnect()
	if !session.clientDisconnecting || session.connectionCtx != nil || session.connectionCtxCancel != nil {
		t.Fatalf("disconnected session = %#v", session)
	}
	select {
	case <-ctx.Done():
	default:
		t.Fatal("Disconnect() did not cancel context")
	}
	if !conn.isClosed() {
		t.Fatal("Disconnect() did not close connection")
	}
}

func TestReadConfigParsesSettingsAndRejectsInvalidYAML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("Username: Alice\nIconID: 42\nEnableBell: true\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	settings, err := readConfig(path)
	if err != nil {
		t.Fatalf("readConfig() error = %v", err)
	}
	if settings.Username != "Alice" || settings.IconID != 42 || !settings.EnableBell {
		t.Fatalf("settings = %#v", settings)
	}
	if !settings.EnableSounds {
		t.Fatal("readConfig() turned sounds off for a config that leaves them out")
	}
	if settings.AutoReconnect {
		t.Fatal("readConfig() turned reconnecting on for a config that leaves it out")
	}

	soundsOff := filepath.Join(dir, "sounds-off.yaml")
	if err := os.WriteFile(soundsOff, []byte("Username: Alice\nEnableSounds: false\nAutoReconnect: true\n"), 0o600); err != nil {
		t.Fatalf("write sounds-off config: %v", err)
	}
	settings, err = readConfig(soundsOff)
	if err != nil {
		t.Fatalf("readConfig() error = %v", err)
	}
	if settings.EnableSounds {
		t.Fatal("readConfig() turned on sounds the config turns off")
	}
	if !settings.AutoReconnect {
		t.Fatal("readConfig() ignored that the config turns reconnecting on")
	}

	invalid := filepath.Join(dir, "invalid.yaml")
	if err := os.WriteFile(invalid, []byte("Username: [unterminated"), 0o600); err != nil {
		t.Fatalf("write invalid config: %v", err)
	}
	if _, err := readConfig(invalid); err == nil {
		t.Fatal("readConfig() accepted invalid YAML")
	}
	if _, err := readConfig(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("readConfig() accepted missing file")
	}
}
