package internal

import (
	"errors"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/go-hotline"
)

func TestAccountListHandlerOpensAndRefreshesScreen(t *testing.T) {
	m := newTestModel(t)
	if _, cmd := m.handleAccountListMsg(accountListMsg{}); cmd != nil || m.CurrentScreen() != ScreenHome {
		t.Fatalf("account list without session returned cmd=%v on screen %v", cmd, m.CurrentScreen())
	}

	session := newTestSession("accounts")
	session.userAccess.Set(hotline.AccessCreateUser)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	first := []accountItem{
		{login: "z", name: "Zulu"},
		{login: "a", name: "Alpha"},
	}
	_, _ = m.handleAccountListMsg(accountListMsg{accounts: first})
	if session.accountsScreen == nil || m.CurrentScreen() != ScreenAccounts {
		t.Fatalf("account list did not open screen: screen=%v model=%p", m.CurrentScreen(), session.accountsScreen)
	}
	if got := session.accountsScreen.allAccounts[0].name; got != "Alpha" {
		t.Fatalf("accounts were not sorted by name: first=%q", got)
	}

	originalScreen := session.accountsScreen
	m.PushScreen(ScreenModal)
	updated := []accountItem{{login: "b", name: "Bravo"}}
	_, _ = m.handleAccountListMsg(accountListMsg{accounts: updated})
	if session.accountsScreen != originalScreen || m.CurrentScreen() != ScreenModal {
		t.Fatal("account refresh replaced the screen or dismissed its modal")
	}
	if len(originalScreen.allAccounts) != 1 || originalScreen.allAccounts[0].login != "b" {
		t.Fatalf("refreshed accounts = %#v", originalScreen.allAccounts)
	}
}

func TestAccountEditNewCancelHandlers(t *testing.T) {
	m := newTestModel(t)
	if _, cmd := m.handleAccountEditRequestMsg(AccountEditRequestMsg{}); cmd != nil {
		t.Fatal("edit request returned a command without a session")
	}
	if _, cmd := m.handleAccountNewRequestMsg(AccountNewRequestMsg{}); cmd != nil {
		t.Fatal("new-account request returned a command without a session")
	}

	session := newTestSession("accounts")
	session.userAccess.Set(hotline.AccessModifyUser)
	session.userAccess.Set(hotline.AccessDeleteUser)
	session.userAccess.Set(hotline.AccessCreateUser)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenAccounts)
	account := accountItem{login: "alice", name: "Alice", hasPass: true}
	_, cmd := m.handleAccountEditRequestMsg(AccountEditRequestMsg{Account: account})
	if cmd == nil || session.accountEditScreen == nil || m.CurrentScreen() != ScreenAccountEdit {
		t.Fatalf("edit transition: cmd=%v screen=%v model=%p", cmd, m.CurrentScreen(), session.accountEditScreen)
	}
	if session.accountEditScreen.isNewAccount || session.accountEditScreen.originalLogin != "alice" || session.accountEditScreen.editedName != "Alice" {
		t.Fatalf("edit screen data = %#v", session.accountEditScreen)
	}
	_, _ = m.handleAccountEditCancelledMsg(AccountEditCancelledMsg{})
	if m.CurrentScreen() != ScreenAccounts {
		t.Fatalf("edit cancellation returned to %v", m.CurrentScreen())
	}

	_, cmd = m.handleAccountNewRequestMsg(AccountNewRequestMsg{})
	if cmd == nil || !session.accountEditScreen.isNewAccount || m.CurrentScreen() != ScreenAccountEdit {
		t.Fatalf("new account transition: cmd=%v new=%v screen=%v", cmd, session.accountEditScreen.isNewAccount, m.CurrentScreen())
	}
}

