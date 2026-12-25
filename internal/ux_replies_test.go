package internal

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

// answer delivers the server's reply to a request as the client would: to the
// handler registered for the request's type, or, as the client drops a reply
// nothing is registered for, to nobody. A refusal is the error's text, or ""
// for success.
func answer(t *testing.T, m *Model, session *ServerSession, request hotline.Transaction, refusal string) {
	t.Helper()
	handlers := handlerRecorder{}
	m.registerHandlers(handlers, session.ID)
	handler, ok := handlers[request.Type]
	if !ok {
		return
	}
	reply := hotline.Transaction{IsReply: true, Type: request.Type, ID: request.ID}
	if refusal != "" {
		reply.ErrorCode = 1
		reply.Fields = []hotline.Field{hotline.NewField(hotline.FieldError, []byte(refusal))}
	}
	var sent []tea.Msg
	m.messageSink = func(msg tea.Msg) { sent = append(sent, msg) }
	if _, err := handler(context.Background(), nil, &reply); err != nil {
		t.Fatalf("reply handler: %v", err)
	}
	m.messageSink = nil
	for _, msg := range sent {
		play(t, m, msg)
	}
}

// lastOfType is the last transaction of the given type that was sent.
func lastOfType(t *testing.T, conn *recordingConn, kind hotline.TranType) hotline.Transaction {
	t.Helper()
	sent := conn.transactions(t)
	for i := len(sent) - 1; i >= 0; i-- {
		if sent[i].Type == kind {
			return sent[i]
		}
	}
	t.Fatalf("no %v among %v", kind, transactionTypes(sent))
	return hotline.Transaction{}
}

func countOfType(t *testing.T, conn *recordingConn, kind hotline.TranType) int {
	t.Helper()
	n := 0
	for _, tran := range conn.transactions(t) {
		if tran.Type == kind {
			n++
		}
	}
	return n
}

// submitCase fills in and submits one form.
type submitCase struct {
	name    string
	screen  Screen
	request hotline.TranType
	open    func(*testing.T, *Model, *ServerSession)
	want    string // text the form must keep
	success string // the toast once the server accepts
}

func submitCases() []submitCase {
	typeText := func(t *testing.T, m *Model, text string) { play(t, m, tea.PasteMsg{Content: text}) }
	enter := func(t *testing.T, m *Model) { play(t, m, specialKey(tea.KeyEnter)) }
	return []submitCase{
		{"account", ScreenAccountEdit, hotline.TranUpdateUser, func(t *testing.T, m *Model, s *ServerSession) {
			s.accountsScreen = NewAccountsScreen(nil, s.userAccess, m)
			m.PushScreen(ScreenAccounts)
			play(t, m, AccountNewRequestMsg{})
			typeText(t, m, "newlogin")
			enter(t, m)
		}, "newlogin", "Account saved"},
		{"article", ScreenNewsArticlePost, hotline.TranPostNewsArt, func(t *testing.T, m *Model, s *ServerSession) {
			s.newsScreen = NewNewsScreen(m)
			s.newsScreen.SetPath([]string{"General"})
			s.newsScreen.SetArticles(nil)
			m.PushScreen(ScreenNews)
			play(t, m, NewsPostArticleMsg{})
			typeText(t, m, "My subject")
			enter(t, m)
			typeText(t, m, "My long article")
			enter(t, m)
			enter(t, m)
		}, "My long article", "Article posted"},
		{"board post", ScreenLegacyNewsPost, hotline.TranOldPostNews, func(t *testing.T, m *Model, s *ServerSession) {
			s.messageBoardScreen = NewMessageBoardScreen("", m)
			m.PushScreen(ScreenMessageBoard)
			play(t, m, MessageBoardPostRequestedMsg{})
			typeText(t, m, "Hello board")
			enter(t, m)
			enter(t, m)
		}, "Hello board", "Posted"},
		{"bundle", ScreenNewsBundleForm, hotline.TranNewNewsFldr, func(t *testing.T, m *Model, s *ServerSession) {
			s.newsScreen = NewNewsScreen(m)
			m.PushScreen(ScreenNews)
			play(t, m, NewsCreateBundleMsg{})
			typeText(t, m, "My bundle")
			enter(t, m)
			enter(t, m)
		}, "My bundle", "Bundle created"},
		{"category", ScreenNewsCategoryForm, hotline.TranNewNewsCat, func(t *testing.T, m *Model, s *ServerSession) {
			s.newsScreen = NewNewsScreen(m)
			m.PushScreen(ScreenNews)
			play(t, m, NewsCreateCategoryMsg{})
			typeText(t, m, "My category")
			enter(t, m)
			enter(t, m)
		}, "My category", "Category created"},
	}
}

