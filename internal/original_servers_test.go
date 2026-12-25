package internal

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
	"github.com/jhalter/hotline/hotlinetest"
)

// These tests hold the client to what Hotline Server 1.2.3 and 1.9.1 do, as
// seen running them.

// connectTestSession logs a session of a new model in to a server that sends
// nothing but its reply to the login, and applies the reply.
func connectTestSession(t *testing.T, fields ...hotline.Field) (*Model, *ServerSession, *recordingConn) {
	t.Helper()
	m, _ := newProtocolTestModel(t)
	session := activateTestSessionScreen(m, "original", ScreenLoading)
	conn := attachRecordingClient(m, session)
	session.loginName, session.loginIcon = "me", []byte{0, 1}
	m.prefs.Username, m.prefs.IconID = "me", 1
	runOutbox(t, m, session, m.loginAccepted(session, &hotline.Transaction{Fields: fields}))
	return m, session, conn
}

var version191 = hotline.NewField(hotline.FieldVersion, []byte{0, 190})

// 1.9.1 takes a login with a name and icon for a 1.2.3 client's, and refuses
// TranAgreed.
func TestLoginGivesNoName(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()
	logins := make(chan *hotline.Transaction, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		login, _ := hotlinetest.ServeLogin(conn, version191)
		logins <- login
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request := testConnectRequest(listener.Addr().String(), false)
	request.username, request.icon = "me", []byte{0, 1}
	attempt := newTestModel(t).connectServer(ctx, request, defaultDialContext)
	if attempt.err != nil {
		t.Fatalf("connect: %v", attempt.err)
	}
	defer attempt.session.Disconnect()
	login := <-logins
	if login == nil {
		t.Fatal("the server got no login")
	}
	for _, field := range login.Fields {
		if field.Type == hotline.FieldUserName || field.Type == hotline.FieldUserIconID {
			t.Errorf("the login has field %d: % x", field.Type, field.Data)
		}
	}
	if attempt.session.loginName != "me" {
		t.Errorf("the session's name is %q", attempt.session.loginName)
	}
}

// 1.9.1 closes the connection if anything comes before TranAgreed.
func TestNothingIsSentBeforeTheAgreement(t *testing.T) {
	m, session, conn := connectTestSession(t, version191)

	runOutbox(t, m, session, m.sendUserOptions(session))
	session.serverVersion = 190
	session.lastTraffic.Store(0)
	runOutbox(t, m, session, m.keepaliveIfQuiet(session, time.Now()))
	if sent := conn.transactions(t); len(sent) != 0 {
		t.Fatalf("sent %v before the agreement", transactionTypes(sent))
	}

	// TranAgreed goes ahead of what was queued before it, which stays put
	// until the server has accepted it.
	_, cmd := m.Update(SessionMsg{SessionID: session.ID, Msg: agreementMsg{none: true}})
	runOutbox(t, m, session, cmd)
	if got := transactionTypes(conn.transactions(t)); !reflect.DeepEqual(got, []hotline.TranType{hotline.TranAgreed}) {
		t.Fatalf("sent %v, want only TranAgreed", got)
	}
	_, cmd = m.Update(SessionMsg{SessionID: session.ID, Msg: agreedMsg{}})
	runOutbox(t, m, session, cmd)
	want := []hotline.TranType{hotline.TranAgreed, hotline.TranGetUserNameList, hotline.TranDownloadBanner, hotline.TranSetClientUserInfo}
	if got := transactionTypes(conn.transactions(t)); !reflect.DeepEqual(got, want) {
		t.Fatalf("sent %v, want %v", got, want)
	}
}

// We are not in until a 1.5+ server has accepted our agreement, or has refused
// it because we were in already. A 1.2.3 server lets us in at the login.
func TestJoiningIsAnnouncedOnceWeAreIn(t *testing.T) {
	for name, test := range map[string]struct {
		version []hotline.Field
		before  int // announcements at the login
		answer  tea.Msg
		again   bool
		want    string
	}{
		"1.9.1":            {version: []hotline.Field{version191}, answer: agreedMsg{}, want: "you joined as me"},
		"1.9.1, refused":   {version: []hotline.Field{version191}, answer: agreeRefusedMsg{}, want: "you joined as me"},
		"1.9.1, reconnect": {version: []hotline.Field{version191}, answer: agreedMsg{}, again: true, want: "you rejoined as me"},
		"1.2.3":            {before: 1, answer: agreedMsg{}, want: "you joined as me"},
	} {
		t.Run(name, func(t *testing.T) {
			m, session, _ := connectTestSession(t, test.version...)
			if test.again {
				session.connection = 1
				_, _ = m.handleServerConnectedMsg(serverConnectedMsg{sessionID: session.ID, serverVersion: 190})
			}
			count := func() int { return strings.Count(ansi.Strip(session.serverScreen.chatContent), "joined as") }
			update := func(msg tea.Msg) { _, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: msg}) }

			update(agreementMsg{text: "Rules"})
			if got := count(); got != test.before {
				t.Fatalf("announced %d times before we agreed, want %d", got, test.before)
			}
			update(test.answer)
			update(test.answer)
			if chat := ansi.Strip(session.serverScreen.chatContent); count() != 1 || !strings.Contains(chat, test.want) {
				t.Fatalf("chat = %q, want %q once", chat, test.want)
			}
		})
	}
}