func TestAccountSaveDeleteSuccessAndRefreshFlow(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("accounts")
	conn := attachRecordingClient(m, session)
	session.accountsScreen = NewAccountsScreen(nil, session.userAccess, m)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.screenHistory = []Screen{ScreenServerUI, ScreenAccounts, ScreenAccountEdit}

	_, saveCmd := m.handleAccountsSaveMsg(AccountsSaveMsg{
		Login:           "alice",
		Name:            "Alice",
		Password:        "new-secret",
		PasswordChanged: true,
		IsNew:           true,
	})
	if m.CurrentScreen() != ScreenAccounts {
		t.Fatalf("save did not close edit screen: %v", m.CurrentScreen())
	}
	saved := runOutboxAs[accountSaveSuccessMsg](t, m, session, saveCmd)
	_, successCmd := m.handleAccountSaveSuccessMsg(saved)
	if m.CurrentScreen() != ScreenAccounts || len(m.toasts) == 0 || m.toasts[len(m.toasts)-1].text != "Account saved" {
		t.Fatal("account save success did not show a confirmation toast")
	}
	runOutbox(t, m, session, handlerBatchCommand(t, successCmd, 1))

	m.PushScreen(ScreenAccountEdit)
	_, deleteCmd := m.handleAccountsDeleteMsg(AccountsDeleteMsg{Login: "alice"})
	if m.CurrentScreen() != ScreenAccounts {
		t.Fatalf("delete did not close edit screen: %v", m.CurrentScreen())
	}
	deleted := runOutboxAs[accountDeleteSuccessMsg](t, m, session, deleteCmd)
	_, successCmd = m.handleAccountDeleteSuccessMsg(deleted)
	if m.CurrentScreen() != ScreenAccounts || m.toasts[len(m.toasts)-1].text != "Account deleted" {
		t.Fatal("account delete success did not show a confirmation toast")
	}
	runOutbox(t, m, session, handlerBatchCommand(t, successCmd, 1))

	want := []hotline.TranType{
		hotline.TranUpdateUser,
		hotline.TranListUsers,
		hotline.TranDeleteUser,
		hotline.TranListUsers,
	}
	if got := transactionTypes(conn.transactions(t)); !reflect.DeepEqual(got, want) {
		t.Fatalf("account transaction types = %v, want %v", got, want)
	}
}

func TestAccountSaveDeleteCommandsReportWriteErrors(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("accounts")
	wantErr := errors.New("account connection closed")
	session.hlClient = loggedInClient(m, &handlerWriteErrorConn{err: wantErr})
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0

	m.screenHistory = []Screen{ScreenAccounts, ScreenAccountEdit}
	_, cmd := m.handleAccountsSaveMsg(AccountsSaveMsg{Login: "alice", Name: "Alice"})
	if got := runOutboxAs[errorMsg](t, m, session, cmd); !strings.Contains(got.text, wantErr.Error()) {
		t.Fatalf("save error = %q", got.text)
	}
	// A failed write disconnects the client, so each command gets a connection of its own.
	m.PushScreen(ScreenAccountEdit)
	session.hlClient = loggedInClient(m, &handlerWriteErrorConn{err: wantErr})
	_, cmd = m.handleAccountsDeleteMsg(AccountsDeleteMsg{Login: "alice"})
	if got := runOutboxAs[errorMsg](t, m, session, cmd); !strings.Contains(got.text, wantErr.Error()) {
		t.Fatalf("delete error = %q", got.text)
	}
	session.hlClient = loggedInClient(m, &handlerWriteErrorConn{err: wantErr})
	if got := runOutboxAs[errorMsg](t, m, session, m.refreshAccountList()); !strings.Contains(got.text, wantErr.Error()) {
		t.Fatalf("refresh error = %q", got.text)
	}
}

func TestDownloadReplyHandlerCoversMissingAndActiveTasks(t *testing.T) {
	m := newTestModel(t)
	if _, cmd := m.handleDownloadReplyMsg(downloadReplyMsg{}); cmd != nil {
		t.Fatal("download reply returned a command without a session")
	}

	session := newTestSession("downloads")
	attachRecordingClient(m, session)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	missingID := uint32(1)
	session.pendingDownloads[missingID] = "missing-task"
	_, cmd := m.handleDownloadReplyMsg(downloadReplyMsg{txID: missingID})
	if cmd != nil {
		t.Fatal("download reply returned a command for a missing task")
	}
	if _, exists := session.pendingDownloads[missingID]; exists {
		t.Fatal("missing download task remained pending")
	}

	txID := uint32(2)
	task := &Task{ID: "download-task", FileName: "archive.bin", Status: TaskPending}
	m.taskManager.Add(task)
	session.pendingDownloads[txID] = task.ID
	_, cmd = m.handleDownloadReplyMsg(downloadReplyMsg{txID: txID, refNum: [4]byte{9}, transferSize: 8192})
	if cmd == nil || task.Status != TaskActive || task.TotalBytes != 8192 {
		t.Fatalf("download task after reply = %#v, cmd=%v", task, cmd)
	}
	if _, exists := session.pendingDownloads[txID]; exists {
		t.Fatal("active download remained pending after reply")
	}
	// Do not execute cmd: it performs the HTXF socket transfer.
}

