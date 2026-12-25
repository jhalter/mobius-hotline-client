package internal

import (
	"context"
	"encoding/binary"
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

func TestNotifyChangeUserEmitsScopedMessageBeforeMutation(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("one")
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0

	collector := &messageCollector{}
	m.messageSink = collector.send
	tx := &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldUserID, []byte{0, 7}),
		hotline.NewField(hotline.FieldUserName, []byte("Alice")),
		hotline.NewField(hotline.FieldUserIconID, []byte{1, 2}),
		hotline.NewField(hotline.FieldUserFlags, []byte{0, 1}),
	}}

	handler := m.makeSessionHandler(session.ID, m.HandleNotifyChangeUser)
	if _, err := handler(context.Background(), nil, tx); err != nil {
		t.Fatalf("HandleNotifyChangeUser() error = %v", err)
	}
	if len(session.userList) != 0 {
		t.Fatal("transaction callback mutated session state directly")
	}

	messages := collector.all()
	if len(messages) != 1 {
		t.Fatalf("emitted %d messages, want 1", len(messages))
	}
	scoped, ok := messages[0].(SessionMsg)
	if !ok {
		t.Fatalf("emitted %T, want SessionMsg", messages[0])
	}
	if scoped.SessionID != session.ID {
		t.Fatalf("SessionID = %q, want %q", scoped.SessionID, session.ID)
	}

	_, _ = m.Update(scoped)
	if len(session.userList) != 1 || session.userList[0].Name != "Alice" {
		t.Fatalf("session users after Update = %#v, want Alice", session.userList)
	}
}

func TestTransactionErrorsAreEmittedUnlessIgnored(t *testing.T) {
	tests := []struct {
		name      string
		message   string
		want      string
		wantCount int
	}{
		{name: "reported", message: "permission denied", want: "permission denied", wantCount: 1},
		{
			name:      "Mac line breaks and quotation marks",
			message:   "Cannot move \xd2x\xd3:\rDisk is damaged.\rID 4/106",
			want:      "Cannot move “x”:\nDisk is damaged.\nID 4/106",
			wantCount: 1,
		},
		{name: "ignored compatibility error", message: "Uh, no.", wantCount: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newTestModel(t)
			collector := &messageCollector{}
			m.messageSink = collector.send
			tx := &hotline.Transaction{
				ErrorCode: 1,
				Fields: []hotline.Field{
					hotline.NewField(hotline.FieldError, []byte(tt.message)),
				},
			}

			ctx := context.WithValue(context.Background(), sessionIDKey, "error-origin")
			if !m.checkTransactionError(ctx, tx) {
				t.Fatal("checkTransactionError() = false, want true")
			}
			messages := collector.all()
			if got := len(messages); got != tt.wantCount {
				t.Fatalf("emitted %d messages, want %d", got, tt.wantCount)
			}
			if tt.wantCount == 1 {
				got, ok := onlyScopedMessage(t, messages, "error-origin").(errorMsg)
				if !ok || got.text != tt.want {
					t.Fatalf("scoped error = %#v, want %q", got, tt.want)
				}
			}
		})
	}
}

func TestDownloadAndUploadRepliesRequireFixedSizeFields(t *testing.T) {
	m := newTestModel(t)
	m.messageSink = (&messageCollector{}).send

	if _, err := m.HandleDownloadFile(context.Background(), nil, &hotline.Transaction{}); err == nil {
		t.Fatal("HandleDownloadFile() accepted a reply without required fields")
	}
	if _, err := m.HandleUploadFile(context.Background(), nil, &hotline.Transaction{}); err == nil {
		t.Fatal("HandleUploadFile() accepted a reply without a reference number")
	}
}