func TestARefusedChatInvitationIsNotARefusedMessage(t *testing.T) {
	m, session, conn := submitModel(t)
	play(t, m, ServerComposeMessageMsg{TargetUserID: 2})
	play(t, m, tea.PasteMsg{Content: "hi"})
	play(t, m, specialKey(tea.KeyEnter))
	message := lastOfType(t, conn, hotline.TranSendInstantMsg).ID
	refuse := func(text string) (pending, logged bool) {
		play(t, m, SessionMsg{SessionID: session.ID, Msg: serverMsgMsg{from: "bob", userID: 2, text: text, refused: true}})
		if m.CurrentScreen() != ScreenModal || !strings.Contains(screenText(m), text) {
			t.Fatalf("the refusal isn't shown:\n%s", screenText(m))
		}
		settleModal(m)
		play(t, m, specialKey(tea.KeyEscape))
		_, pending = session.submissions[message]
		return pending, strings.Contains(screenText(m), "message to bob not sent")
	}
	if pending, logged := refuse("bob does not accept private chats."); !pending || logged {
		t.Fatalf("invitation refused: message pending %v, logged as not sent %v", pending, logged)
	}
	if pending, logged := refuse("bob does not accept private messages."); pending || !logged {
		t.Fatalf("message refused: pending %v, logged as not sent %v", pending, logged)
	}
}

func TestTheDiscardWarningExpires(t *testing.T) {
	m, _, _ := submitModel(t)
	play(t, m, ServerComposeMessageMsg{TargetUserID: 2})
	play(t, m, tea.PasteMsg{Content: "precious"})
	warn := func() discardWarningMsg {
		_, cmd := m.Update(specialKey(tea.KeyEscape))
		warning, ok := runQuick(cmd)[0].(discardWarningMsg)
		if !ok {
			t.Fatal("esc gave no warning")
		}
		return warning
	}
	first := warn()
	play(t, m, discardExpiredMsg(first))
	second := warn()                     // it had gone, so esc warns again
	play(t, m, discardExpiredMsg(first)) // too late to end the second one
	play(t, m, second)
	play(t, m, specialKey(tea.KeyEscape))
	if m.visibleScreen() != ScreenServerUI {
		t.Fatalf("a second esc didn't close the form, on screen %v", m.visibleScreen())
	}
}

func TestFormsWaitForTheServer(t *testing.T) {
	for _, tc := range submitCases() {
		t.Run(tc.name+" refused", func(t *testing.T) {
			m, session, conn := submitModel(t)
			tc.open(t, m, session)
			request := lastOfType(t, conn, tc.request)
			if m.visibleScreen() != tc.screen || len(m.toasts) != 0 {
				t.Fatalf("before the reply: screen %v, toasts %q, want the form", m.visibleScreen(), toastTexts(m))
			}
			// Sending again while waiting does nothing.
			play(t, m, specialKey(tea.KeyEnter))
			if n := countOfType(t, conn, tc.request); n != 1 {
				t.Fatalf("sent %d requests, want 1", n)
			}

			answer(t, m, session, request, "You are not allowed.")
			if m.CurrentScreen() != ScreenModal || !strings.Contains(m.modalScreen.content, "You are not allowed.") {
				t.Fatalf("the refusal wasn't shown: screen %v", m.CurrentScreen())
			}
			play(t, m, modalCancelMessage(m, m.modalScreen.sessionID))
			if m.visibleScreen() != tc.screen || !strings.Contains(screenText(m), tc.want) || len(m.toasts) != 0 {
				t.Fatalf("after a refusal: screen %v, toasts %q, want the form with its text:\n%s",
					m.visibleScreen(), toastTexts(m), screenText(m))
			}
		})
		t.Run(tc.name+" accepted", func(t *testing.T) {
			m, session, conn := submitModel(t)
			tc.open(t, m, session)
			answer(t, m, session, lastOfType(t, conn, tc.request), "")
			if m.visibleScreen() == tc.screen {
				t.Fatal("the form stayed open after the server accepted")
			}
			if texts := toastTexts(m); len(texts) != 1 || texts[0] != tc.success {
				t.Fatalf("toasts = %q, want %q", texts, tc.success)
			}
			if last := lastTransaction(t, conn); last.Type == tc.request {
				t.Fatal("the list was not refreshed")
			}
		})
	}
}