func TestUploadReplyHandlerCoversPendingEdgesAndActiveTask(t *testing.T) {
	m := newTestModel(t)
	if _, cmd := m.handleUploadReplyMsg(uploadReplyMsg{}); cmd != nil {
		t.Fatal("upload reply returned a command without a session")
	}

	session := newTestSession("uploads")
	attachRecordingClient(m, session)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	if _, cmd := m.handleUploadReplyMsg(uploadReplyMsg{txID: 1}); cmd != nil {
		t.Fatal("unknown upload reply returned a command")
	}

	missingID := uint32(2)
	session.pendingUploads[missingID] = "missing-task"
	if _, cmd := m.handleUploadReplyMsg(uploadReplyMsg{txID: missingID}); cmd != nil {
		t.Fatal("upload reply returned a command for a missing task")
	}
	if _, exists := session.pendingUploads[missingID]; exists {
		t.Fatal("missing upload task remained pending")
	}

	txID := uint32(3)
	task := &Task{ID: "upload-task", LocalPath: "/tmp/local.bin", Status: TaskPending}
	m.taskManager.Add(task)
	session.pendingUploads[txID] = task.ID
	_, cmd := m.handleUploadReplyMsg(uploadReplyMsg{txID: txID, refNum: [4]byte{8}})
	if cmd == nil || task.Status != TaskActive {
		t.Fatalf("upload task after reply = %#v, cmd=%v", task, cmd)
	}
	if _, exists := session.pendingUploads[txID]; exists {
		t.Fatal("active upload remained pending after reply")
	}
	// Do not execute cmd: it performs the HTXF socket transfer.
}

func TestTrackerAndBookmarkHandlersBuildJoinForms(t *testing.T) {
	m := newTestModel(t)
	m.PushScreen(ScreenLoading)
	server := hotline.ServerRecord{Name: "Tracked"}
	server.IP = netip.AddrFrom4([4]byte{127, 0, 0, 1})
	server.Port = 5500
	_, cmd := m.handleTrackerListMsg(trackerListMsg{servers: []hotline.ServerRecord{server}})
	if cmd != nil || m.CurrentScreen() != ScreenTracker || m.trackerScreen == nil || len(m.trackerScreen.list.Items()) != 1 {
		t.Fatalf("tracker list transition: cmd=%v screen=%v model=%p", cmd, m.CurrentScreen(), m.trackerScreen)
	}
	_, cmd = m.handleTrackerServerSelectedMsg(TrackerServerSelectedMsg{Server: server})
	if cmd == nil || m.CurrentScreen() != ScreenJoinServer || m.joinServerScreen == nil {
		t.Fatalf("tracker selection transition: cmd=%v screen=%v", cmd, m.CurrentScreen())
	}
	if m.joinServerScreen.name != "Tracked" || m.joinServerScreen.server != "127.0.0.1:5500" || m.joinServerScreen.login != hotline.GuestAccount || m.joinServerScreen.backPage != ScreenTracker {
		t.Fatalf("tracker join form = %#v", m.joinServerScreen)
	}
	tlsServer := server
	tlsServer.TLSPort = 5501
	_, cmd = m.handleTrackerServerSelectedMsg(TrackerServerSelectedMsg{Server: tlsServer})
	if cmd == nil || m.joinServerScreen.server != "127.0.0.1:5501" || !m.joinServerScreen.useTLS {
		t.Fatalf("TLS tracker join form = %#v", m.joinServerScreen)
	}

	bookmark := Bookmark{Name: "Saved", Addr: "saved.example:5500", Login: "member", Password: "secret", TLS: true}
	m.NavigateTo(ScreenBookmarks)
	_, cmd = m.handleBookmarkSelectedMsg(BookmarkSelectedMsg{Bookmark: bookmark})
	if cmd == nil || m.CurrentScreen() != ScreenJoinServer || m.joinServerScreen.mode != JoinServerModeConnect || m.joinServerScreen.server != bookmark.Addr || !m.joinServerScreen.useTLS {
		t.Fatalf("selected bookmark join form = %#v", m.joinServerScreen)
	}
	m.NavigateTo(ScreenBookmarks)
	_, cmd = m.handleBookmarkEditMsg(BookmarkEditMsg{Bookmark: bookmark, Index: 4})
	if cmd == nil || m.joinServerScreen.mode != JoinServerModeEditBookmark || m.joinServerScreen.editingBookmarkIndex != 4 || m.CurrentScreen() != ScreenJoinServer {
		t.Fatalf("bookmark edit form = %#v", m.joinServerScreen)
	}
	m.NavigateTo(ScreenBookmarks)
	_, cmd = m.handleBookmarkCreateMsg(BookmarkCreateMsg{})
	if cmd == nil || m.joinServerScreen.mode != JoinServerModeCreateBookmark || m.joinServerScreen.editingBookmarkIndex != -1 || m.CurrentScreen() != ScreenJoinServer {
		t.Fatalf("bookmark create form = %#v", m.joinServerScreen)
	}
}

