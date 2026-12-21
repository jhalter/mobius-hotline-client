package internal

import (
	"context"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

func TestModelCurrentScreenRoutesGlobalAndSessionScreens(t *testing.T) {
	m := newTestModel(t)
	m.joinServerScreen = &JoinServerScreen{}
	m.bookmarkScreen = &BookmarkScreen{}
	m.trackerScreen = &TrackerScreen{}
	m.settingsScreen = &SettingsScreen{}
	m.tasksScreen = &TasksScreen{}
	m.logsScreen = &LogsScreen{}
	m.filePickerScreen = &FilePickerScreen{}
	m.modalScreen = &ModalScreen{}
	m.loadingScreen = &LoadingScreen{}
	m.quickMenuScreen = &QuickMenuScreen{}

	tests := []struct {
		screen Screen
		want   ScreenModel
	}{
		{ScreenHome, m.homeScreen},
		{ScreenJoinServer, m.joinServerScreen},
		{ScreenBookmarks, m.bookmarkScreen},
		{ScreenTracker, m.trackerScreen},
		{ScreenSettings, m.settingsScreen},
		{ScreenTasks, m.tasksScreen},
		{ScreenLogs, m.logsScreen},
		{ScreenFilePicker, m.filePickerScreen},
		{ScreenModal, m.modalScreen},
		{ScreenLoading, m.loadingScreen},
		{ScreenQuickMenu, m.quickMenuScreen},
	}
	for _, tc := range tests {
		m.NavigateTo(tc.screen)
		if got := m.currentScreen(); got != tc.want {
			t.Errorf("screen %v routed to %T, want %T", tc.screen, got, tc.want)
		}
	}

	session := newTestSession("server")
	session.serverScreen = &ServerScreen{}
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	if got := m.currentScreen(); got != session.serverScreen {
		t.Fatalf("server screen routed to %T, want session server screen", got)
	}

	m.NavigateTo(Screen(10_000))
	if got := m.currentScreen(); got != nil {
		t.Fatalf("unknown screen routed to %T, want nil", got)
	}
}

func TestModelNavigationBoundaryBehavior(t *testing.T) {
	m := newTestModel(t)
	m.screenHistory = nil
	m.ReplaceScreen(ScreenSettings)
	if len(m.screenHistory) != 1 || m.CurrentScreen() != ScreenSettings {
		t.Fatalf("replace on empty history = %v", m.screenHistory)
	}
	if got := m.PopScreen(); got != ScreenHome || len(m.screenHistory) != 1 {
		t.Fatalf("pop singleton = %v, history %v", got, m.screenHistory)
	}

	m.activeSessionIndex = 3
	if m.activeSession() != nil {
		t.Fatal("out-of-range active index returned a session")
	}
	if got := m.getSessionIndex("missing"); got != -1 {
		t.Fatalf("missing session index = %d", got)
	}
	m.switchToSession(-1)
	m.switchToSession(1)
	if m.activeSessionIndex != 3 {
		t.Fatalf("invalid switch changed active index to %d", m.activeSessionIndex)
	}
	m.switchToNextSession()
	m.switchToPreviousSession()
	m.removeSession(-1)
	m.removeSession(1)
	if m.activeSessionIndex != 3 || len(m.sessions) != 0 {
		t.Fatal("empty-session boundary operation changed model state")
	}

	sessions := []*ServerSession{
		newTestSession("one"),
		newTestSession("two"),
		newTestSession("three"),
		newTestSession("four"),
	}
	m.sessions = sessions
	m.activeSessionIndex = 3
	m.removeSession(1)
	if m.activeSessionIndex != 2 || m.activeSession() != sessions[3] {
		t.Fatalf("removing before active session left index %d and session %#v", m.activeSessionIndex, m.activeSession())
	}
	m.removeSession(0)
	if m.activeSessionIndex != 1 || m.activeSession() != sessions[3] {
		t.Fatalf("second removal left index %d and session %#v", m.activeSessionIndex, m.activeSession())
	}
}

func TestModelGlobalFunctionKeysAndScreenDelegation(t *testing.T) {
	m := newTestModel(t)
	m.sessions = make([]*ServerSession, MaxSessions)
	for i := range m.sessions {
		m.sessions[i] = newTestSession(string(rune('a' + i)))
		m.sessions[i].hasUnreadActivity = true
	}

	functionKeys := []rune{
		tea.KeyF1, tea.KeyF2, tea.KeyF3, tea.KeyF4, tea.KeyF5,
		tea.KeyF6, tea.KeyF7, tea.KeyF8, tea.KeyF9, tea.KeyF10,
	}
	for index, code := range functionKeys {
		_, cmd := m.Update(specialKey(code))
		if cmd != nil || m.activeSessionIndex != index || m.sessions[index].hasUnreadActivity {
			t.Fatalf("function key %d = cmd %v, index %d, unread %v", index+1, cmd != nil, m.activeSessionIndex, m.sessions[index].hasUnreadActivity)
		}
	}

	m = newTestModel(t)
	_, cmd := m.Update(keyPress("j"))
	_ = runCommandAs[HomeJoinServerMsg](t, cmd)
	m.NavigateTo(Screen(10_000))
	_, cmd = m.Update(struct{}{})
	if cmd != nil {
		t.Fatal("unknown screen delegated an unknown message")
	}
}

func TestModelRegisteredModalAndLoadingHandlers(t *testing.T) {
	t.Run("modal cancelled", func(t *testing.T) {
		m := newTestModel(t)
		m.modalScreen = NewModalScreen(ModalTypeGeneric, "Notice", "", nil, m)
		m.PushScreen(ScreenModal)
		_, cmd := m.Update(modalCancelMessage(m, m.modalScreen.sessionID))
		if cmd != nil || m.CurrentScreen() != ScreenHome {
			t.Fatalf("modal cancellation = cmd %v, screen %v", cmd != nil, m.CurrentScreen())
		}
	})

	t.Run("modal button", func(t *testing.T) {
		m := newTestModel(t)
		m.modalScreen = NewModalScreen(ModalTypeGeneric, "Notice", "", nil, m)
		m.PushScreen(ScreenModal)
		_, cmd := m.Update(modalButtonMessage(m, ModalTypeGeneric, "OK", ""))
		if cmd != nil || m.CurrentScreen() != ScreenHome {
			t.Fatalf("modal button = cmd %v, screen %v", cmd != nil, m.CurrentScreen())
		}
	})

	t.Run("loading cancelled", func(t *testing.T) {
		m := newTestModel(t)
		m.PushScreen(ScreenLoading)
		_, cmd := m.Update(LoadingCancelledMsg{})
		if cmd != nil || m.CurrentScreen() != ScreenHome {
			t.Fatalf("loading cancellation = cmd %v, screen %v", cmd != nil, m.CurrentScreen())
		}
	})
}

func TestModalActionsWithoutSessionsCloseSafely(t *testing.T) {
	for _, modalType := range []ModalType{ModalTypeAgreement, ModalTypeDisconnect, ModalTypePrivateMessage, ModalTypeGeneric} {
		t.Run(modalTypeName(modalType), func(t *testing.T) {
			m := newTestModel(t)
			m.modalScreen = NewModalScreen(modalType, "Modal", "", nil, m)
			m.PushScreen(ScreenModal)
			cmd := m.handleModalButtonClickedMsg(modalButtonMessage(m, modalType, "Close", ""))
			if cmd != nil || m.CurrentScreen() != ScreenHome {
				t.Fatalf("modal type %d = cmd %v, screen %v", modalType, cmd != nil, m.CurrentScreen())
			}
		})
	}
}

func TestPrivateMessageModalCloseAndCancelDrainStack(t *testing.T) {
	t.Run("close reveals older message then closes", func(t *testing.T) {
		m := newTestModel(t)
		session := newTestSession("one")
		session.privateMessages = []PrivateMessage{
			{From: "Alice", Text: "First", Time: "now"},
			{From: "Bob", Text: "Second", Time: "later"},
		}
		m.sessions = []*ServerSession{session}
		m.activeSessionIndex = 0
		m.PushScreen(ScreenModal)
		m.updatePrivateMessageModal()

		cmd := m.handleModalButtonClickedMsg(modalButtonMessage(m, ModalTypePrivateMessage, "Close", session.ID))
		if cmd == nil || len(session.privateMessages) != 1 || m.CurrentScreen() != ScreenModal || !strings.Contains(m.modalScreen.GetTitle(), "Alice") {
			t.Fatalf("first close = cmd %v, messages %#v, screen %v, title %q", cmd != nil, session.privateMessages, m.CurrentScreen(), m.modalScreen.GetTitle())
		}
		cmd = m.handleModalButtonClickedMsg(modalButtonMessage(m, ModalTypePrivateMessage, "Close", session.ID))
		if cmd != nil || len(session.privateMessages) != 0 || m.CurrentScreen() != ScreenHome {
			t.Fatalf("last close = cmd %v, messages %#v, screen %v", cmd != nil, session.privateMessages, m.CurrentScreen())
		}
	})

	t.Run("cancel last message", func(t *testing.T) {
		m := newTestModel(t)
		session := newTestSession("one")
		session.privateMessages = []PrivateMessage{{From: "Alice", Text: "Only", Time: "now"}}
		m.sessions = []*ServerSession{session}
		m.activeSessionIndex = 0
		m.PushScreen(ScreenModal)
		m.updatePrivateMessageModal()

		if cmd := m.handleModalCancelledMsg(); cmd != nil || len(session.privateMessages) != 0 || m.CurrentScreen() != ScreenHome {
			t.Fatalf("cancel last = cmd %v, messages %#v, screen %v", cmd != nil, session.privateMessages, m.CurrentScreen())
		}
	})
}

func TestDisconnectAndAgreementActionsSelectRemainingSession(t *testing.T) {
	for _, tc := range []struct {
		name       string
		modalType  ModalType
		buttonText string
	}{
		{"agreement declined", ModalTypeAgreement, "Disagree"},
		{"disconnect confirmed", ModalTypeDisconnect, "Disconnect"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestModel(t)
			first := newTestSession("first")
			second := newTestSession("second")
			m.sessions = []*ServerSession{first, second}
			m.activeSessionIndex = 0
			m.modalScreen = NewModalScreen(tc.modalType, "Modal", "", nil, m)
			m.PushScreen(ScreenModal)

			cmd := m.handleModalButtonClickedMsg(modalButtonMessage(m, tc.modalType, tc.buttonText, ""))
			if cmd != nil || len(m.sessions) != 1 || m.activeSession() != second || m.CurrentScreen() != ScreenServerUI {
				t.Fatalf("action = cmd %v, sessions %#v, active %#v, screen %v", cmd != nil, m.sessions, m.activeSession(), m.CurrentScreen())
			}
			if !first.clientDisconnecting {
				t.Fatal("removed session was not marked disconnecting")
			}
		})
	}
}

