package internal

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

func TestIncomingMessagesBuildSessionScreens(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("one")
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	session.serverScreen = NewServerScreen(m)
	m.NavigateTo(ScreenServerUI)

	users := []hotline.User{{ID: 1, Name: "Alice", Flags: 0}}
	_, _ = m.Update(userListMsg{users: users})
	if len(session.userList) != 1 || len(session.serverScreen.userList) != 1 {
		t.Fatal("user list did not reach session and server screen")
	}
	_, _ = m.Update(chatMsg{text: "Alice: hello"})
	if len(session.serverScreen.publicRoom().messages) != 1 || !strings.Contains(session.serverScreen.chatContent, "hello") {
		t.Fatalf("chat content = %q", session.serverScreen.chatContent)
	}

	awaitPanel(m, session, ScreenMessageBoard)
	_, _ = m.Update(messageBoardMsg{text: "Welcome"})
	if session.messageBoardScreen == nil || m.CurrentScreen() != ScreenMessageBoard {
		t.Fatal("message board response did not open its screen")
	}
	m.NavigateTo(ScreenServerUI)

	awaitPanel(m, session, ScreenFiles)
	_, _ = m.Update(filesMsg{})
	if session.filesScreen == nil || m.CurrentScreen() != ScreenFiles {
		t.Fatal("file list response did not open files")
	}
	awaitPanel(m, session, ScreenFiles)
	_, _ = m.Update(filesMsg{})
	if got := len(m.screenHistory); got != 2 {
		t.Fatalf("repeat file response pushed duplicate screen, history = %#v", m.screenHistory)
	}
	m.NavigateTo(ScreenServerUI)

	awaitPanel(m, session, ScreenNews)
	_, _ = m.Update(newsCategoriesMsg{categories: []newsItem{{name: "General"}}})
	if session.newsScreen == nil || session.newsScreen.IsViewingCategory() || m.CurrentScreen() != ScreenNews {
		t.Fatal("news categories did not open bundle view")
	}
	awaitPanel(m, session, ScreenNews)
	_, _ = m.Update(newsArticlesMsg{articles: []newsArticleItem{{id: 1, title: "Post"}}})
	if !session.newsScreen.IsViewingCategory() || len(session.newsScreen.list.Items()) != 1 {
		t.Fatal("news articles did not update category view")
	}

	session.pendingArticle = articleRequest{txID: 5, articleID: 1}
	session.userAccess.Set(hotline.AccessNewsPostArt)
	article := hotline.NewsArtData{Title: "Post", Poster: "Alice", Data: "Body"}
	_, _ = m.Update(newsArticleDataMsg{txID: 5, article: article})
	if session.newsArticleViewScreen == nil || m.CurrentScreen() != ScreenNewsArticleView || session.pendingArticle.txID != 0 {
		t.Fatal("article data did not open article view")
	}
}

func TestErrorAgreementAndPrivateMessageModals(t *testing.T) {
	t.Run("error replaces loading", func(t *testing.T) {
		m := newTestModel(t)
		m.PushScreen(ScreenLoading)
		_, _ = m.Update(errorMsg{text: "boom"})
		if m.CurrentScreen() != ScreenModal || m.modalScreen == nil || m.modalScreen.modalType != ModalTypeError {
			t.Fatal("error did not replace loading with a modal")
		}
	})

	t.Run("agreement replaces loading", func(t *testing.T) {
		m := newTestModel(t)
		m.PushScreen(ScreenLoading)
		_, _ = m.Update(agreementMsg{text: "Terms"})
		if m.CurrentScreen() != ScreenModal || m.modalScreen.modalType != ModalTypeAgreement {
			t.Fatal("agreement did not open its modal")
		}
	})

	t.Run("private message stack", func(t *testing.T) {
		m := newTestModel(t)
		session := newTestSession("one")
		m.sessions = []*ServerSession{session}
		m.activeSessionIndex = 0

		_, _ = m.Update(serverMsgMsg{from: "Alice", userID: 1, text: "First", time: "now"})
		_, _ = m.Update(serverMsgMsg{from: "Bob", userID: 2, text: "Second", time: "later"})
		if len(session.privateMessages) != 2 || m.CurrentScreen() != ScreenModal || !strings.Contains(m.modalScreen.GetTitle(), "1 of 2") {
			t.Fatalf("private message state = %#v, title = %q", session.privateMessages, m.modalScreen.GetTitle())
		}

		_ = m.handleModalCancelledMsg()
		if len(session.privateMessages) != 1 || m.CurrentScreen() != ScreenModal {
			t.Fatal("cancelling top private message did not reveal previous message")
		}
		_ = m.handleModalButtonClickedMsg(modalButtonMessage(m, ModalTypePrivateMessage, "Reply", session.ID))
		if len(session.privateMessages) != 0 || session.composeMessageScreen == nil || m.CurrentScreen() != ScreenComposeMessage {
			t.Fatal("reply did not open compose screen and pop message")
		}
	})
}