func TestHandleDownloadFileEmitsParsedReply(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("download-origin")
	collector := &messageCollector{}
	m.messageSink = collector.send

	transferSize := make([]byte, 4)
	fileSize := make([]byte, 4)
	binary.BigEndian.PutUint32(transferSize, 1234)
	binary.BigEndian.PutUint32(fileSize, 1000)
	tx := &hotline.Transaction{
		ID: 16909060,
		Fields: []hotline.Field{
			hotline.NewField(hotline.FieldRefNum, []byte{5, 6, 7, 8}),
			hotline.NewField(hotline.FieldTransferSize, transferSize),
			hotline.NewField(hotline.FieldFileSize, fileSize),
		},
	}

	handler := m.makeSessionHandler(session.ID, m.HandleDownloadFile)
	if _, err := handler(context.Background(), nil, tx); err != nil {
		t.Fatalf("HandleDownloadFile() error = %v", err)
	}
	messages := collector.all()
	if len(messages) != 1 {
		t.Fatalf("emitted %d messages, want 1", len(messages))
	}
	scoped, ok := messages[0].(SessionMsg)
	if !ok {
		t.Fatalf("emitted %T, want SessionMsg", messages[0])
	}
	if scoped.SessionID != session.ID {
		t.Fatalf("SessionID = %q, want %q", scoped.SessionID, session.ID)
	}
	got, ok := scoped.Msg.(downloadReplyMsg)
	if !ok {
		t.Fatalf("scoped message = %T, want downloadReplyMsg", scoped.Msg)
	}
	if got.txID != tx.ID || got.refNum != ([4]byte{5, 6, 7, 8}) || got.transferSize != 1234 || got.fileSize != 1000 {
		t.Fatalf("downloadReplyMsg = %#v", got)
	}
}

// Servers before 1.5, such as 1.2.3, send no file size and send integers
// in 2 bytes when they fit, which Quickview's small transfers always do.
func TestHandleDownloadRepliesFromOldServers(t *testing.T) {
	t.Run("file", func(t *testing.T) {
		m := newTestModel(t)
		collector := &messageCollector{}
		m.messageSink = collector.send
		tx := &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldRefNum, []byte{5, 6, 7, 8}),
			hotline.NewField(hotline.FieldTransferSize, []byte{0x01, 0x2c}),
		}}
		if _, err := m.HandleDownloadFile(context.Background(), nil, tx); err != nil {
			t.Fatalf("HandleDownloadFile() error = %v", err)
		}
		got := collector.all()[0].(SessionMsg).Msg.(downloadReplyMsg)
		if got.refNum != ([4]byte{5, 6, 7, 8}) || got.transferSize != 300 || got.fileSize != 300 {
			t.Fatalf("downloadReplyMsg = %#v, want transfer and file size 300", got)
		}
	})
	t.Run("folder", func(t *testing.T) {
		m := newTestModel(t)
		collector := &messageCollector{}
		m.messageSink = collector.send
		tx := &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldRefNum, []byte{5, 6, 7, 8}),
			hotline.NewField(hotline.FieldTransferSize, []byte{0x01, 0x2c}),
			hotline.NewField(hotline.FieldFolderItemCount, []byte{0x00, 0x03}),
		}}
		if _, err := m.HandleDownloadFolder(context.Background(), nil, tx); err != nil {
			t.Fatalf("HandleDownloadFolder() error = %v", err)
		}
		got := collector.all()[0].(SessionMsg).Msg.(folderDownloadReplyMsg)
		if got.transferSize != 300 || got.itemCount != 3 {
			t.Fatalf("folderDownloadReplyMsg = %#v, want transfer size 300 and 3 items", got)
		}
	})
}

func TestFieldUint32Widths(t *testing.T) {
	for _, tc := range []struct {
		data []byte
		want uint32
		ok   bool
	}{
		{[]byte{7}, 7, true},
		{[]byte{0x01, 0x2c}, 300, true},
		{[]byte{0, 1, 0, 0}, 65536, true},
		{[]byte{0, 0, 0, 0, 0, 1, 0, 0}, 65536, true},
		{[]byte{0, 0, 0, 1, 0, 0, 0, 0}, 0, false},
		{[]byte{0, 0, 1}, 0, false},
	} {
		tx := &hotline.Transaction{Fields: []hotline.Field{hotline.NewField(hotline.FieldTransferSize, tc.data)}}
		got, ok := fieldUint32(tx, hotline.FieldTransferSize)
		if got != tc.want || ok != tc.ok {
			t.Errorf("fieldUint32(% x) = %d, %v; want %d, %v", tc.data, got, ok, tc.want, tc.ok)
		}
	}
	if _, ok := fieldUint32(&hotline.Transaction{}, hotline.FieldTransferSize); ok {
		t.Error("fieldUint32 found a field that is absent")
	}
}