func TestDisconnectMessageForUnknownAndBackgroundSessions(t *testing.T) {
	m := newTestModel(t)
	one := newTestSession("one")
	two := newTestSession("two")
	three := newTestSession("three")
	m.sessions = []*ServerSession{one, two, three}
	m.activeSessionIndex = 2
	m.NavigateTo(ScreenServerUI)

	_, cmd := m.Update(disconnectSessionMsg{sessionID: "missing"})
	if cmd != nil || len(m.sessions) != 3 {
		t.Fatal("unknown disconnect changed session state")
	}
	_, cmd = m.Update(disconnectSessionMsg{sessionID: one.ID})
	if len(m.sessions) != 2 || m.activeSession() != three || m.activeSessionIndex != 1 || m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("background disconnect = sessions %#v, active %d/%#v, screen %v", m.sessions, m.activeSessionIndex, m.activeSession(), m.CurrentScreen())
	}
	if got := runCommandAs[errorMsg](t, cmd); !strings.Contains(got.text, "closed") {
		t.Fatalf("disconnect message = %q", got.text)
	}
}

func TestModelMessageSendingUsesSinkAndRunningProgram(t *testing.T) {
	t.Run("sink takes precedence", func(t *testing.T) {
		m := newTestModel(t)
		collector := &messageCollector{}
		m.messageSink = collector.send
		m.send(errorMsg{text: "captured"})
		messages := collector.all()
		if len(messages) != 1 || messages[0].(errorMsg).text != "captured" {
			t.Fatalf("captured messages = %#v", messages)
		}
	})

	t.Run("terminated program is safe", func(t *testing.T) {
		m := newTestModel(t)
		ctx, cancel := context.WithCancel(context.Background())
		program := tea.NewProgram(m, tea.WithContext(ctx), tea.WithInput(nil), tea.WithOutput(io.Discard))
		m.program = program
		cancel()
		m.send(errorMsg{text: "ignored after termination"})
	})

	m := newTestModel(t)
	m.messageSink = nil
	m.program = nil
	m.send(errorMsg{text: "discarded"})
}