func TestAgreementAndDisconnectModalActions(t *testing.T) {
	t.Run("agree sends transaction", func(t *testing.T) {
		m := newTestModel(t)
		session := newTestSession("one")
		conn := attachRecordingClient(m, session)
		m.sessions = []*ServerSession{session}
		m.activeSessionIndex = 0
		m.modalScreen = NewModalScreen(ModalTypeAgreement, "Agreement", "", []string{"Disagree", "Agree"}, m)
		m.PushScreen(ScreenModal)

		cmd := m.handleModalButtonClickedMsg(modalButtonMessage(m, ModalTypeAgreement, "Agree", ""))
		if cmd == nil {
			t.Fatal("agree did not return send command")
		}
		_ = cmd()
		transactions := conn.transactions(t)
		if len(transactions) != 1 || transactions[0].Type != hotline.TranAgreed || string(transactions[0].Field(hotline.FieldUserName).Data) != "tester" {
			t.Fatalf("agreement transactions = %#v", transactions)
		}
	})

	t.Run("disagree removes session", func(t *testing.T) {
		m := newTestModel(t)
		session := newTestSession("one")
		m.sessions = []*ServerSession{session}
		m.activeSessionIndex = 0
		m.modalScreen = NewModalScreen(ModalTypeAgreement, "Agreement", "", []string{"Disagree", "Agree"}, m)
		m.PushScreen(ScreenModal)
		_ = m.handleModalButtonClickedMsg(modalButtonMessage(m, ModalTypeAgreement, "Disagree", ""))
		if len(m.sessions) != 0 || m.CurrentScreen() != ScreenHome {
			t.Fatal("disagree did not disconnect final session")
		}
	})

	t.Run("disconnect cancel and exit", func(t *testing.T) {
		m := newTestModel(t)
		session := newTestSession("one")
		m.sessions = []*ServerSession{session}
		m.activeSessionIndex = 0
		m.modalScreen = NewModalScreen(ModalTypeDisconnect, "Disconnect", "", []string{"Cancel", "Disconnect"}, m)
		m.PushScreen(ScreenModal)
		_ = m.handleModalButtonClickedMsg(modalButtonMessage(m, ModalTypeDisconnect, "Cancel", ""))
		if m.CurrentScreen() != ScreenHome || len(m.sessions) != 1 {
			t.Fatal("cancel did not preserve session and close modal")
		}
		m.modalScreen = NewModalScreen(ModalTypeDisconnect, "Disconnect", "", []string{"Cancel", "Disconnect"}, m)
		m.PushScreen(ScreenModal)
		_ = m.handleModalButtonClickedMsg(modalButtonMessage(m, ModalTypeDisconnect, "Disconnect", ""))
		if len(m.sessions) != 0 || m.CurrentScreen() != ScreenHome {
			t.Fatal("exit did not remove session")
		}
	})
}