func TestHomeSettingsAndJoinCancellationNavigation(t *testing.T) {
	m := newTestModel(t)
	cmd := m.handleHomeSettingsMsg()
	if cmd == nil || m.settingsScreen == nil || m.CurrentScreen() != ScreenSettings {
		t.Fatalf("home settings transition: cmd=%v screen=%v", cmd, m.CurrentScreen())
	}

	m.prefs.Bookmarks = []Bookmark{{Name: "Saved", Addr: "saved.example:5500"}}
	m.handleJoinServerCancelledMsg(JoinServerCancelledMsg{BackPage: ScreenBookmarks})
	if m.CurrentScreen() != ScreenBookmarks || m.bookmarkScreen == nil || len(m.bookmarkScreen.list.Items()) != 1 {
		t.Fatal("bookmark cancellation did not rebuild the bookmark screen")
	}
	m.handleJoinServerCancelledMsg(JoinServerCancelledMsg{BackPage: ScreenHome})
	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("home cancellation navigated to %v", m.CurrentScreen())
	}
}

func TestComposeMessageHandlersSendAndRestorePrivateMessageStack(t *testing.T) {
	m := newTestModel(t)
	if cmd := m.handleServerComposeMessageMsg(ServerComposeMessageMsg{}); cmd != nil {
		t.Fatal("compose request returned a command without a session")
	}
	if cmd := m.handleComposeMessageSentMsg(ComposeMessageSentMsg{}); cmd != nil {
		t.Fatal("compose send returned a command without a session")
	}

	session := newTestSession("messages")
	conn := attachRecordingClient(m, session)
	targetID := hotline.ClientID(7)
	session.userList = []hotline.User{{ID: targetID, Name: "Alice"}}
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	cmd := m.handleServerComposeMessageMsg(ServerComposeMessageMsg{TargetUserID: targetID})
	if cmd == nil || session.composeMessageScreen == nil || m.CurrentScreen() != ScreenComposeMessage || session.composeMessageScreen.targetName != "Alice" {
		t.Fatalf("compose transition: cmd=%v screen=%v form=%#v", cmd, m.CurrentScreen(), session.composeMessageScreen)
	}

	cmd = m.handleComposeMessageSentMsg(ComposeMessageSentMsg{TargetID: targetID, TargetName: "Alice", Text: "Hello", QuoteText: "Earlier"})
	results := runOutbox(t, m, session, cmd)
	if len(results) != 1 || results[0] != (SessionMsg{SessionID: "messages", Msg: privateMessageSentMsg{to: "Alice"}}) {
		t.Fatalf("compose send without pending messages produced %#v", results)
	}
	_, _ = m.Update(results[0])
	if len(m.toasts) != 1 || m.toasts[0].kind != toastSuccess || m.toasts[0].text != "Message sent to Alice" {
		t.Fatalf("sent message toasts = %#v", m.toasts)
	}
	_ = m.reducePrivateMessageSent(privateMessageSentMsg{to: "Alice", err: errors.New("broken pipe")})
	if len(m.toasts) != 2 || m.toasts[1].kind != toastError || m.toasts[1].text != "Message to Alice not sent" {
		t.Fatalf("failed message toasts = %#v", m.toasts)
	}
	if m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("compose send returned to %v", m.CurrentScreen())
	}
	transactions := conn.transactions(t)
	if len(transactions) != 1 || transactions[0].Type != hotline.TranSendInstantMsg || string(transactions[0].Field(hotline.FieldData).Data) != "Hello" || string(transactions[0].Field(hotline.FieldQuotingMsg).Data) != "Earlier" {
		t.Fatalf("private-message transaction = %#v", transactions)
	}

	m.PushScreen(ScreenComposeMessage)
	session.privateMessages = []PrivateMessage{{From: "Bob", UserID: 8, Text: "Waiting"}}
	cmd = m.handleComposeMessageSentMsg(ComposeMessageSentMsg{TargetID: targetID, Text: "Second"})
	if cmd == nil || m.CurrentScreen() != ScreenModal || m.modalScreen == nil || m.modalScreen.modalType != ModalTypePrivateMessage {
		t.Fatal("pending private message was not restored after send")
	}
	m.ReplaceScreen(ScreenComposeMessage)
	cmd = m.handleComposeMessageCancelledMsg()
	if cmd == nil || m.CurrentScreen() != ScreenModal || m.modalScreen.modalType != ModalTypePrivateMessage {
		t.Fatal("pending private message was not restored after cancellation")
	}

	session.privateMessages = nil
	m.ReplaceScreen(ScreenComposeMessage)
	if cmd = m.handleComposeMessageCancelledMsg(); cmd != nil || m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("plain compose cancellation: cmd=%v screen=%v", cmd, m.CurrentScreen())
	}
}