func TestSessionHandlerRegistrationAndContext(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("registered")
	handlers := handlerRecorder{}
	m.registerHandlers(handlers, session.ID)

	required := []hotline.TranType{
		hotline.TranAgreed,
		hotline.TranChatMsg,
		hotline.TranDownloadFile,
		hotline.TranGetClientInfoText,
		hotline.TranGetFileInfo,
		hotline.TranGetFileNameList,
		hotline.TranGetMsgs,
		hotline.TranGetNewsArtData,
		hotline.TranGetNewsArtNameList,
		hotline.TranGetNewsCatNameList,
		hotline.TranGetUserNameList,
		hotline.TranKeepAlive,
		hotline.TranListUsers,
		hotline.TranNewMsg,
		hotline.TranNewNewsCat,
		hotline.TranNewNewsFldr,
		hotline.TranNotifyChangeUser,
		hotline.TranNotifyChatDeleteUser,
		hotline.TranNotifyDeleteUser,
		hotline.TranPostNewsArt,
		hotline.TranServerMsg,
		hotline.TranShowAgreement,
		hotline.TranUploadFile,
		hotline.TranUserAccess,
	}
	for _, transactionType := range required {
		if handlers[transactionType] == nil {
			t.Errorf("transaction handler %v was not registered", transactionType)
		}
	}

	var captured string
	wrapper := m.makeSessionHandler("wrapped", func(ctx context.Context, _ *hotline.Client, _ *hotline.Transaction) ([]hotline.Transaction, error) {
		captured = getSessionIDFromContext(ctx)
		return nil, nil
	})
	_, err := wrapper(context.Background(), session.hlClient, &hotline.Transaction{})
	if err != nil || captured != "wrapped" {
		t.Fatalf("wrapped handler = id %q, error %v", captured, err)
	}
	if got := getSessionIDFromContext(context.Background()); got != "" {
		t.Fatalf("empty context session ID = %q", got)
	}
}