func TestSettingsAndBookmarkHandlersPersistState(t *testing.T) {
	m := newTestModel(t)
	m.cfgPath = filepath.Join(t.TempDir(), "prefs.yaml")
	m.PushScreen(ScreenSettings)
	_, _ = m.Update(SettingsSavedMsg{
		Username:     "Alice",
		IconID:       128,
		Trackers:     []string{"tracker.example:5498"},
		DownloadDir:  "/downloads",
		EnableBell:   true,
		EnableSounds: false,

		DisableUpdateCheck: true,
	})
	finishPreferenceSaves(t, m)
	if m.prefs.Username != "Alice" || m.prefs.IconID != 128 || m.downloadDir != "/downloads" || !m.prefs.DisableUpdateCheck || m.CurrentScreen() != ScreenHome {
		t.Fatalf("saved settings = %#v", m.prefs)
	}
	data, err := os.ReadFile(m.cfgPath)
	if err != nil || !strings.Contains(string(data), "Alice") {
		t.Fatalf("saved preferences data = %q, error = %v", data, err)
	}

	m.prefs.Bookmarks = []Bookmark{{Name: "One", Addr: "one:5500"}, {Name: "Two", Addr: "two:5500"}}
	m.handleJoinServerBookmarkSavedMsg(JoinServerBookmarkSavedMsg{Index: 0, Original: m.prefs.Bookmarks[0], Name: "Updated", Addr: "new:5500", Login: "guest", TLS: true})
	finishPreferenceSaves(t, m)
	if m.prefs.Bookmarks[0].Name != "Updated" || !m.prefs.Bookmarks[0].TLS {
		t.Fatalf("updated bookmark = %#v", m.prefs.Bookmarks[0])
	}
	m.handleJoinServerBookmarkCreatedMsg(JoinServerBookmarkCreatedMsg{Name: "Three", Addr: "three:5500"})
	finishPreferenceSaves(t, m)
	if len(m.prefs.Bookmarks) != 3 {
		t.Fatalf("bookmark count = %d, want 3", len(m.prefs.Bookmarks))
	}
	_, _ = m.handleBookmarkDeletedMsg(BookmarkDeletedMsg{Bookmark: m.prefs.Bookmarks[1]})
	finishPreferenceSaves(t, m)
	if len(m.prefs.Bookmarks) != 2 || m.prefs.Bookmarks[1].Name != "Three" {
		t.Fatalf("bookmarks after delete = %#v", m.prefs.Bookmarks)
	}

	m.PushScreen(ScreenSettings)
	_, _ = m.handleSettingsCancelledMsg(SettingsCancelledMsg{})
	if m.CurrentScreen() != ScreenHome {
		t.Fatal("settings cancellation did not return home")
	}
	m.NavigateTo(ScreenBookmarks)
	_, _ = m.handleBookmarkCancelledMsg(BookmarkCancelledMsg{})
	if m.CurrentScreen() != ScreenHome {
		t.Fatal("bookmark cancellation did not return home")
	}
}