func TestSimpleTransactionHandlersEmitParsedMessages(t *testing.T) {
	t.Run("server message", func(t *testing.T) {
		m, collector := newProtocolTestModel(t)
		ctx := context.WithValue(context.Background(), sessionIDKey, "server-message-session")
		tx := &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldData, []byte("hello\rworld")),
			hotline.NewField(hotline.FieldUserName, []byte("Alice")),
			hotline.NewField(hotline.FieldUserID, []byte{0, 7}),
		}}
		if _, err := m.HandleTranServerMsg(ctx, nil, tx); err != nil {
			t.Fatalf("HandleTranServerMsg() error = %v", err)
		}
		scoped := onlyMessage(t, collector.all()).(SessionMsg)
		if scoped.SessionID != "server-message-session" {
			t.Fatalf("server message session = %q", scoped.SessionID)
		}
		got := scoped.Msg.(serverMsgMsg)
		if got.from != "Alice" || got.userID != 7 || got.text != "hello\nworld" || got.time == "" {
			t.Fatalf("serverMsgMsg = %#v", got)
		}
	})

	t.Run("message board", func(t *testing.T) {
		m, collector := newProtocolTestModel(t)
		ctx := context.WithValue(context.Background(), sessionIDKey, "message-board-session")
		tx := &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldData, []byte("one\rtwo")),
		}}
		if _, err := m.TranGetMsgs(ctx, nil, tx); err != nil {
			t.Fatalf("TranGetMsgs() error = %v", err)
		}
		if got := onlyScopedMessage(t, collector.all(), "message-board-session").(messageBoardMsg).text; got != "one\ntwo" {
			t.Fatalf("message board text = %q, want one\\ntwo", got)
		}
	})

	t.Run("chat", func(t *testing.T) {
		m, collector := newProtocolTestModel(t)
		ctx := context.WithValue(context.Background(), sessionIDKey, "chat-session")
		tx := &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldData, []byte("one\rtwo")),
		}}
		if _, err := m.HandleClientChatMsg(ctx, nil, tx); err != nil {
			t.Fatalf("HandleClientChatMsg() error = %v", err)
		}
		scoped := onlyMessage(t, collector.all()).(SessionMsg)
		if scoped.SessionID != "chat-session" {
			t.Fatalf("chat session = %q", scoped.SessionID)
		}
		if got := scoped.Msg.(chatMsg).text; got != "onetwo" {
			t.Fatalf("chat text = %q, want onetwo", got)
		}
	})

	t.Run("delete user is scoped", func(t *testing.T) {
		m, collector := newProtocolTestModel(t)
		tx := &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldUserID, []byte{0, 9}),
		}}
		handler := m.makeSessionHandler("session-9", m.HandleNotifyDeleteUser)
		if _, err := handler(context.Background(), nil, tx); err != nil {
			t.Fatalf("HandleNotifyDeleteUser() error = %v", err)
		}
		got := onlyMessage(t, collector.all()).(SessionMsg)
		if got.SessionID != "session-9" || got.Msg.(userDeletedMsg).userID != 9 {
			t.Fatalf("SessionMsg = %#v", got)
		}
	})

	t.Run("access is scoped", func(t *testing.T) {
		m, collector := newProtocolTestModel(t)
		access := []byte{1, 2, 3, 4, 5, 6, 7, 8}
		tx := &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldUserAccess, access),
		}}
		handler := m.makeSessionHandler("session-access", m.HandleClientTranUserAccess)
		if _, err := handler(context.Background(), nil, tx); err != nil {
			t.Fatalf("HandleClientTranUserAccess() error = %v", err)
		}
		got := onlyMessage(t, collector.all()).(SessionMsg)
		if got.SessionID != "session-access" || got.Msg.(userAccessMsg).access != (hotline.AccessBitmap{1, 2, 3, 4, 5, 6, 7, 8}) {
			t.Fatalf("SessionMsg = %#v", got)
		}
	})

	t.Run("agreement", func(t *testing.T) {
		m, collector := newProtocolTestModel(t)
		ctx := context.WithValue(context.Background(), sessionIDKey, "agreement-session")
		tx := &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldData, []byte("terms\rapply")),
		}}
		if _, err := m.HandleClientTranShowAgreement(ctx, nil, tx); err != nil {
			t.Fatalf("HandleClientTranShowAgreement() error = %v", err)
		}
		got := onlyMessage(t, collector.all()).(SessionMsg)
		if got.SessionID != "agreement-session" || got.Msg.(agreementMsg).text != "terms\napply" {
			t.Fatalf("agreement message = %#v", got)
		}
	})

	t.Run("file info", func(t *testing.T) {
		m, collector := newProtocolTestModel(t)
		ctx := context.WithValue(context.Background(), sessionIDKey, "file-info-session")
		size := make([]byte, 4)
		binary.BigEndian.PutUint32(size, 4096)
		tx := &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldFileName, []byte("readme.txt")),
			hotline.NewField(hotline.FieldFileTypeString, []byte("TEXT")),
			hotline.NewField(hotline.FieldFileCreatorString, []byte("ttxt")),
			hotline.NewField(hotline.FieldFileType, []byte("TEXT")),
			hotline.NewField(hotline.FieldFileCreateDate, []byte{0, 1, 2, 3, 4, 5, 6, 7}),
			hotline.NewField(hotline.FieldFileModifyDate, []byte{7, 6, 5, 4, 3, 2, 1, 0}),
			hotline.NewField(hotline.FieldFileComment, []byte("notes")),
			hotline.NewField(hotline.FieldFileSize, size),
		}}
		if _, err := m.HandleGetFileInfo(ctx, nil, tx); err != nil {
			t.Fatalf("HandleGetFileInfo() error = %v", err)
		}
		got := onlyScopedMessage(t, collector.all(), "file-info-session").(fileInfoMsg)
		if got.fileName != "readme.txt" || got.fileTypeString != "TEXT" || got.fileCreatorString != "ttxt" || got.fileType != "TEXT" || got.comment != "notes" || !got.hasFileSize || got.fileSize != 4096 {
			t.Fatalf("fileInfoMsg = %#v", got)
		}
	})

	t.Run("news article", func(t *testing.T) {
		m, collector := newProtocolTestModel(t)
		ctx := context.WithValue(context.Background(), sessionIDKey, "article-session")
		date := []byte{0, 1, 2, 3, 4, 5, 6, 7}
		tx := &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldNewsArtTitle, []byte("Title")),
			hotline.NewField(hotline.FieldNewsArtPoster, []byte("Alice")),
			hotline.NewField(hotline.FieldNewsArtData, []byte("one\rtwo")),
			hotline.NewField(hotline.FieldNewsArtDate, date),
		}}
		if _, err := m.HandleGetNewsArtData(ctx, nil, tx); err != nil {
			t.Fatalf("HandleGetNewsArtData() error = %v", err)
		}
		got := onlyScopedMessage(t, collector.all(), "article-session").(newsArticleDataMsg).article
		if got.Title != "Title" || got.Poster != "Alice" || got.Data != "one\ntwo" || got.Date != ([8]byte{0, 1, 2, 3, 4, 5, 6, 7}) {
			t.Fatalf("article = %#v", got)
		}
	})

	t.Run("new news", func(t *testing.T) {
		m, collector := newProtocolTestModel(t)
		ctx := context.WithValue(context.Background(), sessionIDKey, "news-session")
		if _, err := m.HandleNewMsg(ctx, nil, &hotline.Transaction{}); err != nil {
			t.Fatalf("HandleNewMsg() error = %v", err)
		}
		scoped := onlyMessage(t, collector.all()).(SessionMsg)
		if scoped.SessionID != "news-session" {
			t.Fatalf("news session = %q", scoped.SessionID)
		}
		if _, ok := scoped.Msg.(newNewsMsg); !ok {
			t.Fatalf("emitted %T, want newNewsMsg", scoped.Msg)
		}
	})
}