func TestARefusedAgreementStillReleasesRequests(t *testing.T) {
	m, session, conn := connectTestSession(t, version191)
	collector := &messageCollector{}
	m.messageSink = collector.send
	ctx := context.WithValue(context.Background(), sessionIDKey, session.ID)
	if _, err := m.HandleTranAgreed(ctx, nil, transactionError("no")); err != nil {
		t.Fatal(err)
	}
	messages := collector.all()
	if len(messages) != 2 || messages[0].(SessionMsg).Msg.(errorMsg).text != "no" {
		t.Fatalf("messages = %#v, want the error and the refusal", messages)
	}
	_, cmd := m.Update(messages[1])
	runOutbox(t, m, session, cmd)
	if got := len(conn.transactions(t)); got != 2 {
		t.Fatalf("sent %d requests, want the two that waited", got)
	}
}

func TestAServerThatShowsNoAgreementIsAnswered(t *testing.T) {
	overdue := func(m *Model, session *ServerSession, client *hotline.Client) tea.Cmd {
		_, cmd := m.Update(SessionMsg{SessionID: session.ID, Msg: agreementOverdueMsg{client: client}})
		return cmd
	}

	m, session, conn := connectTestSession(t, version191)
	runOutbox(t, m, session, overdue(m, session, session.hlClient))
	sent := conn.transactions(t)
	if len(sent) != 1 || sent[0].Type != hotline.TranAgreed || string(sent[0].Field(hotline.FieldUserName).Data) != "me" {
		t.Fatalf("sent %#v, want TranAgreed with our name", sent)
	}

	// Not for the user, not on another connection, and not twice.
	m, session, conn = connectTestSession(t, version191)
	runOutbox(t, m, session, overdue(m, session, nil))
	_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: "rules"}})
	runOutbox(t, m, session, overdue(m, session, session.hlClient))
	if sent := conn.transactions(t); len(sent) != 0 {
		t.Fatalf("sent %v with the agreement on screen", transactionTypes(sent))
	}
	m, session, conn = connectTestSession(t)
	before := len(conn.transactions(t))
	runOutbox(t, m, session, overdue(m, session, session.hlClient))
	if sent := conn.transactions(t); len(sent) != before {
		t.Fatalf("sent %v to a 1.2.3 server", transactionTypes(sent[before:]))
	}
}

// 1.9.1 sends an agreement without text if it has none.
func TestABlankAgreementIsAcceptedUnseen(t *testing.T) {
	m, session, conn := connectTestSession(t, version191)
	collector := &messageCollector{}
	m.messageSink = collector.send
	ctx := context.WithValue(context.Background(), sessionIDKey, session.ID)
	if _, err := m.HandleClientTranShowAgreement(ctx, nil, &hotline.Transaction{Type: hotline.TranShowAgreement}); err != nil {
		t.Fatal(err)
	}
	blank := onlyMessage(t, collector.all())
	_, cmd := m.Update(blank)
	runOutbox(t, m, session, cmd)
	if got := transactionTypes(conn.transactions(t)); m.isShowingAgreementModal() || !reflect.DeepEqual(got, []hotline.TranType{hotline.TranAgreed}) {
		t.Fatalf("sent %v, agreement shown: %v", got, m.isShowingAgreementModal())
	}

	m, session, conn = connectTestSession(t)
	before := len(conn.transactions(t))
	_, cmd = m.Update(blank)
	runOutbox(t, m, session, cmd)
	if sent := conn.transactions(t)[before:]; len(sent) != 0 {
		t.Fatalf("sent %v to a 1.2.3 server", transactionTypes(sent))
	}
}