func TestServerAndNewsHandlersSendExpectedTransactions(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("one")
	conn := attachRecordingClient(m, session)
	session.newsScreen = NewNewsScreen(m)
	session.newsScreen.SetPath([]string{"General"})
	session.filesScreen = NewFilesScreen(m)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.screenHistory = []Screen{ScreenServerUI, ScreenNews}

	// Only the first send starts a write; the rest queue behind it and leave
	// in order when it finishes.
	var cmds []tea.Cmd
	cmds = append(cmds, m.handleServerSendChatMsg(ServerSendChatMsg{Text: "hello"}))
	cmds = append(cmds, m.handleServerOpenNewsMsg())
	cmds = append(cmds, m.handleServerOpenMessageBoardMsg())
	cmds = append(cmds, m.handleServerOpenFilesMsg())
	cmds = append(cmds, m.handleServerOpenAccountsMsg())
	cmds = append(cmds, m.handleNewsNavigateToCategoryMsg(NewsNavigateToCategoryMsg{Path: []string{"General"}}))
	cmds = append(cmds, m.handleNewsNavigateToBundleMsg(NewsNavigateToBundleMsg{Path: []string{"Top"}}))
	cmds = append(cmds, m.handleNewsNavigateToBundleMsg(NewsNavigateToBundleMsg{}))
	cmds = append(cmds, m.handleNewsRequestArticleMsg(NewsRequestArticleMsg{Path: []string{"General"}, ArticleID: 42}))

	session.newsScreen.SetPath([]string{"General"})
	cmds = append(cmds, m.handleNewsArticlePostedMsg(NewsArticlePostedMsg{Path: []string{"General"}, ParentID: 1, Subject: "Subject", Body: "Body"}))
	m.screenHistory = []Screen{ScreenServerUI, ScreenNewsBundleForm}
	cmds = append(cmds, m.handleNewsBundleCreatedMsg(NewsBundleCreatedMsg{Path: []string{"Top"}, Name: "Bundle"}))
	m.screenHistory = []Screen{ScreenServerUI, ScreenNewsCategoryForm}
	cmds = append(cmds, m.handleNewsCategoryCreatedMsg(NewsCategoryCreatedMsg{Path: []string{"Top"}, Name: "Category"}))
	m.screenHistory = []Screen{ScreenServerUI, ScreenLegacyNewsPost}
	cmds = append(cmds, m.handleLegacyNewsPostedMsg(LegacyNewsPostedMsg{Content: "Legacy"}))

	runOutbox(t, m, session, tea.Batch(cmds...))

	types := transactionTypes(conn.transactions(t))
	want := []hotline.TranType{
		hotline.TranChatSend,
		hotline.TranGetNewsCatNameList,
		hotline.TranGetMsgs,
		hotline.TranGetFileNameList,
		hotline.TranListUsers,
		hotline.TranGetNewsArtNameList,
		hotline.TranGetNewsCatNameList,
		hotline.TranGetNewsCatNameList,
		hotline.TranGetNewsArtData,
		hotline.TranPostNewsArt,
		hotline.TranNewNewsFldr,
		hotline.TranNewNewsCat,
		hotline.TranOldPostNews,
	}
	if !reflect.DeepEqual(types, want) {
		t.Fatalf("transaction types = %v, want %v", types, want)
	}
}

func TestFileHandlersPrepareAndSendTransactions(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("one")
	conn := attachRecordingClient(m, session)
	session.filesScreen = NewFilesScreen(m)
	session.filesScreen.SetFilePath([]string{"Uploads"})
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.screenHistory = []Screen{ScreenServerUI, ScreenFiles}

	downloadCmd := m.handleFilesDownloadMsg(FilesDownloadMsg{FileName: "file.bin", FilePath: []string{"Uploads"}})
	result := runOutboxAs[transferRequestResultMsg](t, m, session, batched(t, downloadCmd, 1))
	if result.err != nil || result.sessionID != session.ID || len(session.pendingDownloads) != 1 || len(m.taskManager.GetActive()) != 1 {
		t.Fatalf("download result = %#v", result)
	}
	runOutbox(t, m, session, m.handleFilesGetInfoMsg(FilesGetInfoMsg{FileName: "file.bin", FilePath: []string{"Uploads"}}))
	runOutbox(t, m, session, m.handleFilesNavigateMsg(FilesNavigateMsg{Path: []string{"Other"}}))

	types := transactionTypes(conn.transactions(t))
	want := []hotline.TranType{hotline.TranDownloadFile, hotline.TranGetFileInfo, hotline.TranGetFileNameList}
	if !reflect.DeepEqual(types, want) {
		t.Fatalf("transaction types = %v, want %v", types, want)
	}

	cmd := m.handleFilesUploadMsg()
	if cmd == nil || m.filePickerScreen == nil || m.CurrentScreen() != ScreenFilePicker {
		t.Fatal("upload did not open file picker")
	}
}

