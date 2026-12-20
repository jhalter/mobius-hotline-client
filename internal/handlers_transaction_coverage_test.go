package internal

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"reflect"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/mobius/hotline"
)

func TestKeepAliveIsANoOp(t *testing.T) {
	m := newTestModel(t)
	responses, err := m.HandleKeepAlive(context.Background(), nil, &hotline.Transaction{})
	if err != nil || responses != nil {
		t.Fatalf("HandleKeepAlive() = (%#v, %v), want (nil, nil)", responses, err)
	}
}

func TestTransactionHandlersStopOnServerErrors(t *testing.T) {
	tests := []struct {
		name    string
		handle  func(*Model, context.Context, *hotline.Transaction) error
		wantErr bool
	}{
		{name: "files", handle: func(m *Model, ctx context.Context, tx *hotline.Transaction) error {
			_, err := m.HandleGetFileNameList(ctx, nil, tx)
			return err
		}},
		{name: "message board", handle: func(m *Model, ctx context.Context, tx *hotline.Transaction) error {
			_, err := m.TranGetMsgs(ctx, nil, tx)
			return err
		}},
		{name: "users", handle: func(m *Model, ctx context.Context, tx *hotline.Transaction) error {
			_, err := m.HandleClientGetUserNameList(ctx, nil, tx)
			return err
		}},
		{name: "user info", handle: func(m *Model, ctx context.Context, tx *hotline.Transaction) error {
			_, err := m.HandleGetClientInfoText(ctx, nil, tx)
			return err
		}},
		{name: "accounts", handle: func(m *Model, ctx context.Context, tx *hotline.Transaction) error {
			_, err := m.HandleListUsers(ctx, nil, tx)
			return err
		}},
		{name: "access", handle: func(m *Model, ctx context.Context, tx *hotline.Transaction) error {
			_, err := m.HandleClientTranUserAccess(ctx, nil, tx)
			return err
		}},
		{name: "agreement", handle: func(m *Model, ctx context.Context, tx *hotline.Transaction) error {
			_, err := m.HandleClientTranShowAgreement(ctx, nil, tx)
			return err
		}},
		{name: "login", handle: func(m *Model, ctx context.Context, tx *hotline.Transaction) error {
			_, err := m.HandleClientTranLogin(ctx, nil, tx)
			return err
		}, wantErr: true},
		{name: "upload", handle: func(m *Model, ctx context.Context, tx *hotline.Transaction) error {
			_, err := m.HandleUploadFile(ctx, nil, tx)
			return err
		}},
		{name: "file info", handle: func(m *Model, ctx context.Context, tx *hotline.Transaction) error {
			_, err := m.HandleGetFileInfo(ctx, nil, tx)
			return err
		}},
		{name: "news categories", handle: func(m *Model, ctx context.Context, tx *hotline.Transaction) error {
			_, err := m.HandleGetNewsCatNameList(ctx, nil, tx)
			return err
		}},
		{name: "news articles", handle: func(m *Model, ctx context.Context, tx *hotline.Transaction) error {
			_, err := m.HandleGetNewsArtNameList(ctx, nil, tx)
			return err
		}},
		{name: "news article data", handle: func(m *Model, ctx context.Context, tx *hotline.Transaction) error {
			_, err := m.HandleGetNewsArtData(ctx, nil, tx)
			return err
		}},
		{name: "post article", handle: func(m *Model, ctx context.Context, tx *hotline.Transaction) error {
			_, err := m.HandlePostNewsArt(ctx, nil, tx)
			return err
		}},
		{name: "new folder", handle: func(m *Model, ctx context.Context, tx *hotline.Transaction) error {
			_, err := m.HandleNewNewsFldr(ctx, nil, tx)
			return err
		}},
		{name: "new category", handle: func(m *Model, ctx context.Context, tx *hotline.Transaction) error {
			_, err := m.HandleNewNewsCat(ctx, nil, tx)
			return err
		}},
		{name: "agreed", handle: func(m *Model, ctx context.Context, tx *hotline.Transaction) error {
			_, err := m.HandleTranAgreed(ctx, nil, tx)
			return err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, collector := newProtocolTestModel(t)
			ctx := context.WithValue(context.Background(), sessionIDKey, "error-session")
			tx := transactionError("server rejected request")
			err := tt.handle(m, ctx, tx)
			if (err != nil) != tt.wantErr {
				t.Fatalf("handler error = %v, want error %v", err, tt.wantErr)
			}
			messages := collector.all()
			if len(messages) != 1 {
				t.Fatalf("handler emitted %d messages, want one error", len(messages))
			}
			got, ok := onlyScopedMessage(t, messages, "error-session").(errorMsg)
			if !ok || got.text != "server rejected request" {
				t.Fatalf("handler emitted %#v, want scoped server error", messages[0])
			}
		})
	}
}