func TestNewsListHandlersEmitValidEmptyLists(t *testing.T) {
	t.Run("articles", func(t *testing.T) {
		m, collector := newProtocolTestModel(t)
		ctx := context.WithValue(context.Background(), sessionIDKey, "article-list-session")
		tx := &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldNewsArtListData, []byte{0, 0, 0, 1, 0, 0, 0, 0, 0, 0}),
		}}
		if _, err := m.HandleGetNewsArtNameList(ctx, nil, tx); err != nil {
			t.Fatalf("HandleGetNewsArtNameList() error = %v", err)
		}
		got := onlyScopedMessage(t, collector.all(), "article-list-session").(newsArticlesMsg)
		if len(got.articles) != 0 {
			t.Fatalf("articles = %#v, want empty", got.articles)
		}
	})

	t.Run("bundle", func(t *testing.T) {
		m, collector := newProtocolTestModel(t)
		ctx := context.WithValue(context.Background(), sessionIDKey, "bundle-list-session")
		data := []byte{0, byte(hotline.NewsBundle), 0, 0, 7}
		data = append(data, []byte("General")...)
		tx := &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldNewsCatListData15, data),
		}}
		if _, err := m.HandleGetNewsCatNameList(ctx, nil, tx); err != nil {
			t.Fatalf("HandleGetNewsCatNameList() error = %v", err)
		}
		got := onlyScopedMessage(t, collector.all(), "bundle-list-session").(newsCategoriesMsg)
		if len(got.categories) != 1 || got.categories[0].name != "General" || !got.categories[0].isBundle {
			t.Fatalf("categories = %#v", got.categories)
		}
	})
}