func TestNewsFormOpeningHandlersPreserveContext(t *testing.T) {
	m := newTestModel(t)
	if cmd := m.handleNewsArticleViewReplyMsg(NewsArticleViewReplyMsg{}); cmd != nil {
		t.Fatal("news reply returned a command without a session")
	}
	if cmd := m.handleNewsCreateBundleMsg(); cmd != nil {
		t.Fatal("bundle form returned a command without a session")
	}
	if cmd := m.handleNewsCreateCategoryMsg(); cmd != nil {
		t.Fatal("category form returned a command without a session")
	}

	session := newTestSession("news")
	session.newsScreen = NewNewsScreen(m)
	session.newsScreen.SetPath([]string{"Top", "General"})
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenNews)

	cmd := m.handleNewsPostArticleMsg(NewsPostArticleMsg{ParentID: 10, Subject: "Re: Topic"})
	if cmd == nil || session.newsArticlePostScreen == nil || m.CurrentScreen() != ScreenNewsArticlePost || session.newsArticlePostScreen.parentID != 10 || !reflect.DeepEqual(session.newsArticlePostScreen.path, []string{"Top", "General"}) {
		t.Fatalf("article post form = %#v on screen %v", session.newsArticlePostScreen, m.CurrentScreen())
	}
	m.PopScreen()
	cmd = m.handleNewsArticleViewReplyMsg(NewsArticleViewReplyMsg{Path: []string{"Elsewhere"}, ArticleID: 42, Subject: "Reply"})
	if cmd == nil || session.newsArticlePostScreen.parentID != 42 || !reflect.DeepEqual(session.newsArticlePostScreen.path, []string{"Elsewhere"}) || m.CurrentScreen() != ScreenNewsArticlePost {
		t.Fatalf("article reply form = %#v", session.newsArticlePostScreen)
	}
	m.PopScreen()
	cmd = m.handleNewsCreateBundleMsg()
	if cmd == nil || session.newsBundleFormScreen == nil || !reflect.DeepEqual(session.newsBundleFormScreen.path, []string{"Top", "General"}) || m.CurrentScreen() != ScreenNewsBundleForm {
		t.Fatalf("bundle form = %#v", session.newsBundleFormScreen)
	}
	m.PopScreen()
	cmd = m.handleNewsCreateCategoryMsg()
	if cmd == nil || session.newsCategoryFormScreen == nil || !reflect.DeepEqual(session.newsCategoryFormScreen.path, []string{"Top", "General"}) || m.CurrentScreen() != ScreenNewsCategoryForm {
		t.Fatalf("category form = %#v", session.newsCategoryFormScreen)
	}
	m.PopScreen()
	cmd = m.handleMessageBoardPostRequestedMsg()
	if cmd == nil || session.legacyNewsPostScreen == nil || m.CurrentScreen() != ScreenLegacyNewsPost {
		t.Fatalf("legacy news form = %#v on screen %v", session.legacyNewsPostScreen, m.CurrentScreen())
	}
}