func TestFileListHandlerParsesValidAndSkipsUnrelatedRecords(t *testing.T) {
	m, collector := newProtocolTestModel(t)
	ctx := context.WithValue(context.Background(), sessionIDKey, "file-list-origin")
	data := make([]byte, 20+len("readme.txt"))
	copy(data[0:4], "TEXT")
	copy(data[4:8], "ttxt")
	binary.BigEndian.PutUint32(data[8:12], 8192)
	binary.BigEndian.PutUint16(data[18:20], uint16(len("readme.txt")))
	copy(data[20:], "readme.txt")
	unrelated := append([]byte(nil), data...)
	copy(unrelated[20:], "bogus.dat")
	tx := &hotline.Transaction{Fields: []hotline.Field{
		// This payload is deliberately long enough and shaped like a valid file
		// record. Its field type alone must keep it out of the parsed list.
		hotline.NewField(hotline.FieldData, unrelated),
		hotline.NewField(hotline.FieldFileNameWithInfo, data),
	}}

	if _, err := m.HandleGetFileNameList(ctx, nil, tx); err != nil {
		t.Fatalf("HandleGetFileNameList() error = %v", err)
	}
	got := onlyScopedMessage(t, collector.all(), "file-list-origin").(filesMsg)
	if len(got.files) != 1 || string(got.files[0].Name) != "readme.txt" || got.files[0].Type != ([4]byte{'T', 'E', 'X', 'T'}) || binary.BigEndian.Uint32(got.files[0].FileSize[:]) != 8192 {
		t.Fatalf("files = %#v", got.files)
	}
}

func TestNotificationHandlersAcceptMissingAndTruncatedFields(t *testing.T) {
	t.Run("server message user ID", func(t *testing.T) {
		m, collector := newProtocolTestModel(t)
		_, _ = m.HandleTranServerMsg(context.Background(), nil, &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldData, []byte("hello")),
			hotline.NewField(hotline.FieldUserID, []byte{7}),
		}})
		if got := onlyMessage(t, collector.all()).(SessionMsg).Msg.(serverMsgMsg).userID; got != ([2]byte{}) {
			t.Fatalf("truncated server-message user ID = %v, want zero", got)
		}
	})

	t.Run("changed user", func(t *testing.T) {
		m, collector := newProtocolTestModel(t)
		ctx := context.WithValue(context.Background(), sessionIDKey, "session-short")
		_, _ = m.HandleNotifyChangeUser(ctx, nil, &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldUserID, []byte{7}),
		}})
		got := onlyMessage(t, collector.all()).(SessionMsg)
		user := got.Msg.(userChangedMsg).user
		if got.SessionID != "session-short" || user.ID != ([2]byte{7, 0}) || user.Name != "" || len(user.Icon) != 0 || len(user.Flags) != 0 {
			t.Fatalf("changed-user message = %#v", got)
		}
	})

	t.Run("deleted user", func(t *testing.T) {
		m, collector := newProtocolTestModel(t)
		_, _ = m.HandleNotifyDeleteUser(context.Background(), nil, &hotline.Transaction{})
		got := onlyMessage(t, collector.all()).(SessionMsg)
		if got.Msg.(userDeletedMsg).userID != ([2]byte{}) {
			t.Fatalf("missing deleted-user ID = %#v", got)
		}
	})

	t.Run("access", func(t *testing.T) {
		m, collector := newProtocolTestModel(t)
		_, _ = m.HandleClientTranUserAccess(context.Background(), nil, &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldUserAccess, []byte{1, 2, 3}),
		}})
		got := onlyMessage(t, collector.all()).(SessionMsg).Msg.(userAccessMsg).access
		if got != (hotline.AccessBitmap{1, 2, 3}) {
			t.Fatalf("short access bitmap = %v", got)
		}
	})
}