// 1.2.3 knows no TranAgreed, and never says what the user may do.
func TestLegacyServerIsToldOurNameAndAllowsAnything(t *testing.T) {
	_, session, conn := connectTestSession(t)
	sent := conn.transactions(t)
	if len(sent) == 0 || sent[0].Type != hotline.TranSetClientUserInfo ||
		string(sent[0].Field(hotline.FieldUserName).Data) != "me" || !bytes.Equal(sent[0].Field(hotline.FieldUserIconID).Data, []byte{0, 1}) {
		t.Fatalf("sent %#v, want our name and icon first", sent)
	}
	if !session.userAccess.IsSet(hotline.AccessGetClientInfo) || !session.userAccess.IsSet(hotline.AccessOpenChat) {
		t.Fatalf("access = %x, want all of it", session.userAccess)
	}
	if _, modern, _ := connectTestSession(t, version191); modern.userAccess != (hotline.AccessBitmap{}) {
		t.Fatalf("access on a 1.5+ server = %x before it says", modern.userAccess)
	}
}

func TestUserBroadcastIsShown(t *testing.T) {
	m, session, _ := connectTestSession(t)
	collector := &messageCollector{}
	m.messageSink = collector.send
	ctx := context.WithValue(context.Background(), sessionIDKey, session.ID)
	broadcast := hotline.NewTransaction(hotline.TranUserBroadcast,
		hotline.NewField(hotline.FieldUserID, []byte{0, 7}),
		hotline.NewField(hotline.FieldUserName, []byte("Alice")),
		hotline.NewField(hotline.FieldData, []byte("Restarting\rat noon")),
	)
	if _, err := m.HandleUserBroadcast(ctx, nil, &broadcast); err != nil {
		t.Fatal(err)
	}
	if _, err := m.HandleUserBroadcast(ctx, nil, &hotline.Transaction{Type: hotline.TranUserBroadcast, IsReply: true}); err != nil {
		t.Fatal(err)
	}
	_, _ = m.Update(onlyMessage(t, collector.all()))
	if text := screenText(m); !strings.Contains(text, "Broadcast from Alice") || !strings.Contains(text, "at noon") {
		t.Fatalf("the broadcast is not shown:\n%s", text)
	}
}

// The original servers keep nothing of a file whose header has no format.
func TestUploadsNameTheirFormat(t *testing.T) {
	conn := &recordingConn{}
	if err := newTestModel(t).sendFlattenedUpload(conn, &flattenedUpload{data: strings.NewReader("")}, transferProgress{}); err != nil {
		t.Fatal(err)
	}
	if got := conn.buffer.Bytes(); !bytes.HasPrefix(got, []byte("FILP\x00\x01")) {
		t.Fatalf("header = % x", got[:6])
	}
}

// 1.9.1 closes the connection after the last file of a folder rather than
// asking for another.
func TestFolderUploadEndsWhenTheServerClosesAfterTheLastFile(t *testing.T) {
	root := t.TempDir()
	writeTestFiles(t, root, map[string]string{"file.txt": "data"})
	m := newTestModel(t)
	collector := &messageCollector{}
	m.messageSink = collector.send
	conn := newScriptedTransferConn([]byte{0, 3, 0, 1})
	if err := m.sendFolderItems(conn, root, "task", []folderUploadItem{{relPath: "file.txt", size: 4}}, sendMacRoman); err != nil {
		t.Fatalf("sendFolderItems() = %v", err)
	}
	messages := collector.all()
	if last := messages[len(messages)-1].(taskProgressMsg); last.items != 1 || last.bytes != 4 {
		t.Fatalf("progress = %#v", last)
	}
}

// newUploadTestModel shows a server's files, among them a cut-off upload of
// part.txt, and has the picker open on a local file with that name.
func newUploadTestModel(t *testing.T, content string) (*Model, *ServerSession, *recordingConn, string) {
	t.Helper()
	m, session, conn := connectTestSession(t)
	session.filesScreen = NewFilesScreen(m)
	session.filesScreen.SetFiles([]hotline.FileNameWithInfo{
		{Name: []byte("part.txt"), Type: "HTft", Creator: "HTLC", Size: 4},
		{Name: []byte("whole.txt"), Type: "TEXT", Creator: "ttxt", Size: 4},
	})
	m.PushScreen(ScreenFiles)
	m.PushScreen(ScreenFilePicker)
	m.filePickerSession = session.ID
	path := filepath.Join(t.TempDir(), "part.txt")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return m, session, conn, path
}