func TestNewsArticleListParsesThreadMetadata(t *testing.T) {
	m, collector := newProtocolTestModel(t)
	ctx := context.WithValue(context.Background(), sessionIDKey, "thread-list-session")
	header := []byte{0, 0, 0, 1, 0, 0, 0, 1, 0, 0}
	record := make([]byte, 0, 40)
	id := make([]byte, 4)
	parentID := make([]byte, 4)
	binary.BigEndian.PutUint32(id, 42)
	binary.BigEndian.PutUint32(parentID, 7)
	record = append(record, id...)
	record = append(record, []byte{0, 1, 2, 3, 4, 5, 6, 7}...)
	record = append(record, parentID...)
	record = append(record, make([]byte, 6)...)
	record = append(record, byte(len("Subject")))
	record = append(record, []byte("Subject")...)
	record = append(record, byte(len("Alice")))
	record = append(record, []byte("Alice")...)
	record = append(record, 0, 0, 12)

	tx := &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldNewsArtListData, append(header, record...)),
	}}
	if _, err := m.HandleGetNewsArtNameList(ctx, nil, tx); err != nil {
		t.Fatalf("HandleGetNewsArtNameList() error = %v", err)
	}
	got := onlyScopedMessage(t, collector.all(), "thread-list-session").(newsArticlesMsg)
	if len(got.articles) != 1 {
		t.Fatalf("articles = %#v, want one", got.articles)
	}
	article := got.articles[0]
	if article.id != 42 || article.parentID != 7 || article.title != "Subject" || article.poster != "Alice" || article.date != ([8]byte{0, 1, 2, 3, 4, 5, 6, 7}) {
		t.Fatalf("article = %#v", article)
	}
}

func TestAgreedCallbackEmitsScopedState(t *testing.T) {
	tests := []struct {
		name    string
		handler func(*Model, context.Context, *hotline.Client, *hotline.Transaction) ([]hotline.Transaction, error)
		wantMsg tea.Msg
	}{
		{name: "agreed", handler: (*Model).HandleTranAgreed, wantMsg: SessionMsg{SessionID: "session-1", Msg: agreedMsg{}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, collector := newProtocolTestModel(t)
			session := newTestSession("session-1")
			conn := attachRecordingClient(m, session)
			ctx := context.WithValue(context.Background(), sessionIDKey, session.ID)

			if _, err := tt.handler(m, ctx, session.hlClient, &hotline.Transaction{}); err != nil {
				t.Fatalf("handler error = %v", err)
			}
			messages := collector.all()
			if len(messages) != 1 || reflect.TypeOf(messages[0]) != reflect.TypeOf(tt.wantMsg) {
				t.Fatalf("messages = %#v, want %T", messages, tt.wantMsg)
			}
			// The outbox sends what waited for this; see releaseOutbox.
			if sent := conn.transactions(t); len(sent) != 0 {
				t.Fatalf("sent %v", transactionTypes(sent))
			}
		})
	}
}