func TestReplyAfterTheFormClosed(t *testing.T) {
	m, session, conn := submitModel(t)
	tc := submitCases()[2]
	tc.open(t, m, session)
	request := lastOfType(t, conn, tc.request)
	play(t, m, specialKey(tea.KeyEscape))
	play(t, m, specialKey(tea.KeyEscape))
	if m.visibleScreen() != ScreenMessageBoard {
		t.Fatalf("esc twice left the screen at %v", m.visibleScreen())
	}
	answer(t, m, session, request, "")
	if m.visibleScreen() != ScreenMessageBoard {
		t.Fatalf("a late reply moved to %v", m.visibleScreen())
	}
}

// sendMessage writes and sends a private message to alice.
func sendMessage(t *testing.T, m *Model, text string) {
	t.Helper()
	play(t, m, ServerComposeMessageMsg{TargetUserID: 1})
	play(t, m, tea.PasteMsg{Content: text})
	play(t, m, specialKey(tea.KeyEnter))
}

func TestPrivateMessageOutcomes(t *testing.T) {
	t.Run("accepted", func(t *testing.T) {
		m, session, conn := submitModel(t)
		sendMessage(t, m, "hi there")
		if m.visibleScreen() != ScreenServerUI || len(m.toasts) != 0 {
			t.Fatalf("before the reply: screen %v, toasts %q", m.visibleScreen(), toastTexts(m))
		}
		if !strings.Contains(screenText(m), "to alice: hi there") {
			t.Fatalf("the sent message isn't in the chat:\n%s", screenText(m))
		}
		answer(t, m, session, lastOfType(t, conn, hotline.TranSendInstantMsg), "")
		if texts := toastTexts(m); len(texts) != 1 || texts[0] != "Message sent to alice" {
			t.Fatalf("toasts = %q", texts)
		}
	})
	t.Run("refused", func(t *testing.T) {
		m, session, conn := submitModel(t)
		sendMessage(t, m, "hi there")
		answer(t, m, session, lastOfType(t, conn, hotline.TranSendInstantMsg), "You are not allowed to send private messages.")
		if m.CurrentScreen() != ScreenModal || !strings.Contains(m.modalScreen.content, "not allowed to send") || len(m.toasts) != 0 {
			t.Fatalf("screen %v, toasts %q, want only the refusal", m.CurrentScreen(), toastTexts(m))
		}
	})
	t.Run("not taken by the user", func(t *testing.T) {
		// The server says so in a message, and then accepts the request.
		m, session, conn := submitModel(t)
		sendMessage(t, m, "hi there")
		handlers := handlerRecorder{}
		m.registerHandlers(handlers, session.ID)
		var sent []tea.Msg
		m.messageSink = func(msg tea.Msg) { sent = append(sent, msg) }
		_, _ = handlers[hotline.TranServerMsg](context.Background(), nil, &hotline.Transaction{Fields: []hotline.Field{
			hotline.NewField(hotline.FieldData, []byte("alice does not accept private messages.")),
			hotline.NewField(hotline.FieldUserName, []byte("alice")),
			hotline.NewField(hotline.FieldUserID, []byte{0, 1}),
			hotline.NewField(hotline.FieldOptions, []byte{0, 2}),
		}})
		for _, msg := range sent {
			play(t, m, msg)
		}
		answer(t, m, session, lastOfType(t, conn, hotline.TranSendInstantMsg), "")
		if len(m.toasts) != 0 {
			t.Fatalf("toasts = %q, want no claim that it was sent", toastTexts(m))
		}
	})
}