func TestFileInfoAndNewsArticleHandlersAcceptShortOptionalFields(t *testing.T) {
	t.Run("file info", func(t *testing.T) {
		m, collector := newProtocolTestModel(t)
		ctx := context.WithValue(context.Background(), sessionIDKey, "short-file-origin")
		tx := &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldFileName, []byte("short")),
			hotline.NewField(hotline.FieldFileType, []byte{'T', 'E', 'X'}),
			hotline.NewField(hotline.FieldFileCreateDate, make([]byte, 7)),
			hotline.NewField(hotline.FieldFileModifyDate, make([]byte, 7)),
			hotline.NewField(hotline.FieldFileComment, nil),
			hotline.NewField(hotline.FieldFileSize, make([]byte, 3)),
		}}
		if _, err := m.HandleGetFileInfo(ctx, nil, tx); err != nil {
			t.Fatalf("HandleGetFileInfo() error = %v", err)
		}
		got := onlyScopedMessage(t, collector.all(), "short-file-origin").(fileInfoMsg)
		if got.fileName != "short" || got.fileType != ([4]byte{}) || got.createDate != ([8]byte{}) || got.modifyDate != ([8]byte{}) || got.comment != "" || got.hasFileSize {
			t.Fatalf("short file info = %#v", got)
		}
	})

	t.Run("article date", func(t *testing.T) {
		m, collector := newProtocolTestModel(t)
		ctx := context.WithValue(context.Background(), sessionIDKey, "short-article-origin")
		tx := &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldNewsArtTitle, []byte("Title")),
			hotline.NewField(hotline.FieldNewsArtDate, make([]byte, 7)),
		}}
		if _, err := m.HandleGetNewsArtData(ctx, nil, tx); err != nil {
			t.Fatalf("HandleGetNewsArtData() error = %v", err)
		}
		if got := onlyScopedMessage(t, collector.all(), "short-article-origin").(newsArticleDataMsg).article; got.Title != "Title" || got.Date != ([8]byte{}) {
			t.Fatalf("article = %#v", got)
		}
	})
}

func TestNewsCategoryHandlerSkipsMalformedRecords(t *testing.T) {
	tests := []struct {
		name string
		data []byte
	}{
		{name: "empty"},
		{name: "short bundle header", data: []byte{0, 2, 0, 0}},
		{name: "truncated bundle name", data: []byte{0, 2, 0, 0, 5, 'a'}},
		{name: "short category metadata", data: append([]byte{0, 3, 0, 0}, make([]byte, 23)...)},
		{name: "truncated category name", data: append(append([]byte{0, 3, 0, 0}, make([]byte, 24)...), 3, 'a')},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, collector := newProtocolTestModel(t)
			ctx := context.WithValue(context.Background(), sessionIDKey, "malformed-category-origin")
			tx := &hotline.Transaction{Fields: []hotline.Field{
				hotline.NewField(hotline.FieldNewsCatListData15, tt.data),
			}}
			if _, err := m.HandleGetNewsCatNameList(ctx, nil, tx); err != nil {
				t.Fatalf("HandleGetNewsCatNameList() error = %v", err)
			}
			if got := onlyScopedMessage(t, collector.all(), "malformed-category-origin").(newsCategoriesMsg); len(got.categories) != 0 {
				t.Fatalf("malformed record produced categories: %#v", got.categories)
			}
		})
	}
}

func TestNewsArticleListStopsCleanlyAtEveryTruncatedRecordBoundary(t *testing.T) {
	validPrefix := make([]byte, 22)
	truncatedTitle := append(append([]byte(nil), validPrefix...), 4, 'x')
	validTitle := append(append([]byte(nil), validPrefix...), 1, 'T')
	truncatedPoster := append(append([]byte(nil), validTitle...), 3, 'A')
	validPoster := append(append([]byte(nil), validTitle...), 1, 'A')
	truncatedFlavor := append(append([]byte(nil), validPoster...), 4, 'x')

	tests := []struct {
		name   string
		record []byte
	}{
		{name: "missing ID", record: []byte{0}},
		{name: "missing fixed metadata", record: make([]byte, 4)},
		{name: "missing title length", record: validPrefix},
		{name: "truncated title", record: truncatedTitle},
		{name: "missing poster length", record: validTitle},
		{name: "truncated poster", record: truncatedPoster},
		{name: "missing flavor length", record: validPoster},
		{name: "truncated flavor", record: truncatedFlavor},
		{name: "missing article size", record: append(append([]byte(nil), validPoster...), 0, 0)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, collector := newProtocolTestModel(t)
			ctx := context.WithValue(context.Background(), sessionIDKey, "truncated-article-origin")
			payload := make([]byte, 10)
			binary.BigEndian.PutUint32(payload[4:8], 1)
			payload = append(payload, tt.record...)
			tx := &hotline.Transaction{Fields: []hotline.Field{
				hotline.NewField(hotline.FieldNewsArtListData, payload),
			}}
			if _, err := m.HandleGetNewsArtNameList(ctx, nil, tx); err != nil {
				t.Fatalf("HandleGetNewsArtNameList() error = %v", err)
			}
			if got := onlyScopedMessage(t, collector.all(), "truncated-article-origin").(newsArticlesMsg); len(got.articles) != 0 {
				t.Fatalf("truncated record produced articles: %#v", got.articles)
			}
		})
	}
}