func TestACutOffUploadIsResumedOnceConfirmed(t *testing.T) {
	m, session, conn, path := newUploadTestModel(t, "0123456789")
	before := len(conn.transactions(t))
	runOutbox(t, m, session, m.handleFilePickerFileSelectedMsg(FilePickerFileSelectedMsg{Path: path}))
	if text := screenText(m); !strings.Contains(text, "Resume the upload of part.txt?") {
		t.Fatalf("the user is not asked:\n%s", text)
	}
	if len(conn.transactions(t)) != before {
		t.Fatal("sent something before the user answered")
	}

	prepared := runCommandAs[fileUploadPreparedMsg](t, m.modalScreen.onConfirm())
	_, cmd := m.Update(prepared)
	_ = runOutbox(t, m, session, cmd)
	sent := conn.transactions(t)[before:]
	if len(sent) != 1 || sent[0].Type != hotline.TranUploadFile {
		t.Fatalf("sent %v, want an upload", transactionTypes(sent))
	}
	// 1.9.1 resumes for no other value.
	if got := sent[0].Field(hotline.FieldFileTransferOptions).Data; !bytes.Equal(got, []byte{0, 1}) {
		t.Fatalf("transfer options = % x", got)
	}
	if size := sent[0].Field(hotline.FieldTransferSize).Data; len(size) != 0 {
		t.Fatalf("a resumed upload gives the size % x", size)
	}

	// The reply says to go on from byte 4.
	collector := &messageCollector{}
	m.messageSink = collector.send
	ctx := context.WithValue(context.Background(), sessionIDKey, session.ID)
	reply := &hotline.Transaction{ID: sent[0].ID, Fields: []hotline.Field{
		hotline.NewField(hotline.FieldRefNum, []byte{1, 2, 3, 4}),
		hotline.NewField(hotline.FieldFileResumeData, testResumeData(4)[2:]),
	}}
	if _, err := m.HandleUploadFile(ctx, nil, reply); err != nil {
		t.Fatal(err)
	}
	if got := onlyMessage(t, collector.all()).(SessionMsg).Msg.(uploadReplyMsg).resume; got != (resumeOffsets{data: 4}) {
		t.Fatalf("resume from %+v, want byte 4", got)
	}
}

func TestOnlyACutOffUploadIsOfferedToResume(t *testing.T) {
	m, session, conn, path := newUploadTestModel(t, "0123456789")
	whole := filepath.Join(filepath.Dir(path), "whole.txt")
	if err := os.Rename(path, whole); err != nil {
		t.Fatal(err)
	}
	before := len(conn.transactions(t))
	prepared := runCommandAs[fileUploadPreparedMsg](t, m.handleFilePickerFileSelectedMsg(FilePickerFileSelectedMsg{Path: whole}))
	_, cmd := m.Update(prepared)
	runOutbox(t, m, session, cmd)
	sent := conn.transactions(t)[before:]
	if len(sent) != 1 || sent[0].Field(hotline.FieldFileTransferOptions).Data != nil || len(sent[0].Field(hotline.FieldTransferSize).Data) != 4 {
		t.Fatalf("sent %#v, want a plain upload", sent)
	}
}

func TestResumedUploadSendsTheRest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "part.txt")
	if err := os.WriteFile(path, []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newTestModel(t)
	collector := &messageCollector{}
	m.messageSink = collector.send
	conn := newScriptedTransferConn(nil)
	dial := func(context.Context, string, string) (net.Conn, error) { return conn, nil }

	status := m.performFileUploadWithDial("server:5500", "task", path, [4]byte{1}, resumeOffsets{data: 4}, sendMacRoman, dial).(taskStatusMsg)
	if status.status != TaskCompleted {
		t.Fatalf("status = %#v", status)
	}
	var header hotline.TransferHeader
	sent := conn.writes.Bytes()
	if err := header.UnmarshalBinary(sent[:16]); err != nil {
		t.Fatal(err)
	}
	if object := sent[16:]; int(header.DataSize) != len(object) || !bytes.HasSuffix(object, []byte("\x00\x00\x00\x06456789")) {
		t.Fatalf("header says %d bytes, sent %q", header.DataSize, object)
	}
	messages := collector.all()
	if last := messages[len(messages)-1].(taskProgressMsg); last.bytes != 10 {
		t.Fatalf("progress = %#v, want the whole file", last)
	}

	conn.writes.Reset()
	status = m.performFileUploadWithDial("server:5500", "task", path, [4]byte{1}, resumeOffsets{data: 11}, sendMacRoman, dial).(taskStatusMsg)
	if status.status != TaskFailed || !strings.Contains(status.err.Error(), "larger than this file") || conn.writes.Len() != 0 {
		t.Fatalf("status = %#v after %d bytes", status, conn.writes.Len())
	}
}