func TestDeletingAnAccount(t *testing.T) {
	open := func(t *testing.T) (*Model, *ServerSession, *recordingConn) {
		m, session, conn := submitModel(t)
		alice := accountItem{login: "alice", name: "Alice"}
		session.accountsScreen = NewAccountsScreen([]accountItem{alice}, session.userAccess, m)
		m.PushScreen(ScreenAccounts)
		play(t, m, AccountEditRequestMsg{Account: alice})
		play(t, m, ctrlKey('d'))
		if n := countOfType(t, conn, hotline.TranDeleteUser); n != 0 || m.CurrentScreen() != ScreenModal {
			t.Fatalf("ctrl+d sent %d deletes, screen %v, want a question", n, m.CurrentScreen())
		}
		if !strings.Contains(screenText(m), "alice") {
			t.Fatalf("the question doesn't name the account:\n%s", screenText(m))
		}
		return m, session, conn
	}
	t.Run("enter keeps it", func(t *testing.T) {
		m, _, conn := open(t)
		play(t, m, specialKey(tea.KeyEnter))
		if countOfType(t, conn, hotline.TranDeleteUser) != 0 || m.visibleScreen() != ScreenAccountEdit {
			t.Fatalf("enter deleted the account, screen %v", m.visibleScreen())
		}
	})
	t.Run("confirmed", func(t *testing.T) {
		m, session, conn := open(t)
		play(t, m, specialKey(tea.KeyRight))
		play(t, m, specialKey(tea.KeyEnter))
		request := lastOfType(t, conn, hotline.TranDeleteUser)
		if len(m.toasts) != 0 {
			t.Fatalf("toasts before the reply = %q", toastTexts(m))
		}
		answer(t, m, session, request, "")
		if texts := toastTexts(m); len(texts) != 1 || texts[0] != "Account deleted" || m.visibleScreen() != ScreenAccounts {
			t.Fatalf("toasts %q, screen %v", texts, m.visibleScreen())
		}
	})
	t.Run("refused", func(t *testing.T) {
		m, session, conn := open(t)
		play(t, m, specialKey(tea.KeyRight))
		play(t, m, specialKey(tea.KeyEnter))
		answer(t, m, session, lastOfType(t, conn, hotline.TranDeleteUser), "No.")
		if len(m.toasts) != 0 || m.CurrentScreen() != ScreenModal {
			t.Fatalf("toasts %q, screen %v, want the refusal", toastTexts(m), m.CurrentScreen())
		}
	})
}

// accountFields are the fields inside an account update.
func accountFields(t *testing.T, request hotline.Transaction) map[hotline.FieldType][]byte {
	t.Helper()
	data := request.Field(hotline.FieldData).Data[2:]
	fields := map[hotline.FieldType][]byte{}
	for len(data) > 0 {
		size := 4 + int(data[2])<<8 + int(data[3])
		var field hotline.Field
		if err := field.UnmarshalBinary(data[:size]); err != nil {
			t.Fatal(err)
		}
		fields[field.Type] = field.Data
		data = data[size:]
	}
	return fields
}

func TestRenamingAnAccountNamesTheOldLogin(t *testing.T) {
	m, session, conn := submitModel(t)
	session.accountsScreen = NewAccountsScreen(nil, session.userAccess, m)
	m.PushScreen(ScreenAccounts)
	play(t, m, AccountEditRequestMsg{Account: accountItem{login: "alice", name: "Alice", hasPass: true}})
	play(t, m, tea.PasteMsg{Content: "2"})
	play(t, m, specialKey(tea.KeyEnter))
	fields := accountFields(t, lastOfType(t, conn, hotline.TranUpdateUser))
	if got := string(hotline.Obfuscate(fields[hotline.FieldUserLogin])); got != "alice2" {
		t.Fatalf("new login = %q", got)
	}
	if got := string(hotline.Obfuscate(fields[hotline.FieldData])); got != "alice" {
		t.Fatalf("old login = %q, want alice, or the server makes a second account", got)
	}
	if got := fields[hotline.FieldUserPassword]; string(got) != "\x00" {
		t.Fatalf("password = %q, want it left as it is", got)
	}
}