func TestNewsMutationStatusHandlersAcceptSuccessfulReplies(t *testing.T) {
	m := newTestModel(t)
	tx := &hotline.Transaction{}
	for name, handler := range map[string]func() error{
		"post article": func() error { _, err := m.HandlePostNewsArt(context.Background(), nil, tx); return err },
		"new folder":   func() error { _, err := m.HandleNewNewsFldr(context.Background(), nil, tx); return err },
		"new category": func() error { _, err := m.HandleNewNewsCat(context.Background(), nil, tx); return err },
	} {
		t.Run(name, func(t *testing.T) {
			if err := handler(); err != nil {
				t.Fatalf("handler error = %v", err)
			}
		})
	}
}

func TestLoginAndAgreedHandlersTolerateUserRefreshWriteFailure(t *testing.T) {
	tests := []struct {
		name    string
		handle  func(*Model, context.Context, *hotline.Client) error
		wantMsg any
	}{
		{name: "login", handle: func(m *Model, ctx context.Context, client *hotline.Client) error {
			_, err := m.HandleClientTranLogin(ctx, client, &hotline.Transaction{})
			return err
		}, wantMsg: serverConnectedMsg{}},
		{name: "agreed", handle: func(m *Model, ctx context.Context, client *hotline.Client) error {
			_, err := m.HandleTranAgreed(ctx, client, &hotline.Transaction{})
			return err
		}, wantMsg: SessionMsg{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, collector := newProtocolTestModel(t)
			client := hotline.NewClient("tester", m.logger)
			client.Connection = failingTransactionConn{}
			ctx := context.WithValue(context.Background(), sessionIDKey, "write-failure")
			if err := tt.handle(m, ctx, client); err != nil {
				t.Fatalf("handler propagated refresh write failure: %v", err)
			}
			messages := collector.all()
			if len(messages) != 1 || reflect.TypeOf(messages[0]) != reflect.TypeOf(tt.wantMsg) {
				t.Fatalf("messages = %#v, want %T", messages, tt.wantMsg)
			}
		})
	}
}

func FuzzNewsCategoryListParserDoesNotPanic(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0, 2, 0, 0, 5, 'a'})
	f.Add(append([]byte{0, 3, 0, 0}, make([]byte, 24)...))

	f.Fuzz(func(t *testing.T, data []byte) {
		m := newTestModel(t)
		m.messageSink = func(tea.Msg) {}
		tx := &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldNewsCatListData15, data),
		}}
		_, _ = m.HandleGetNewsCatNameList(context.Background(), nil, tx)
	})
}

func transactionError(text string) *hotline.Transaction {
	return &hotline.Transaction{
		ErrorCode: [4]byte{0, 0, 0, 1},
		Fields: []hotline.Field{
			hotline.NewField(hotline.FieldError, []byte(text)),
		},
	}
}

type failingTransactionConn struct{}

func (failingTransactionConn) Read([]byte) (int, error)         { return 0, errors.New("read failed") }
func (failingTransactionConn) Write([]byte) (int, error)        { return 0, errors.New("write failed") }
func (failingTransactionConn) Close() error                     { return nil }
func (failingTransactionConn) LocalAddr() net.Addr              { return testAddr("local") }
func (failingTransactionConn) RemoteAddr() net.Addr             { return testAddr("remote") }
func (failingTransactionConn) SetDeadline(time.Time) error      { return nil }
func (failingTransactionConn) SetReadDeadline(time.Time) error  { return nil }
func (failingTransactionConn) SetWriteDeadline(time.Time) error { return nil }