func TestNewsCategoryParserHandlesCategoryRecords(t *testing.T) {
	m, collector := newProtocolTestModel(t)
	ctx := context.WithValue(context.Background(), sessionIDKey, "category-list-session")
	data := []byte{0, byte(hotline.NewsCategory), 0, 0}
	data = append(data, make([]byte, 24)...)
	data = append(data, byte(len("General")))
	data = append(data, []byte("General")...)
	tx := &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldNewsCatListData15, data),
	}}

	if _, err := m.HandleGetNewsCatNameList(ctx, nil, tx); err != nil {
		t.Fatalf("HandleGetNewsCatNameList() error = %v", err)
	}
	got := onlyScopedMessage(t, collector.all(), "category-list-session").(newsCategoriesMsg)
	if len(got.categories) != 1 || got.categories[0].name != "General" || got.categories[0].isBundle {
		t.Fatalf("categories = %#v", got.categories)
	}
}

func TestHandleUploadFileEmitsParsedReply(t *testing.T) {
	m, collector := newProtocolTestModel(t)
	session := newTestSession("upload-origin")
	tx := &hotline.Transaction{
		ID: 16909060,
		Fields: []hotline.Field{
			hotline.NewField(hotline.FieldRefNum, []byte{5, 6, 7, 8}),
		},
	}

	handler := m.makeSessionHandler(session.ID, m.HandleUploadFile)
	if _, err := handler(context.Background(), nil, tx); err != nil {
		t.Fatalf("HandleUploadFile() error = %v", err)
	}
	scoped := onlyMessage(t, collector.all()).(SessionMsg)
	if scoped.SessionID != session.ID {
		t.Fatalf("SessionID = %q, want %q", scoped.SessionID, session.ID)
	}
	got := scoped.Msg.(uploadReplyMsg)
	if got.txID != tx.ID || got.refNum != ([4]byte{5, 6, 7, 8}) {
		t.Fatalf("uploadReplyMsg = %#v", got)
	}
}

func TestHandleListUsersParsesAccountFields(t *testing.T) {
	m, collector := newProtocolTestModel(t)
	ctx := context.WithValue(context.Background(), sessionIDKey, "account-list-session")
	login := hotline.NewField(hotline.FieldUserLogin, hotline.Obfuscate([]byte("guest")))
	name := hotline.NewField(hotline.FieldUserName, []byte("Guest User"))
	access := hotline.NewField(hotline.FieldUserAccess, []byte{1, 2, 3, 4, 5, 6, 7, 8})
	password := hotline.NewField(hotline.FieldUserPassword, []byte{1})
	payload := []byte{0, 4}
	for _, field := range []*hotline.Field{&login, &name, &access, &password} {
		encoded, err := field.MarshalBinary()
		if err != nil {
			t.Fatalf("encode account field: %v", err)
		}
		payload = append(payload, encoded...)
	}
	tx := &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldData, payload),
	}}

	if _, err := m.HandleListUsers(ctx, nil, tx); err != nil {
		t.Fatalf("HandleListUsers() error = %v", err)
	}
	got := onlyScopedMessage(t, collector.all(), "account-list-session").(accountListMsg)
	if len(got.accounts) != 1 {
		t.Fatalf("accounts = %#v, want one", got.accounts)
	}
	account := got.accounts[0]
	if account.login != "guest" || account.name != "Guest User" || !account.hasPass || account.access != (hotline.AccessBitmap{1, 2, 3, 4, 5, 6, 7, 8}) {
		t.Fatalf("account = %#v", account)
	}
}

