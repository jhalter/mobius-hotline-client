package internal

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
)

// privateMessage delivers a private message from bob.
func privateMessage(t *testing.T, m *Model, session *ServerSession, text string) {
	t.Helper()
	play(t, m, SessionMsg{SessionID: session.ID, Msg: serverMsgMsg{from: "bob", userID: 2, text: text, time: "10:15"}})
}

func TestTypingAsAPrivateMessageArrives(t *testing.T) {
	m, session, conn := submitModel(t)
	play(t, m, tea.PasteMsg{Content: "hello "})
	privateMessage(t, m, session, "are you there?")
	if m.CurrentScreen() != ScreenModal {
		t.Fatalf("screen = %v, want the message", m.CurrentScreen())
	}
	for _, key := range []tea.Msg{keyPress("n"), keyPress("y"), specialKey(tea.KeyEnter), specialKey(tea.KeyEscape)} {
		_, _ = m.Update(key)
	}
	if m.CurrentScreen() != ScreenModal || len(session.privateMessages) != 1 {
		t.Fatalf("typing answered the message: screen %v, %d messages", m.CurrentScreen(), len(session.privateMessages))
	}
	if got := session.serverScreen.chatInput.Value(); got != "hello ny" {
		t.Fatalf("chat input = %q, want what was typed", got)
	}
	if len(conn.transactions(t)) != 0 {
		t.Fatal("the half-written chat line was sent")
	}
}

func TestNoLetterShortcutsInDialogs(t *testing.T) {
	m, session, _ := submitModel(t)
	privateMessage(t, m, session, "hi")
	settleModal(m)
	for _, key := range []string{"n", "y", "h", "l"} {
		play(t, m, keyPress(key))
		if m.CurrentScreen() != ScreenModal {
			t.Fatalf("%q closed the message", key)
		}
	}
	play(t, m, specialKey(tea.KeyEnter))
	if m.visibleScreen() != ScreenComposeMessage {
		t.Fatalf("enter after h and l went to %v, want a reply", m.visibleScreen())
	}
}

func TestPrivateMessagesStayInTheChat(t *testing.T) {
	m, session, _ := submitModel(t)
	privateMessage(t, m, session, "lunch at noon?")
	settleModal(m)
	play(t, m, specialKey(tea.KeyEscape))
	if text := screenText(m); m.CurrentScreen() != ScreenServerUI || !strings.Contains(text, "bob: lunch at noon?") {
		t.Fatalf("closing the message lost it:\n%s", text)
	}
}

func TestDialogsWaitForWriting(t *testing.T) {
	m, session, _ := submitModel(t)
	play(t, m, ServerComposeMessageMsg{TargetUserID: 1})
	play(t, m, tea.PasteMsg{Content: "Dear alice"})
	privateMessage(t, m, session, "me first")
	if m.visibleScreen() != ScreenComposeMessage {
		t.Fatalf("a message took over from writing: screen %v", m.visibleScreen())
	}
	if texts := toastTexts(m); len(texts) != 1 || !strings.Contains(texts[0], "bob") {
		t.Fatalf("toasts = %q, want one about bob", texts)
	}
	play(t, m, specialKey(tea.KeyEnter))
	if m.CurrentScreen() != ScreenModal || !strings.Contains(m.modalScreen.content, "me first") {
		t.Fatalf("the message didn't follow: screen %v", m.CurrentScreen())
	}
}

func TestLongDialogsScroll(t *testing.T) {
	m, session, _ := submitModel(t)
	m.width, m.height = 80, 24
	var terms strings.Builder
	for i := range 60 {
		fmt.Fprintf(&terms, "Rule %d\n", i)
	}
	terms.WriteString("The end")
	play(t, m, SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: terms.String()}})
	settleModal(m)
	if text := screenText(m); !strings.Contains(text, "Rule 0") || !strings.Contains(text, "Agree") || !strings.Contains(text, "scroll") {
		t.Fatalf("agreement:\n%s", text)
	}
	play(t, m, specialKey(tea.KeyEnd))
	if text := screenText(m); !strings.Contains(text, "The end") || !strings.Contains(text, "Agree") {
		t.Fatalf("the end can't be reached:\n%s", text)
	}
}