func TestFilePickerSelectionCoversFileDirectoryAndErrors(t *testing.T) {
	t.Run("file", func(t *testing.T) {
		m := newTestModel(t)
		session := newTestSession("one")
		session.filesScreen = NewFilesScreen(m)
		session.filesScreen.SetFilePath([]string{"Uploads"})
		m.sessions = []*ServerSession{session}
		m.activeSessionIndex = 0
		m.filePickerSession = session.ID
		m.PushScreen(ScreenFilePicker)
		path := filepath.Join(t.TempDir(), "upload.txt")
		if err := os.WriteFile(path, []byte("hello"), 0o600); err != nil {
			t.Fatalf("write upload: %v", err)
		}
		got := runCommandAs[fileUploadPreparedMsg](t, m.handleFilePickerFileSelectedMsg(FilePickerFileSelectedMsg{Path: path}))
		if got.err != nil || got.sessionID != session.ID || got.fileName != "upload.txt" || got.fileSize != 5 || !reflect.DeepEqual(got.filePath, []string{"Uploads"}) {
			t.Fatalf("prepared upload = %#v", got)
		}
	})

	t.Run("directory and missing file", func(t *testing.T) {
		m := newTestModel(t)
		session := newTestSession("one")
		m.sessions = []*ServerSession{session}
		m.activeSessionIndex = 0
		m.filePickerSession = session.ID
		m.PushScreen(ScreenFilePicker)
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "inside.txt"), []byte("abc"), 0o600); err != nil {
			t.Fatalf("write folder content: %v", err)
		}
		got := runCommandAs[fileUploadPreparedMsg](t, m.handleFilePickerFileSelectedMsg(FilePickerFileSelectedMsg{Path: dir}))
		wantItems := []folderUploadItem{{relPath: "inside.txt", size: 3}}
		if got.err != nil || !got.isFolder || got.fileName != filepath.Base(dir) || got.fileSize != 3 || !reflect.DeepEqual(got.items, wantItems) {
			t.Fatalf("prepared folder upload = %#v", got)
		}
		m.PushScreen(ScreenFilePicker)
		got = runCommandAs[fileUploadPreparedMsg](t, m.handleFilePickerFileSelectedMsg(FilePickerFileSelectedMsg{Path: filepath.Join(dir, "missing")}))
		if got.err == nil || !strings.Contains(got.err.Error(), "failed to access") {
			t.Fatalf("missing file error = %v", got.err)
		}
	})

	t.Run("no active session", func(t *testing.T) {
		m := newTestModel(t)
		m.PushScreen(ScreenFilePicker)
		got := runCommandAs[errorMsg](t, m.handleFilePickerFileSelectedMsg(FilePickerFileSelectedMsg{Path: "ignored"}))
		if !strings.Contains(got.text, "No active") {
			t.Fatalf("error = %q", got.text)
		}
	})
}

func TestTransferAndAccountHandlersWithoutSessionsReturnErrors(t *testing.T) {
	m := newTestModel(t)
	if cmd := m.handleFilesDownloadMsg(FilesDownloadMsg{}); cmd != nil {
		t.Fatal("download returned command without session")
	}
	if cmd := m.handleNewsPostArticleMsg(NewsPostArticleMsg{}); cmd != nil {
		t.Fatal("news post returned command without session")
	}
	if cmd := m.handleMessageBoardPostRequestedMsg(); cmd != nil {
		t.Fatal("message board post returned command without session")
	}
	_, cmd := m.handleAccountsSaveMsg(AccountsSaveMsg{})
	if got := runCommandAs[errorMsg](t, cmd); !strings.Contains(got.text, "No active") {
		t.Fatalf("account save error = %q", got.text)
	}
	_, cmd = m.handleAccountsDeleteMsg(AccountsDeleteMsg{})
	if got := runCommandAs[errorMsg](t, cmd); !strings.Contains(got.text, "No active") {
		t.Fatalf("account delete error = %q", got.text)
	}

	wantErr := errors.New("prepare failed")
	_, cmd = m.handleFileUploadPreparedMsg(fileUploadPreparedMsg{err: wantErr})
	if got := runCommandAs[errorMsg](t, cmd); got.text != wantErr.Error() {
		t.Fatalf("prepare error = %q", got.text)
	}
	_, cmd = m.handleFileUploadPreparedMsg(fileUploadPreparedMsg{sessionID: "missing"})
	if got := runCommandAs[errorMsg](t, cmd); !strings.Contains(got.text, "no longer connected") {
		t.Fatalf("missing session error = %q", got.text)
	}
}