// An account record that ends before its fields do is left out of the list, not shown with the
// fields read before the end.
func TestHandleListUsersSkipsTruncatedAccounts(t *testing.T) {
	m, collector := newProtocolTestModel(t)
	ctx := context.WithValue(context.Background(), sessionIDKey, "account-list-session")
	record := func(count uint16, fields ...hotline.Field) []byte {
		payload := binary.BigEndian.AppendUint16(nil, count)
		for _, field := range fields {
			encoded, err := field.MarshalBinary()
			if err != nil {
				t.Fatalf("encode account field: %v", err)
			}
			payload = append(payload, encoded...)
		}
		return payload
	}
	login := func(l string) hotline.Field {
		return hotline.NewField(hotline.FieldUserLogin, hotline.Obfuscate([]byte(l)))
	}
	name := hotline.NewField(hotline.FieldUserName, []byte("Someone"))

	cutShort := record(2, login("cut"), name)
	tx := &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldData, record(2, login("whole"), name)),
		hotline.NewField(hotline.FieldData, record(2, login("missing"))), // a field fewer than counted
		hotline.NewField(hotline.FieldData, cutShort[:len(cutShort)-3]),  // the last field cut short
	}}

	if _, err := m.HandleListUsers(ctx, nil, tx); err != nil {
		t.Fatalf("HandleListUsers() error = %v", err)
	}
	got := onlyScopedMessage(t, collector.all(), "account-list-session").(accountListMsg)
	if len(got.accounts) != 1 || got.accounts[0].login != "whole" {
		t.Fatalf("accounts = %#v, want only the whole record", got.accounts)
	}
}

func TestUserListParserRejectsTruncatedRecords(t *testing.T) {
	m := newTestModel(t)
	collector := &messageCollector{}
	m.messageSink = collector.send
	tx := &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldUsernameWithInfo, []byte{0, 1, 0, 2, 0, 0, 0, 5, 'A'}),
	}}

	_, err := m.HandleClientGetUserNameList(context.Background(), nil, tx)
	if err == nil {
		t.Fatal("HandleClientGetUserNameList() accepted a truncated name")
	}
	if len(collector.all()) != 0 {
		t.Fatal("malformed user list emitted a UI message")
	}
}

func TestUserListParserEmitsValidRecords(t *testing.T) {
	m := newTestModel(t)
	collector := &messageCollector{}
	m.messageSink = collector.send
	data := []byte{0, 7, 1, 2, 0, 1, 0, 5, 'A', 'l', 'i', 'c', 'e'}
	tx := &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldUsernameWithInfo, data),
	}}

	ctx := context.WithValue(context.Background(), sessionIDKey, "user-list-session")
	if _, err := m.HandleClientGetUserNameList(ctx, nil, tx); err != nil {
		t.Fatalf("HandleClientGetUserNameList() error = %v", err)
	}
	messages := collector.all()
	got, ok := onlyScopedMessage(t, messages, "user-list-session").(userListMsg)
	if !ok {
		t.Fatalf("emitted %T, want userListMsg", messages[0])
	}
	if len(got.users) != 1 || got.users[0].Name != "Alice" || got.users[0].ID != 7 {
		t.Fatalf("users = %#v", got.users)
	}
}

func TestFileListParserSkipsTruncatedNames(t *testing.T) {
	m := newTestModel(t)
	collector := &messageCollector{}
	m.messageSink = collector.send

	data := make([]byte, 21)
	binary.BigEndian.PutUint16(data[18:20], 8)
	tx := &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldFileNameWithInfo, data),
	}}
	ctx := context.WithValue(context.Background(), sessionIDKey, "file-list-session")
	if _, err := m.HandleGetFileNameList(ctx, nil, tx); err != nil {
		t.Fatalf("HandleGetFileNameList() error = %v", err)
	}

	got, ok := onlyScopedMessage(t, collector.all(), "file-list-session").(filesMsg)
	if !ok {
		t.Fatalf("emitted %T, want filesMsg", onlyScopedMessage(t, collector.all(), "file-list-session"))
	}
	if len(got.files) != 0 {
		t.Fatalf("parsed %d malformed file records, want 0", len(got.files))
	}
}

func TestNewsArticleListRejectsIncompleteHeader(t *testing.T) {
	m := newTestModel(t)
	m.messageSink = (&messageCollector{}).send
	tx := &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldNewsArtListData, []byte{0, 0, 0, 1}),
	}}

	if _, err := m.HandleGetNewsArtNameList(context.Background(), nil, tx); err == nil {
		t.Fatal("HandleGetNewsArtNameList() accepted an incomplete header")
	}
}