func TestEscKeepsUnsentText(t *testing.T) {
	forms := map[string]func(*testing.T, *Model, *ServerSession){
		"message": func(t *testing.T, m *Model, _ *ServerSession) { play(t, m, ServerComposeMessageMsg{TargetUserID: 1}) },
		"article": func(t *testing.T, m *Model, s *ServerSession) {
			s.newsScreen = NewNewsScreen(m)
			m.PushScreen(ScreenNews)
			play(t, m, NewsPostArticleMsg{Subject: "Re: Hello", ParentID: 1})
		},
		"board": func(t *testing.T, m *Model, s *ServerSession) {
			s.messageBoardScreen = NewMessageBoardScreen("", m)
			m.PushScreen(ScreenMessageBoard)
			play(t, m, MessageBoardPostRequestedMsg{})
		},
	}
	for name, open := range forms {
		t.Run(name, func(t *testing.T) {
			m, session, _ := submitModel(t)
			open(t, m, session)
			form := m.visibleScreen()
			play(t, m, tea.PasteMsg{Content: "precious"})
			play(t, m, specialKey(tea.KeyEscape))
			if m.visibleScreen() != form || !strings.Contains(screenText(m), "precious") {
				t.Fatalf("esc threw the text away, screen %v", m.visibleScreen())
			}
			if texts := toastTexts(m); len(texts) != 1 || texts[0] != "esc again to discard" {
				t.Fatalf("toasts = %q", texts)
			}
			play(t, m, keyPress("x")) // still writing, so the next esc asks again
			play(t, m, specialKey(tea.KeyEscape))
			if m.visibleScreen() != form {
				t.Fatal("esc after more typing threw the text away")
			}
			play(t, m, specialKey(tea.KeyEscape))
			if m.visibleScreen() == form {
				t.Fatal("esc twice didn't close the form")
			}
		})
		t.Run(name+" untouched", func(t *testing.T) {
			m, session, _ := submitModel(t)
			open(t, m, session)
			form := m.visibleScreen()
			play(t, m, specialKey(tea.KeyEscape))
			if m.visibleScreen() == form {
				t.Fatal("esc didn't close a form with nothing written")
			}
		})
	}
}

func TestDeletingABookmarkAsks(t *testing.T) {
	m := newTestModel(t)
	m.width, m.height = 100, 30
	m.preferencesWriter = func(string, Settings) error { return nil }
	m.prefs.Bookmarks = []Bookmark{{Name: "Spot", Addr: "spot:5500"}, {Name: "Rex", Addr: "rex:5500"}}
	play(t, m, HomeBookmarksMsg{})
	play(t, m, keyPress("x"))
	if m.CurrentScreen() != ScreenModal || !strings.Contains(screenText(m), "Spot") {
		t.Fatalf("x didn't ask first, screen %v:\n%s", m.CurrentScreen(), screenText(m))
	}
	play(t, m, specialKey(tea.KeyEnter))
	if len(m.prefs.Bookmarks) != 2 || len(m.bookmarkScreen.list.Items()) != 2 || m.CurrentScreen() != ScreenBookmarks {
		t.Fatalf("enter deleted the bookmark: %v", m.prefs.Bookmarks)
	}
	play(t, m, keyPress("x"))
	play(t, m, specialKey(tea.KeyRight))
	play(t, m, specialKey(tea.KeyEnter))
	if len(m.prefs.Bookmarks) != 1 || m.prefs.Bookmarks[0].Name != "Rex" || len(m.bookmarkScreen.list.Items()) != 1 {
		t.Fatalf("bookmarks = %v, %d rows", m.prefs.Bookmarks, len(m.bookmarkScreen.list.Items()))
	}
}

func TestQuittingDuringATransferAsks(t *testing.T) {
	quits := func(cmd tea.Cmd) bool {
		for _, msg := range runQuick(cmd) {
			if _, ok := msg.(tea.QuitMsg); ok {
				return true
			}
		}
		return false
	}
	open := func(t *testing.T) *Model {
		m := newTestModel(t)
		m.width, m.height = 100, 30
		m.taskManager.Add(&Task{ID: "one", FileName: "big.sit", Status: TaskActive})
		_, cmd := m.Update(ctrlKey('q'))
		if quits(cmd) || m.CurrentScreen() != ScreenModal || !strings.Contains(screenText(m), "1 transfer") {
			t.Fatalf("ctrl+q didn't ask, screen %v", m.CurrentScreen())
		}
		return m
	}
	t.Run("stay", func(t *testing.T) {
		m := open(t)
		play(t, m, specialKey(tea.KeyEnter))
		if m.CurrentScreen() != ScreenHome {
			t.Fatalf("screen = %v", m.CurrentScreen())
		}
	})
	t.Run("ctrl+q again", func(t *testing.T) {
		m := open(t)
		if _, cmd := m.Update(ctrlKey('q')); !quits(cmd) {
			t.Fatal("ctrl+q twice didn't quit")
		}
	})
	t.Run("over another dialog", func(t *testing.T) {
		m := newTestModel(t)
		m.taskManager.Add(&Task{ID: "one", Status: TaskActive})
		play(t, m, errorMsg{text: "Something"})
		if _, cmd := m.Update(ctrlKey('q')); quits(cmd) || !strings.Contains(m.modalScreen.content, "Something") {
			t.Fatal("ctrl+q quit, or replaced the dialog")
		}
		if texts := toastTexts(m); len(texts) != 1 || !strings.Contains(texts[0], "ctrl+q again") {
			t.Fatalf("toasts = %q", texts)
		}
		if _, cmd := m.Update(ctrlKey('q')); !quits(cmd) {
			t.Fatal("ctrl+q twice didn't quit")
		}
	})
}