func TestWaitForSessionDisconnectReturnsScopedMessage(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("watched")
	attachRecordingClient(m, session)
	cmd := m.waitForSessionDisconnect(session.ID, session.hlClient, context.Background())
	message := runCommandAs[disconnectSessionMsg](t, cmd)
	if message.sessionID != session.ID {
		t.Fatalf("disconnect session ID = %q", message.sessionID)
	}
}

func TestConnectServerReportsLocalDialFailures(t *testing.T) {
	for _, useTLS := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "tls"}[useTLS], func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatalf("create local listener: %v", err)
			}
			serverDone := make(chan struct{})
			go func() {
				defer close(serverDone)
				connection, acceptErr := listener.Accept()
				if acceptErr == nil {
					_ = connection.Close()
				}
				_ = listener.Close()
			}()

			m := newTestModel(t)
			attempt := m.connectServer(context.Background(), serverConnectionRequest{
				displayName: "Local",
				addr:        listener.Addr().String(),
				login:       "guest",
				useTLS:      useTLS,
				username:    "tester",
				icon:        []byte{0x01, 0x9e},
			}, defaultDialContext)
			<-serverDone
			if attempt.err == nil || attempt.session != nil {
				t.Fatalf("connect result = %#v", attempt)
			}
			if useTLS && !strings.Contains(attempt.err.Error(), "Could not make a secure connection to Local") {
				t.Fatalf("TLS error = %q", attempt.err)
			}
			if !useTLS && !strings.Contains(attempt.err.Error(), "Local closed the connection before you were logged in") {
				t.Fatalf("plain error = %q", attempt.err)
			}
		})
	}
}

func TestSavePreferencesReportsInvalidDestination(t *testing.T) {
	m := newTestModel(t)
	m.cfgPath = t.TempDir()
	if err := m.preferencesWriteFunc()(m.cfgPath, *m.prefs); err == nil {
		t.Fatal("savePreferences accepted a directory as a file")
	}
}

func TestNewModelLoadsConfigurationOnNoOpSoundPlatforms(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("NewModel initializes the platform audio device on non-Linux systems")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	config := "Username: Alice\nIconID: 42\nDownloadDir: /configured/downloads\nEnableSounds: false\n"
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	m, err := NewModel(path, logger, &DebugBuffer{})
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	if m.prefs.Username != "Alice" || m.downloadDir != "/configured/downloads" || m.activeSessionIndex != -1 || m.CurrentScreen() != ScreenHome {
		t.Fatalf("new model state = %#v", m)
	}
	if m.taskManager == nil || m.taskProgress == nil || m.msgHandlers == nil || m.welcomeBanner == "" {
		t.Fatal("NewModel omitted required runtime state")
	}
}

func modalTypeName(modalType ModalType) string {
	switch modalType {
	case ModalTypeAgreement:
		return "agreement"
	case ModalTypeDisconnect:
		return "disconnect"
	case ModalTypePrivateMessage:
		return "private message"
	default:
		return "generic"
	}
}