func TestNewsArticleListRejectsMalformedLists(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		err  bool
	}{
		{name: "empty", data: nil, err: true},
		{name: "truncated name", data: []byte{0, 0, 0, 1, 0, 0, 0, 0, 3, 'a'}, err: true},
		{name: "missing description length", data: []byte{0, 0, 0, 1, 0, 0, 0, 0, 1, 'a'}, err: true},
		{name: "truncated description", data: []byte{0, 0, 0, 1, 0, 0, 0, 0, 0, 2, 'a'}, err: true},
		{name: "count larger than the entries present", data: []byte{0, 0, 0, 1, 0, 0, 0, 1, 0, 0}, err: true},
		{name: "entry cut short", data: []byte{0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0, 0, 0, 7}, err: true},
		{name: "valid empty list", data: []byte{0, 0, 0, 1, 0, 0, 0, 0, 0, 0}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newTestModel(t)
			collector := &messageCollector{}
			m.messageSink = collector.send
			tx := &hotline.Transaction{Fields: []hotline.Field{hotline.NewField(hotline.FieldNewsArtListData, tt.data)}}
			_, err := m.HandleGetNewsArtNameList(context.Background(), nil, tx)
			if (err != nil) != tt.err {
				t.Fatalf("HandleGetNewsArtNameList() error = %v, want error %v", err, tt.err)
			}
			if tt.err {
				expectUnreadableList(t, collector)
			}
		})
	}
}

func FuzzUserListParserDoesNotPanic(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0, 1, 0, 2, 0, 0, 0, 5, 'A'})
	f.Add([]byte{0, 1, 0, 2, 0, 0, 0, 1, 'A'})

	f.Fuzz(func(t *testing.T, data []byte) {
		m := newTestModel(t)
		m.messageSink = func(tea.Msg) {}
		tx := &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldUsernameWithInfo, data),
		}}
		_, _ = m.HandleClientGetUserNameList(context.Background(), nil, tx)
	})
}

func FuzzFileListParserDoesNotPanic(f *testing.F) {
	f.Add([]byte{})
	f.Add(make([]byte, 20))
	f.Add([]byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 10})

	f.Fuzz(func(t *testing.T, data []byte) {
		m := newTestModel(t)
		m.messageSink = func(tea.Msg) {}
		tx := &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldFileNameWithInfo, data),
		}}
		_, _ = m.HandleGetFileNameList(context.Background(), nil, tx)
	})
}

func FuzzAccountListParserDoesNotPanic(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0})
	f.Add([]byte{0, 1, 0, 0})

	f.Fuzz(func(t *testing.T, data []byte) {
		m := newTestModel(t)
		m.messageSink = func(tea.Msg) {}
		tx := &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldData, data),
		}}
		_, _ = m.HandleListUsers(context.Background(), nil, tx)
	})
}

func onlyMessage(t *testing.T, messages []tea.Msg) tea.Msg {
	t.Helper()
	if len(messages) != 1 {
		t.Fatalf("got %d messages, want 1", len(messages))
	}
	return messages[0]
}

// expectUnreadableList checks that a list that can't be read is reported, so
// the news stops waiting for it, and that nothing of it is shown.
func expectUnreadableList(t *testing.T, collector *messageCollector) {
	t.Helper()
	msg, ok := onlyMessage(t, collector.all()).(SessionMsg)
	if !ok {
		t.Fatalf("sent %#v, want a SessionMsg", msg)
	}
	if refused, ok := msg.Msg.(panelRefusedMsg); !ok || refused.text == "" {
		t.Fatalf("an unreadable list sent %#v, want it reported", msg.Msg)
	}
}

func onlyScopedMessage(t *testing.T, messages []tea.Msg, wantSessionID string) tea.Msg {
	t.Helper()
	message := onlyMessage(t, messages)
	scoped, ok := message.(SessionMsg)
	if !ok {
		t.Fatalf("emitted %T, want SessionMsg", message)
	}
	if scoped.SessionID != wantSessionID {
		t.Fatalf("SessionID = %q, want %q", scoped.SessionID, wantSessionID)
	}
	return scoped.Msg
}

func newProtocolTestModel(t *testing.T) (*Model, *messageCollector) {
	t.Helper()
	m := newTestModel(t)
	collector := &messageCollector{}
	m.messageSink = collector.send
	return m, collector
}