func TestEditingAnAccountNamesItsLogin(t *testing.T) {
	// 1.9.1 refuses an edit without the login as a duplicate new account.
	request, err := accountUpdate(AccountsSaveMsg{Login: "alice", OriginalLogin: "alice", Name: "Alice"}, textEncoding(false))
	if err != nil {
		t.Fatal(err)
	}
	fields := accountFields(t, request)
	if got := string(hotline.Obfuscate(fields[hotline.FieldData])); got != "alice" {
		t.Fatalf("existing login = %q, want alice", got)
	}
}

func TestAccountPasswordIsTheOneItsOwnerLogsInWith(t *testing.T) {
	for name, msg := range map[string]AccountsSaveMsg{
		"new account":      {Login: "alice", Password: "secret", PasswordChanged: true, IsNew: true},
		"existing account": {Login: "alice", OriginalLogin: "alice", Password: "secret", PasswordChanged: true},
	} {
		t.Run(name, func(t *testing.T) {
			request, err := accountUpdate(msg, textEncoding(false))
			if err != nil {
				t.Fatal(err)
			}
			// A client logs in with the password obfuscated.
			if got, want := accountFields(t, request)[hotline.FieldUserPassword], hotline.Obfuscate([]byte("secret")); !bytes.Equal(got, want) {
				t.Fatalf("password = %x, want %x", got, want)
			}
		})
	}
}

func TestNewAccountWithoutAPassword(t *testing.T) {
	m, session, conn := submitModel(t)
	submitCases()[0].open(t, m, session)
	fields := accountFields(t, lastOfType(t, conn, hotline.TranUpdateUser))
	if password, sent := fields[hotline.FieldUserPassword]; sent {
		t.Fatalf("password = %q, want none", password)
	}
	if _, sent := fields[hotline.FieldData]; sent {
		t.Fatal("a new account named an old login")
	}
}

func TestAccountRefusedFromItsLastField(t *testing.T) {
	// Enter on a Huh form's last field can end the form, which then draws
	// nothing.
	m, session, conn := submitModel(t)
	session.accountsScreen = NewAccountsScreen(nil, session.userAccess, m)
	m.PushScreen(ScreenAccounts)
	play(t, m, AccountNewRequestMsg{})
	play(t, m, tea.PasteMsg{Content: "newlogin"})
	for range 2 + len(accessBitsByCategory) {
		play(t, m, specialKey(tea.KeyTab))
	}
	play(t, m, specialKey(tea.KeyEnter))
	answer(t, m, session, lastOfType(t, conn, hotline.TranUpdateUser), "No.")
	settleModal(m)
	play(t, m, specialKey(tea.KeyEscape))
	if text := screenText(m); m.visibleScreen() != ScreenAccountEdit || !strings.Contains(text, "Miscellaneous") ||
		session.accountEditScreen.editedLogin != "newlogin" {
		t.Fatalf("screen %v:\n%s", m.visibleScreen(), text)
	}
}

func TestRequestThatCannotBeWrittenKeepsTheForm(t *testing.T) {
	m, session, _ := submitModel(t)
	tc := submitCases()[2]
	session.hlClient = loggedInClient(m, &handlerWriteErrorConn{err: errors.New("broken pipe")})
	tc.open(t, m, session)
	if m.CurrentScreen() != ScreenModal || !strings.Contains(m.modalScreen.content, "broken pipe") {
		t.Fatalf("screen = %v, want the failure", m.CurrentScreen())
	}
	settleModal(m)
	play(t, m, specialKey(tea.KeyEscape))
	if !strings.Contains(screenText(m), tc.want) || session.legacyNewsPostScreen.sending {
		t.Fatalf("the post was lost:\n%s", screenText(m))
	}
}