func TestInvitationsWaitForWriting(t *testing.T) {
	m, session, _ := submitModel(t)
	play(t, m, HomeSettingsMsg{}) // ignored: not on the home screen
	m.handleHomeSettingsMsg()
	play(t, m, SessionMsg{SessionID: session.ID, Msg: chatInviteMsg{chatID: 9, fromName: "bob", fromID: 2}})
	if m.CurrentScreen() != ScreenSettings {
		t.Fatalf("an invitation took over from the settings: %v", m.CurrentScreen())
	}
	if texts := toastTexts(m); len(texts) != 1 || !strings.Contains(texts[0], "bob") {
		t.Fatalf("toasts = %q", texts)
	}
	play(t, m, specialKey(tea.KeyEscape))
	if !m.isShowingChatInviteModalForSession(session.ID) {
		t.Fatalf("the invitation didn't follow: %v", m.CurrentScreen())
	}
}

func TestMessagesWaitForWritingUnderTheQuickMenu(t *testing.T) {
	m, session, _ := submitModel(t)
	play(t, m, ServerComposeMessageMsg{TargetUserID: 1})
	draft := session.composeMessageScreen
	play(t, m, ctrlKey('k'))
	privateMessage(t, m, session, "hi")
	play(t, m, specialKey(tea.KeyEscape))
	if m.visibleScreen() != ScreenComposeMessage || session.composeMessageScreen != draft {
		t.Fatalf("screen = %v, want the same draft", m.visibleScreen())
	}
}

func TestReplyGoesBackToWhereTheUserWas(t *testing.T) {
	m, session, _ := submitModel(t)
	session.filesScreen = NewFilesScreen(m)
	m.PushScreen(ScreenFiles)
	privateMessage(t, m, session, "hi")
	settleModal(m)
	play(t, m, specialKey(tea.KeyEnter))
	if m.visibleScreen() != ScreenComposeMessage {
		t.Fatalf("screen = %v, want a reply", m.visibleScreen())
	}
	play(t, m, specialKey(tea.KeyEscape))
	if m.visibleScreen() != ScreenFiles {
		t.Fatalf("closing the reply went to %v, want the files", m.visibleScreen())
	}
}

func TestDialogsTakeKeysOnceTypingStops(t *testing.T) {
	m, session, _ := submitModel(t)
	privateMessage(t, m, session, "one")
	first := modalSettledMsg{token: m.modalScreen.modalToken, keysHeld: m.modalScreen.keysHeld}
	_, _ = m.Update(keyPress("a"))
	_, _ = m.Update(first) // the wait that key cut short
	play(t, m, specialKey(tea.KeyEscape))
	if m.CurrentScreen() != ScreenModal {
		t.Fatal("the dialog took a key before typing stopped")
	}
	// A second message takes the place of the first, and waits again.
	settleModal(m)
	privateMessage(t, m, session, "two")
	play(t, m, specialKey(tea.KeyEscape))
	if len(session.privateMessages) != 2 {
		t.Fatal("a key meant for the first message closed the second")
	}
	// Answering one dialog leads straight on to the next.
	settleModal(m)
	play(t, m, specialKey(tea.KeyEscape))
	play(t, m, specialKey(tea.KeyEscape))
	if m.CurrentScreen() != ScreenServerUI || len(session.privateMessages) != 0 {
		t.Fatalf("screen %v with %d messages left", m.CurrentScreen(), len(session.privateMessages))
	}
}

func TestClickingAgreeInTheAgreementsText(t *testing.T) {
	m, session, _ := submitModel(t)
	play(t, m, SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: "Agree to be nice."}})
	for y, line := range strings.Split(ansi.Strip(m.modalScreen.View().Content), "\n") {
		if x := strings.Index(line, "Agree to"); x >= 0 {
			if _, cmd := m.modalScreen.Update(tea.MouseClickMsg{X: ansi.StringWidth(line[:x]) + 1, Y: y}); cmd != nil {
				t.Fatal("clicking the text agreed to it")
			}
			return
		}
	}
	t.Fatal("the text isn't shown")
}

func toastTexts(m *Model) []string {
	var texts []string
	for _, toast := range m.toasts {
		texts = append(texts, toast.text)
	}
	return texts
}

func submitModel(t *testing.T) (*Model, *ServerSession, *recordingConn) {
	m, session := newServerUITestModel(t)
	m.width, m.height = 100, 40
	conn := attachRecordingClient(m, session)
	session.userList = []hotline.User{{ID: 1, Name: "alice"}, {ID: 2, Name: "bob"}}
	for _, access := range []hotline.Access{hotline.AccessCreateUser, hotline.AccessModifyUser, hotline.AccessDeleteUser} {
		session.userAccess.Set(access)
	}
	return m, session, conn
}