func TestModelGlobalKeysAndDisconnectMessages(t *testing.T) {
	t.Run("global keys", func(t *testing.T) {
		m := newTestModel(t)
		one := newTestSession("one")
		two := newTestSession("two")
		m.sessions = []*ServerSession{one, two}
		m.activeSessionIndex = 0

		_, _ = m.Update(specialKey(tea.KeyF2))
		if m.activeSessionIndex != 1 {
			t.Fatalf("F2 active index = %d, want 1", m.activeSessionIndex)
		}
		_, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab, Mod: tea.ModCtrl}))
		if m.activeSessionIndex != 0 {
			t.Fatalf("ctrl+tab active index = %d, want 0", m.activeSessionIndex)
		}
		_, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab, Mod: tea.ModCtrl | tea.ModShift}))
		if m.activeSessionIndex != 1 {
			t.Fatalf("ctrl+shift+tab active index = %d, want 1", m.activeSessionIndex)
		}
		_, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyRight, Mod: tea.ModShift}))
		if m.activeSessionIndex != 0 {
			t.Fatalf("shift+right active index = %d, want 0 (wraps)", m.activeSessionIndex)
		}
		_, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyLeft, Mod: tea.ModShift}))
		if m.activeSessionIndex != 1 {
			t.Fatalf("shift+left active index = %d, want 1 (wraps)", m.activeSessionIndex)
		}
		_, _ = m.Update(ctrlKey('l'))
		if m.logsScreen == nil || m.CurrentScreen() != ScreenLogs {
			t.Fatal("ctrl+l did not open logs")
		}
		m.NavigateTo(ScreenHome)
		_, _ = m.Update(ctrlKey('k'))
		if m.quickMenuScreen == nil || m.CurrentScreen() != ScreenQuickMenu {
			t.Fatal("ctrl+k did not open quick menu")
		}
		_, cmd := m.Update(ctrlKey('q'))
		if cmd == nil {
			t.Fatal("ctrl+q did not quit")
		}
	})

	t.Run("unexpected disconnect", func(t *testing.T) {
		m := newTestModel(t)
		session := newTestSession("one")
		m.sessions = []*ServerSession{session}
		m.activeSessionIndex = 0
		_, cmd := m.Update(disconnectSessionMsg{sessionID: session.ID})
		if len(m.sessions) != 0 || m.activeSessionIndex != -1 || m.CurrentScreen() != ScreenHome {
			t.Fatal("disconnect did not remove final session")
		}
		if got := runCommandAs[errorMsg](t, cmd); !strings.Contains(got.text, "closed") {
			t.Fatalf("disconnect error = %q", got.text)
		}
	})

	t.Run("initiated disconnect is silent", func(t *testing.T) {
		m := newTestModel(t)
		session := newTestSession("one")
		session.clientDisconnecting = true
		m.sessions = []*ServerSession{session}
		m.activeSessionIndex = 0
		_, cmd := m.Update(disconnectSessionMsg{sessionID: session.ID})
		if cmd != nil {
			t.Fatal("client-initiated disconnect returned an error")
		}
	})
}