func TestReducerTaskTransferAndSessionSideEffects(t *testing.T) {
	m := newTestModel(t)
	if _, cmd := m.handleNewNewsMsg(newNewsMsg{}); cmd != nil {
		t.Fatal("new-news reducer returned a command")
	}
	if _, cmd := m.handleTaskProgressMsg(taskProgressMsg{taskID: "missing", bytes: 1}); cmd != nil {
		t.Fatal("missing task progress returned a command")
	}
	if _, cmd := m.handleTaskStatusMsg(taskStatusMsg{taskID: "missing", status: TaskCompleted}); cmd != nil {
		t.Fatal("missing task status returned a command")
	}
	if _, cmd := m.handleTransferRequestResultMsg(transferRequestResultMsg{}); cmd != nil {
		t.Fatal("successful transfer request returned a command")
	}

	active := &Task{ID: "active", Status: TaskActive, TotalBytes: 100, LastBytes: 10, LastUpdate: time.Now().Add(-time.Second)}
	m.taskManager.Add(active)
	_, cmd := m.handleTaskProgressMsg(taskProgressMsg{taskID: active.ID, bytes: 60})
	if cmd == nil || active.TransferredBytes != 60 || active.Speed <= 0 {
		t.Fatalf("active progress reducer = %#v, cmd=%v", active, cmd)
	}
	_, _ = m.handleTaskStatusMsg(taskStatusMsg{taskID: active.ID, status: TaskCompleted, path: "/tmp/complete"})
	if active.Status != TaskCompleted || active.LocalPath != "/tmp/complete" || active.EndTime.IsZero() {
		t.Fatalf("completed task reducer = %#v", active)
	}

	session := newTestSession("reducers")
	session.serverScreen = NewServerScreen(m)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	joined := hotline.User{ID: 3, Name: "New User", Flags: 0}
	_, _ = m.handleSessionMsg(SessionMsg{SessionID: session.ID, Msg: userChangedMsg{user: joined}})
	if len(session.userList) != 1 || len(session.serverScreen.userList) != 1 || session.userList[0].Name != "New User" {
		t.Fatalf("joined user reducer = %#v", session.userList)
	}
	_, _ = m.handleSessionMsg(SessionMsg{SessionID: session.ID, Msg: userDeletedMsg{userID: 2313}})
	if len(session.userList) != 1 {
		t.Fatal("unknown user deletion changed the user list")
	}
	m.NavigateTo(ScreenNews)
	_, _ = m.handleSessionMsg(SessionMsg{SessionID: session.ID, Msg: agreedMsg{}})
	if m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("agreement reducer navigated to %v", m.CurrentScreen())
	}

	uploadID := uint32(4)
	session.pendingUploads[uploadID] = "upload-failure"
	uploadTask := &Task{ID: "upload-failure", Status: TaskPending}
	m.taskManager.Add(uploadTask)
	wantErr := errors.New("upload request failed")
	_, cmd = m.handleTransferRequestResultMsg(transferRequestResultMsg{
		sessionID: session.ID,
		taskID:    uploadTask.ID,
		txID:      uploadID,
		upload:    true,
		err:       wantErr,
	})
	if _, exists := session.pendingUploads[uploadID]; exists || uploadTask.Status != TaskFailed || !errors.Is(uploadTask.Error, wantErr) || uploadTask.EndTime.IsZero() {
		t.Fatalf("upload rollback state = task %#v pending %#v", uploadTask, session.pendingUploads)
	}
	if got := runCommandAs[errorMsg](t, cmd); got.text != wantErr.Error() {
		t.Fatalf("upload rollback error = %q", got.text)
	}
}

// handlerBatchCommand runs cmd, which must return a batch, and returns the
// batch's command at index.
func handlerBatchCommand(t *testing.T, cmd tea.Cmd, index int) tea.Cmd {
	t.Helper()
	if cmd == nil {
		t.Fatal("batch command is nil")
	}
	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		t.Fatalf("command returned %T, want tea.BatchMsg", msg)
	}
	if index < 0 || index >= len(batch) {
		t.Fatalf("batch has %d commands, cannot run index %d", len(batch), index)
	}
	return batch[index]
}

type handlerWriteErrorConn struct {
	recordingConn
	err error
}

func (c *handlerWriteErrorConn) Write([]byte) (int, error) {
	return 0, c.err
}