func TestUnreadableResumeDataFailsTheUpload(t *testing.T) {
	m, session, _ := connectTestSession(t)
	collector := &messageCollector{}
	m.messageSink = collector.send
	task := &Task{ID: "upload", Status: TaskPending, Upload: true}
	m.taskManager.Add(task)
	session.pendingUploads = map[uint32]string{9: task.ID}
	ctx := context.WithValue(context.Background(), sessionIDKey, session.ID)
	_, err := m.HandleUploadFile(ctx, nil, &hotline.Transaction{ID: 9, Fields: []hotline.Field{
		hotline.NewField(hotline.FieldRefNum, []byte{1, 2, 3, 4}),
		hotline.NewField(hotline.FieldFileResumeData, []byte("RFLT")),
	}})
	if err == nil {
		t.Fatal("no error for the log")
	}
	_, _ = m.Update(onlyMessage(t, collector.all()))
	if task.Status != TaskFailed {
		t.Fatalf("task = %#v, want it failed", task)
	}
}

// A cut-off upload can be resumed only once the list shows it.
func TestACutOffUploadRefreshesTheFiles(t *testing.T) {
	for name, status := range map[string]TaskStatus{"failed": TaskActive, "cancelled": TaskCancelled} {
		t.Run(name, func(t *testing.T) {
			m, session, conn, _ := newUploadTestModel(t, "")
			m.PopScreen()
			m.taskManager.Add(&Task{ID: "upload", Status: status, Upload: true, SessionID: session.ID})
			before := len(conn.transactions(t))
			_, cmd := m.Update(failedTaskStatus("upload", "", errors.New("cut off")))
			var refreshed bool
			for _, msg := range runQuick(cmd) {
				if sent, ok := msg.(SessionMsg); ok {
					_, _ = m.Update(sent)
				}
			}
			for _, sent := range conn.transactions(t)[before:] {
				refreshed = refreshed || sent.Type == hotline.TranGetFileNameList
			}
			if !refreshed {
				t.Fatal("the file list was not asked for again")
			}
		})
	}
}

// 1.9.1 gives an article only to a request naming the format it was posted
// in, and the original clients ask for text/plain.
func TestNewsArticlesNameTheirFormat(t *testing.T) {
	m, session, conn := connectTestSession(t)
	session.newsScreen = NewNewsScreen(m)
	session.newsScreen.SetPath([]string{"General"})
	format := func(kind hotline.TranType) string {
		request := lastOfType(t, conn, kind)
		return string(request.Field(hotline.FieldNewsArtDataFlav).Data)
	}

	runOutbox(t, m, session, m.handleNewsArticlePostedMsg(NewsArticlePostedMsg{Path: []string{"General"}, Subject: "s", Body: "b"}))
	if got := format(hotline.TranPostNewsArt); got != "text/plain" {
		t.Errorf("posted in format %q", got)
	}

	// Our articles used to have no format, and are found on a second try.
	runOutbox(t, m, session, m.handleNewsRequestArticleMsg(NewsRequestArticleMsg{Path: []string{"General"}, ArticleID: 7}))
	if got := format(hotline.TranGetNewsArtData); got != "text/plain" {
		t.Errorf("asked for format %q", got)
	}
	refuse := func() tea.Cmd {
		return m.reducePanelRefused(session, panelRefusedMsg{txID: session.pendingArticle.txID, text: "no such article"})
	}
	runOutbox(t, m, session, refuse())
	retry := lastOfType(t, conn, hotline.TranGetNewsArtData)
	if got := format(hotline.TranGetNewsArtData); got != "" {
		t.Errorf("asked again for format %q", got)
	}
	if id := retry.Field(hotline.FieldNewsArtID).Data; !bytes.Equal(id, []byte{0, 0, 0, 7}) {
		t.Errorf("asked again for article % x", id)
	}
	if m.CurrentScreen() == ScreenModal {
		t.Fatal("the first refusal was shown")
	}

	refuse()
	if session.pendingArticle.txID != 0 || m.CurrentScreen() != ScreenModal {
		t.Fatalf("after the second refusal: pending %+v, screen %v", session.pendingArticle, m.CurrentScreen())
	}
}