func TestConnectionFailureAndMaximumSessions(t *testing.T) {
	m := newTestModel(t)
	m.PushScreen(ScreenLoading)
	_, _ = m.Update(serverConnectionAttemptMsg{attemptID: startTestConnectAttempt(m), err: errors.New("dial failed")})
	if m.CurrentScreen() != ScreenModal || m.modalScreen == nil || !strings.Contains(m.modalScreen.GetTitle(), "Connection") {
		t.Fatal("connection failure did not open error modal")
	}

	m = newTestModel(t)
	for i := 0; i < MaxSessions; i++ {
		m.sessions = append(m.sessions, newTestSession(string(rune('a'+i))))
	}
	m.handleJoinServerConnectMsg(JoinServerConnectMsg{})
	if m.CurrentScreen() != ScreenModal || m.modalScreen == nil || !strings.Contains(m.modalScreen.content, "maximum") {
		t.Fatalf("max sessions did not show an error: screen=%v modal=%#v", m.CurrentScreen(), m.modalScreen)
	}
	if len(m.connectAttempts) != 0 {
		t.Fatal("max sessions started a connection attempt")
	}
}

func TestFileInfoAndTaskWidgetViews(t *testing.T) {
	m := newTestModel(t)
	_, _ = m.handleFileInfoMsg(fileInfoMsg{
		fileName:          "readme.txt",
		fileTypeString:    "TEXT",
		fileCreatorString: "ttxt",
		createDate:        hotline.NewFileTime(time.Now()),
		modifyDate:        hotline.NewFileTime(time.Now()),
		comment:           "Notes",
		fileSize:          4096,
		hasFileSize:       true,
	})
	if m.modalScreen == nil || m.CurrentScreen() != ScreenModal || !strings.Contains(m.modalScreen.content, "readme.txt") || !strings.Contains(m.modalScreen.content, "4096 bytes") {
		t.Fatalf("file info modal content = %q", m.modalScreen.content)
	}

	m.taskManager.Add(&Task{ID: "pending", FileName: "pending.bin", Status: TaskPending})
	if view := m.renderTaskWidget(27); !strings.Contains(view, "pending.bin") {
		t.Fatalf("task widget = %q", view)
	}
	task := m.taskManager.Get("pending")
	task.Status = TaskActive
	task.TotalBytes = 100
	task.TransferredBytes = 50
	task.Speed = 1024
	if view := m.renderTaskWidget(27); !strings.Contains(view, "50%") || !strings.Contains(view, "1.0 KB/s") {
		t.Fatalf("active task widget = %q", view)
	}
}

func transactionTypes(transactions []hotline.Transaction) []hotline.TranType {
	types := make([]hotline.TranType, len(transactions))
	for i, transaction := range transactions {
		types[i] = transaction.Type
	}
	return types
}

func uint32Field(transaction hotline.Transaction, fieldType hotline.FieldType) uint32 {
	return binary.BigEndian.Uint32(transaction.Field(fieldType).Data)
}

func TestSettingsSavedWithBlankDownloadDirKeepsDefault(t *testing.T) {
	m := newTestModel(t)
	m.cfgPath = filepath.Join(t.TempDir(), "prefs.yaml")
	m.defaultDownloadDir = filepath.Join(t.TempDir(), "Downloads", "Hotline")
	m.downloadDir = m.defaultDownloadDir

	_, _ = m.handleSettingsSavedMsg(SettingsSavedMsg{Username: "renamed"})
	finishPreferenceSaves(t, m)
	if m.downloadDir != m.defaultDownloadDir {
		t.Fatalf("download dir after saving a blank setting = %q, want default %q", m.downloadDir, m.defaultDownloadDir)
	}

	custom := filepath.Join(t.TempDir(), "custom")
	_, _ = m.handleSettingsSavedMsg(SettingsSavedMsg{Username: "renamed", DownloadDir: custom})
	finishPreferenceSaves(t, m)
	if m.downloadDir != custom {
		t.Fatalf("download dir after saving %q = %q", custom, m.downloadDir)
	}
}