func TestReplyForAnotherTab(t *testing.T) {
	m, session, conn := submitModel(t)
	other := newTestSession("other")
	other.serverScreen = NewServerScreen(m)
	m.sessions = append(m.sessions, other)
	tc := submitCases()[2]
	tc.open(t, m, session)
	request := lastOfType(t, conn, tc.request)
	play(t, m, specialKey(tea.KeyF2))
	answer(t, m, session, request, "")
	if m.activeSession() != other || m.visibleScreen() != ScreenServerUI {
		t.Fatalf("the reply moved the other tab to %v", m.visibleScreen())
	}
	play(t, m, specialKey(tea.KeyF1))
	if m.visibleScreen() != ScreenMessageBoard {
		t.Fatalf("back on the tab: screen %v, want the board", m.visibleScreen())
	}
	play(t, m, specialKey(tea.KeyEscape))
	if m.visibleScreen() != ScreenServerUI {
		t.Fatalf("esc from the board went to %v", m.visibleScreen())
	}
}

func TestReplyingFromAnArticleReturnsToTheList(t *testing.T) {
	m, session, conn := submitModel(t)
	session.newsScreen = NewNewsScreen(m)
	session.newsScreen.SetPath([]string{"General"})
	session.newsScreen.SetArticles(nil)
	m.PushScreen(ScreenNews)
	session.newsArticleViewScreen = NewNewsArticleViewScreen(3, "Hi", "bob", [8]byte{}, "Hello", []string{"General"}, m)
	m.PushScreen(ScreenNewsArticleView)
	play(t, m, NewsArticleViewReplyMsg{ArticleID: 3, Subject: "Re: Hi", Path: []string{"General"}})
	play(t, m, specialKey(tea.KeyEnter))
	play(t, m, tea.PasteMsg{Content: "Hello yourself"})
	play(t, m, specialKey(tea.KeyEnter))
	play(t, m, specialKey(tea.KeyEnter))
	answer(t, m, session, lastOfType(t, conn, hotline.TranPostNewsArt), "")
	if m.visibleScreen() != ScreenNews || lastTransaction(t, conn).Type != hotline.TranGetNewsArtNameList {
		t.Fatalf("screen %v, want the refreshed list", m.visibleScreen())
	}
	if len(session.screenHistory) != 2 || len(m.screenHistory) != 2 {
		t.Fatalf("histories = %v and %v, want the list over the server", session.screenHistory, m.screenHistory)
	}
}

// Logins on older servers are in Mac Roman, which a text field can't hold.
func TestEditingAnAccountKeepsAMacRomanLogin(t *testing.T) {
	m, session, conn := submitModel(t)
	session.accountsScreen = NewAccountsScreen(nil, session.userAccess, m)
	m.PushScreen(ScreenAccounts)
	play(t, m, AccountEditRequestMsg{Account: accountItem{login: "caf\x8e", name: "x"}})
	screen := session.accountEditScreen
	if screen.editedLogin != "café" {
		t.Fatalf("the form shows %q", screen.editedLogin)
	}
	play(t, m, specialKey(tea.KeyEnter))
	sent := lastOfType(t, conn, hotline.TranUpdateUser)
	obfuscated := hotline.Obfuscate([]byte("caf\x8e"))
	// Once to say which account it is, and once as its login from now on.
	if len(sent.Fields) != 1 || bytes.Count(sent.Fields[0].Data, obfuscated) != 2 ||
		bytes.Count(sent.Fields[0].Data, hotline.Obfuscate([]byte("caf"))) != 2 {
		t.Fatalf("sent %v, want the login twice, as it was", sent.Fields)
	}

	screen.editedLogin = "cafés"
	if got := screen.login(); got != "caf\x8es" {
		t.Fatalf("a changed login goes out as %q, want it in the server's encoding", got)
	}
	screen.editedLogin = "日本"
	if got := screen.login(); got != "日本" {
		t.Fatalf("login = %q", got)
	}
}