// 1.2.3 tells us of ourselves before it answers our request for the users.
func TestLegacyServerAnnouncesUsOnce(t *testing.T) {
	m, session, _ := connectTestSession(t)
	me, bob := hotline.User{ID: 1, Name: "me"}, hotline.User{ID: 2, Name: "bob"}
	update := func(msg tea.Msg) { _, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: msg}) }
	update(userChangedMsg{user: me})
	update(userListMsg{users: []hotline.User{me}})
	update(userChangedMsg{user: bob})
	chat := session.serverScreen.chatContent
	if strings.Contains(chat, "me joined") || !strings.Contains(chat, "you joined as me") || !strings.Contains(chat, "bob joined") {
		t.Fatalf("chat = %q", chat)
	}
	if len(session.userList) != 2 {
		t.Fatalf("users = %v", session.userList)
	}
}

func TestAMessageWithoutASenderIsFromTheServer(t *testing.T) {
	for name, test := range map[string]struct {
		msg   serverMsgMsg
		title string
		reply bool
	}{
		"server":             {serverMsgMsg{text: "hi"}, "Message from the server", false},
		"server's broadcast": {serverMsgMsg{text: "hi", broadcast: true}, "Message from the server", false},
		"user":               {serverMsgMsg{text: "hi", from: "bob", userID: 2}, "Private Message from bob", true},
		"nameless user":      {serverMsgMsg{text: "hi", userID: 2}, "Private Message from someone", true},
	} {
		t.Run(name, func(t *testing.T) {
			m, session, _ := connectTestSession(t)
			_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: test.msg})
			if m.modalScreen == nil || m.modalScreen.title != test.title {
				t.Fatalf("dialog = %#v, want the title %q", m.modalScreen, test.title)
			}
			if got := strings.Contains(m.modalScreen.View().Content, "Reply"); got != test.reply {
				t.Errorf("offers a reply: %v, want %v", got, test.reply)
			}
		})
	}
}

// The original servers answer a file list asked for just after an upload from
// before they have read the last of it, and close the connection once it is
// saved.
func TestFilesAreRefreshedOnceAnUploadIsSaved(t *testing.T) {
	for name, tc := range map[string]struct {
		size  int // as the first list shows it
		again bool
	}{
		"listed too early": {0, true},
		"listed whole":     {10, false},
	} {
		t.Run(name, func(t *testing.T) {
			m, session, conn, path := newUploadTestModel(t, "0123456789")
			m.PopScreen()
			save := make(chan struct{})
			serverAddr, serverDone := startTransferServer(t, func(conn net.Conn) error {
				if _, err := io.ReadAll(conn); err != nil { // to the end, which must come before it is closed
					return err
				}
				<-save
				return nil
			})
			task := &Task{ID: "upload", FileName: "new.txt", TotalBytes: 10, Upload: true, SessionID: session.ID}
			m.taskManager.Add(task)
			start := m.startTransfer(session, task, func(dial dialContextFunc) tea.Msg {
				return m.performFileUploadWithDial(serverAddr, task.ID, path, [4]byte{1}, resumeOffsets{}, sendMacRoman, dial)
			})
			done := start().(taskStatusMsg)
			if done.status != TaskCompleted {
				t.Fatalf("status = %#v", done)
			}
			lists := func() (n int) {
				for _, sent := range conn.transactions(t) {
					if sent.Type == hotline.TranGetFileNameList {
						n++
					}
				}
				return n
			}

			before := lists()
			_, cmd := m.Update(taskStatusMsg{taskID: done.taskID, status: done.status})
			runOutbox(t, m, session, cmd)
			if got := lists() - before; got != 1 {
				t.Fatalf("asked for %d lists at once, want 1", got)
			}
			session.filesScreen.loading = false
			session.filesScreen.SetFiles([]hotline.FileNameWithInfo{{Name: []byte("new.txt"), Type: "TEXT", Creator: "ttxt", Size: uint32(tc.size)}})

			select {
			case <-done.saved:
				t.Fatal("did not wait for the server")
			case <-time.After(50 * time.Millisecond):
			}
			close(save)
			assertServerDone(t, serverDone)
			saved := runCommandAs[uploadSavedMsg](t, waitUntilSaved(done))
			_, cmd = m.Update(saved)
			runOutbox(t, m, session, cmd)
			if again := lists()-before == 2; again != tc.again {
				t.Fatalf("asked again = %v, want %v", again, tc.again)
			}
		})
	}
}
