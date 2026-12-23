package internal

import (
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

// twoServers is a model on the first of two servers.
func twoServers(t *testing.T) *Model {
	t.Helper()
	m, _ := newServerUITestModel(t)
	other := newTestSession("other")
	other.DisplayName = "Other"
	other.serverScreen = NewServerScreen(m)
	m.sessions = append(m.sessions, other)
	return m
}

func TestLeavingGlobalScreensReturnsToTheServer(t *testing.T) {
	opened := map[string]func(*testing.T, *Model){
		"bookmarks": func(t *testing.T, m *Model) { play(t, m, keyPress("b")) },
		"join":      func(t *testing.T, m *Model) { play(t, m, keyPress("j")) },
		"settings":  func(t *testing.T, m *Model) { play(t, m, keyPress("s")) },
		"tracker": func(t *testing.T, m *Model) {
			_, _ = m.Update(QuickMenuTrackerMsg{})
			_, _ = m.Update(trackerFetchResultMsg{attemptID: m.loadingScreen.attemptID, msg: trackerListMsg{}})
		},
	}
	for name, open := range opened {
		t.Run(name, func(t *testing.T) {
			m := twoServers(t)
			play(t, m, ctrlKey('k'))
			open(t, m)
			if isServerScreen(m.CurrentScreen()) || m.CurrentScreen() == ScreenQuickMenu {
				t.Fatalf("screen = %v, want the menu's destination", m.CurrentScreen())
			}
			play(t, m, specialKey(tea.KeyEscape))
			if m.CurrentScreen() != ScreenServerUI {
				t.Fatalf("esc went to %v, want the server", m.CurrentScreen())
			}
		})
	}
}

func TestBookmarkFormReturnsToTheBookmarks(t *testing.T) {
	for _, key := range []string{"e", "n"} {
		for _, finish := range []rune{tea.KeyEnter, tea.KeyEscape} {
			m := twoServers(t)
			m.preferencesWriter = func(string, Settings) error { return nil }
			m.prefs.Bookmarks = []Bookmark{{Name: "Spot", Addr: "spot.example:5500", Login: "guest"}}
			play(t, m, ctrlKey('k'))
			play(t, m, keyPress("b"))
			play(t, m, keyPress(key))
			if m.CurrentScreen() != ScreenJoinServer {
				t.Fatalf("%s opened %v, want the form", key, m.CurrentScreen())
			}
			if key == "n" {
				m.joinServerScreen.server = "new.example:5500"
			}
			play(t, m, specialKey(finish))
			if m.CurrentScreen() != ScreenBookmarks {
				t.Fatalf("%s then %v went to %v, want the bookmarks", key, finish, m.CurrentScreen())
			}
			play(t, m, specialKey(tea.KeyEscape))
			if m.CurrentScreen() != ScreenServerUI {
				t.Fatalf("esc from the bookmarks went to %v, want the server", m.CurrentScreen())
			}
		}
	}
}

func TestTabKeysShowTheServer(t *testing.T) {
	for _, screen := range []Screen{ScreenHome, ScreenBookmarks, ScreenTracker} {
		m := twoServers(t)
		m.homeScreen = NewHomeScreen(m)
		m.bookmarkScreen = NewBookmarkScreen(nil, m)
		m.trackerScreen = NewTrackerScreen(nil, m)
		m.NavigateTo(screen)
		play(t, m, specialKey(tea.KeyF2))
		if m.activeSessionIndex != 1 || m.CurrentScreen() != ScreenServerUI {
			t.Fatalf("F2 on %v: tab %d, screen %v, want the second server", screen, m.activeSessionIndex, m.CurrentScreen())
		}
	}
	// The key for the tab already chosen shows it too.
	m := twoServers(t)
	m.homeScreen = NewHomeScreen(m)
	m.NavigateTo(ScreenHome)
	play(t, m, specialKey(tea.KeyF1))
	if m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("F1 on home stayed on %v", m.CurrentScreen())
	}
}

func TestTabKeysKeepFormsBeingFilledIn(t *testing.T) {
	for _, open := range []func(*Model) tea.Cmd{(*Model).handleHomeJoinServerMsg, (*Model).handleHomeSettingsMsg} {
		m := twoServers(t)
		open(m)
		history := slices.Clone(m.screenHistory)
		play(t, m, specialKey(tea.KeyF2))
		if m.activeSessionIndex != 0 || !reflect.DeepEqual(m.screenHistory, history) {
			t.Fatalf("F2 in a form: tab %d, history %v, want no change from %v", m.activeSessionIndex, m.screenHistory, history)
		}
	}
}

func TestGlobalKeysCloseWhatTheyOpened(t *testing.T) {
	for key, screen := range map[rune]Screen{'k': ScreenQuickMenu, 'l': ScreenLogs} {
		m := twoServers(t)
		play(t, m, ctrlKey(key))
		if m.CurrentScreen() != screen {
			t.Fatalf("ctrl+%c opened %v", key, m.CurrentScreen())
		}
		play(t, m, ctrlKey(key))
		if m.CurrentScreen() != ScreenServerUI || slices.Contains(m.screenHistory, screen) {
			t.Fatalf("ctrl+%c again left history %v, want the server", key, m.screenHistory)
		}
	}
}

func TestErrorsElsewhereKeepTheConnectingScreen(t *testing.T) {
	for name, send := range map[string]func(*Model) tea.Msg{
		"app error": func(*Model) tea.Msg { return errorMsg{text: "Server connection closed."} },
		"session error": func(m *Model) tea.Msg {
			return SessionMsg{SessionID: m.activeSession().ID, Msg: errorMsg{text: "No."}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := twoServers(t)
			attemptID, _ := m.startConnectAttempt()
			screen, cmd := NewConnectingScreen("Third", "tester", false, m)
			m.showConnectAttemptScreen(attemptID, screen, cmd)

			_, _ = m.Update(send(m))
			if m.CurrentScreen() != ScreenModal {
				t.Fatalf("screen = %v, want the error", m.CurrentScreen())
			}
			settleModal(m)
			play(t, m, specialKey(tea.KeyEscape))
			if m.CurrentScreen() != ScreenLoading {
				t.Fatalf("after the error: %v, want the connection still shown", m.CurrentScreen())
			}
			play(t, m, specialKey(tea.KeyEscape))
			if len(m.connectAttempts) != 0 || m.CurrentScreen() != ScreenServerUI {
				t.Fatalf("esc left %d attempts on screen %v", len(m.connectAttempts), m.CurrentScreen())
			}
		})
	}
}

// A form under another screen is still open: switching tabs mustn't lose it.
func TestSwitchingTabsKeepsAFormUnderTheLogs(t *testing.T) {
	m, _ := newServerUITestModel(t)
	m.handleHomeJoinServerMsg()
	play(t, m, ctrlKey('l'))
	play(t, m, specialKey(tea.KeyF1))
	if !toasted(m, "Close the open form first") {
		t.Fatalf("toasts = %v", toastTexts(m))
	}
	play(t, m, ctrlKey('l'))
	if m.CurrentScreen() != ScreenJoinServer {
		t.Fatalf("on screen %v, want the form", m.CurrentScreen())
	}
}

func TestAnUploadGoesToTheServerItWasPickedFor(t *testing.T) {
	m, first := newServerUITestModel(t)
	other := newTestSession("other")
	other.serverScreen = NewServerScreen(m)
	m.sessions = append(m.sessions, other)
	first.filesScreen = NewFilesScreen(m)
	m.PushScreen(ScreenFiles)
	_ = m.handleFilesUploadMsg()
	play(t, m, ctrlKey('k'))
	play(t, m, specialKey(tea.KeyF2))
	if m.activeSession() != first {
		t.Fatal("the tab changed under the picker")
	}
	_ = m.switchToSession(1) // as answering a private message does
	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	prepared := runCommandAs[fileUploadPreparedMsg](t, m.handleFilePickerFileSelectedMsg(FilePickerFileSelectedMsg{Path: path}))
	if prepared.err != nil || prepared.sessionID != first.ID {
		t.Fatalf("uploads to %q, %v", prepared.sessionID, prepared.err)
	}
}

func TestDecliningAnAgreementKeepsTheRest(t *testing.T) {
	decline := func(t *testing.T, m *Model, session *ServerSession) {
		t.Helper()
		play(t, m, SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: "Rules"}})
		if !m.isAgreementModalForSession(session.ID) {
			t.Fatalf("no agreement, on screen %v", m.CurrentScreen())
		}
		play(t, m, modalButtonMessage(m, ModalTypeAgreement, "Disagree", session.ID))
		if m.getSessionByID(session.ID) != nil || m.CurrentScreen() == ScreenModal {
			t.Fatal("the server wasn't declined")
		}
	}
	t.Run("a message on another tab", func(t *testing.T) {
		m, session, _ := droppingModel(t)
		first := m.sessions[0]
		first.userList = []hotline.User{{ID: 3, Name: "carol"}}
		_ = m.showSession(0)
		play(t, m, ServerComposeMessageMsg{TargetUserID: 3})
		typeText(t, m, "precious")
		decline(t, m, session)
		if m.activeSession() != first || m.visibleScreen() != ScreenComposeMessage || !strings.Contains(screenText(m), "precious") {
			t.Fatalf("on screen %v:\n%s", m.visibleScreen(), screenText(m))
		}
	})
	t.Run("a form over the tab itself", func(t *testing.T) {
		m, session, _ := droppingModel(t)
		_ = m.handleHomeJoinServerMsg()
		typeText(t, m, "typed")
		decline(t, m, session)
		if m.CurrentScreen() != ScreenJoinServer || !strings.Contains(screenText(m), "typed") {
			t.Fatalf("on screen %v", m.CurrentScreen())
		}
		play(t, m, specialKey(tea.KeyEscape))
		if m.visibleScreen() != ScreenServerUI || m.activeSession() == nil {
			t.Fatalf("esc went to %v", m.visibleScreen())
		}
	})
	t.Run("the only server", func(t *testing.T) {
		m, session := newServerUITestModel(t)
		attachRecordingClient(m, session)
		decline(t, m, session)
		if m.CurrentScreen() != ScreenHome {
			t.Fatalf("on screen %v", m.CurrentScreen())
		}
	})
}

func TestADialogOrConnectionComesFirst(t *testing.T) {
	keys := []tea.KeyPressMsg{
		ctrlKey('l'), ctrlKey('k'), specialKey(tea.KeyF1), specialKey(tea.KeyF3), specialKey(tea.KeyF10),
		{Code: tea.KeyRight, Mod: tea.ModShift}, {Code: tea.KeyLeft, Mod: tea.ModShift},
		{Code: tea.KeyTab, Mod: tea.ModCtrl}, {Code: tea.KeyTab, Mod: tea.ModCtrl | tea.ModShift},
	}
	blocked := func(t *testing.T, m *Model, notice string) {
		t.Helper()
		history, tab := slices.Clone(m.screenHistory), m.activeSessionIndex
		for _, key := range keys {
			m.toasts = nil
			play(t, m, key)
			if !slices.Equal(m.screenHistory, history) || m.activeSessionIndex != tab {
				t.Fatalf("%s led to %v, tab %d", key, m.screenHistory, m.activeSessionIndex)
			}
			if !toasted(m, notice) {
				t.Fatalf("%s said %q", key, toastTexts(m))
			}
		}
	}
	t.Run("connecting", func(t *testing.T) {
		m, _, _ := droppingModel(t)
		id, _ := m.startConnectAttempt()
		_ = m.showConnectAttemptLoading(id, "Connecting")
		blocked(t, m, "esc stops connecting")
		play(t, m, specialKey(tea.KeyEscape))
		if _, alive := m.connectAttempts[id]; alive || m.visibleScreen() != ScreenServerUI {
			t.Fatalf("esc left the attempt alive %v, on screen %v", alive, m.visibleScreen())
		}
	})
	t.Run("an error", func(t *testing.T) {
		m, _, _ := droppingModel(t)
		play(t, m, errorMsg{text: "Bad news"})
		blocked(t, m, "Answer the dialog first")
		settleModal(m)
		play(t, m, specialKey(tea.KeyEscape))
		play(t, m, specialKey(tea.KeyF1))
		if m.visibleScreen() != ScreenServerUI || m.activeSessionIndex != 0 {
			t.Fatalf("on screen %v, tab %d", m.visibleScreen(), m.activeSessionIndex)
		}
	})
}

func TestALateAgreementKeepsAMessageBeingWritten(t *testing.T) {
	m, session := newServerUITestModel(t)
	attachRecordingClient(m, session)
	session.userList = []hotline.User{{ID: 3, Name: "carol"}}
	play(t, m, ServerComposeMessageMsg{TargetUserID: 3})
	typeText(t, m, "precious")
	play(t, m, SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: "Rules"}})
	play(t, m, modalButtonMessage(m, ModalTypeAgreement, "Agree", session.ID))
	play(t, m, SessionMsg{SessionID: session.ID, Msg: agreedMsg{}})
	if m.visibleScreen() != ScreenComposeMessage || !strings.Contains(screenText(m), "precious") {
		t.Fatalf("on screen %v:\n%s", m.visibleScreen(), screenText(m))
	}
}

func TestATrackerFailingUnderAnAgreementLeavesNoSpinner(t *testing.T) {
	m, session, _ := droppingModel(t)
	id, _ := m.startConnectAttempt()
	_ = m.showConnectAttemptLoading(id, "Connecting to tracker...")
	play(t, m, SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: "Rules"}})
	play(t, m, trackerFetchResultMsg{attemptID: id, msg: errorMsg{text: "no answer"}})
	if !m.isShowingAgreementModal() || countScreen(m.screenHistory, ScreenLoading) != 0 {
		t.Fatalf("screens %v", m.screenHistory)
	}
}

func TestAServerThatNeverLetsUsInCanBeLeft(t *testing.T) {
	m, session, _ := droppingModel(t)
	play(t, m, SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: "Rules"}})
	settleModal(m)
	play(t, m, specialKey(tea.KeyEscape))
	if !m.isAgreementModalForSession(session.ID) {
		t.Fatal("esc answered the agreement")
	}
	play(t, m, specialKey(tea.KeyEnter))
	if !session.agreementSubmitting || !strings.Contains(screenText(m), "Joining… · esc leaves the server") {
		t.Fatalf("submitting %v:\n%s", session.agreementSubmitting, screenText(m))
	}
	play(t, m, specialKey(tea.KeyF1))
	if !toasted(m, "esc leaves the server") {
		t.Fatalf("toasts %q", toastTexts(m))
	}
	play(t, m, specialKey(tea.KeyEscape))
	if m.getSessionByID(session.ID) != nil || m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("still joining, on screen %v", m.CurrentScreen())
	}
}

func TestATabShownAgainIsNotMarked(t *testing.T) {
	m, _, _ := droppingModel(t)
	last := m.sessions[2]
	_ = m.showSession(2)
	id, _ := m.startConnectAttempt()
	_ = m.showConnectAttemptLoading(id, "Connecting")
	play(t, m, SessionMsg{SessionID: last.ID, Msg: serverMsgMsg{from: "alice", userID: 4, text: "hello", time: "now"}})
	joined := newTestSession("new")
	joined.hlClient, joined.connectionCtx = loggedInClient(m, newQuietConn()), t.Context()
	play(t, m, serverConnectionAttemptMsg{attemptID: id, session: joined})
	if !last.calledFor {
		t.Fatal("the message isn't marked while another tab is shown")
	}
	play(t, m, SessionMsg{SessionID: joined.ID, Msg: agreementMsg{text: "Rules"}})
	play(t, m, modalButtonMessage(m, ModalTypeAgreement, "Disagree", joined.ID))
	settleModal(m)
	play(t, m, specialKey(tea.KeyEscape)) // the message
	play(t, m, specialKey(tea.KeyF1))
	if m.activeSessionIndex != 0 || last.calledFor || last.hasUnreadActivity {
		t.Fatalf("on tab %d, marked %v", m.activeSessionIndex, last.calledFor)
	}
}

func TestOneConnectionToWaitForAtATime(t *testing.T) {
	m := newTestModel(t)
	first, ctx := m.startConnectAttempt()
	_ = m.showConnectAttemptLoading(first, "Connecting")
	second, _ := m.startConnectAttempt()
	_ = m.showConnectAttemptLoading(second, "Connecting")
	if m.connectAttempts[first] != nil || ctx.Err() == nil || m.connectAttempts[second] == nil {
		t.Fatalf("attempts %v, first cancelled %v", m.connectAttempts, ctx.Err() != nil)
	}
	if want := []Screen{ScreenHome, ScreenLoading}; !slices.Equal(m.screenHistory, want) {
		t.Fatalf("screens %v, want %v", m.screenHistory, want)
	}
}

func TestAMessageWaitsForTheConnection(t *testing.T) {
	connecting := func(t *testing.T) (*Model, *ServerSession, uint64) {
		t.Helper()
		m, session, _ := droppingModel(t)
		id, _ := m.startConnectAttempt()
		_ = m.showConnectAttemptLoading(id, "Connecting")
		play(t, m, SessionMsg{SessionID: session.ID, Msg: serverMsgMsg{from: "alice", userID: 4, text: "hello there", time: "now"}})
		if m.CurrentScreen() != ScreenLoading || !toasted(m, "Message from alice") {
			t.Fatalf("on screen %v, toasts %q", m.CurrentScreen(), toastTexts(m))
		}
		return m, session, id
	}
	t.Run("cancelled", func(t *testing.T) {
		m, session, _ := connecting(t)
		play(t, m, specialKey(tea.KeyEscape))
		if !m.isShowingPrivateMessageModalForSession(session.ID) {
			t.Fatalf("on screen %v", m.CurrentScreen())
		}
	})
	t.Run("connected", func(t *testing.T) {
		m, session, id := connecting(t)
		joined := newTestSession("new")
		joined.hlClient, joined.connectionCtx = loggedInClient(m, newQuietConn()), t.Context()
		play(t, m, serverConnectionAttemptMsg{attemptID: id, session: joined})
		if m.activeSession() != joined || m.CurrentScreen() != ScreenServerUI || !session.calledFor {
			t.Fatalf("on screen %v, message marked %v", m.CurrentScreen(), session.calledFor)
		}
		play(t, m, specialKey(tea.KeyF2))
		if !m.isShowingPrivateMessageModalForSession(session.ID) {
			t.Fatalf("on screen %v", m.CurrentScreen())
		}
	})
}

func TestALoginInTheBackgroundKeepsWhatIsOpen(t *testing.T) {
	list := trackerListMsg{servers: []hotline.ServerRecord{{IP: netip.AddrFrom4([4]byte{10, 0, 0, 1}), Port: 5500}}}
	// login has a rejoin's only server log in, and accept the agreement.
	login := func(t *testing.T, m *Model) *ServerSession {
		t.Helper()
		id, _ := m.startConnectAttempt()
		m.connectAttempts[id].background = true
		session := newTestSession("rejoined")
		session.hlClient, session.connectionCtx = loggedInClient(m, newQuietConn()), t.Context()
		play(t, m, serverConnectionAttemptMsg{attemptID: id, session: session})
		play(t, m, SessionMsg{SessionID: session.ID, Msg: agreedMsg{}})
		if m.activeSession() != session {
			t.Fatal("the server isn't active")
		}
		return session
	}
	t.Run("a tracker list on its way", func(t *testing.T) {
		m := newTestModel(t)
		m.width, m.height = 100, 30
		id, _ := m.startConnectAttempt()
		_ = m.showConnectAttemptLoading(id, "Connecting to tracker...")
		login(t, m)
		if m.CurrentScreen() != ScreenLoading {
			t.Fatalf("on screen %v", m.CurrentScreen())
		}
		play(t, m, trackerFetchResultMsg{attemptID: id, msg: list})
		if m.CurrentScreen() != ScreenTracker {
			t.Fatalf("the list was lost, on screen %v", m.CurrentScreen())
		}
		play(t, m, specialKey(tea.KeyEscape))
		if m.CurrentScreen() != ScreenServerUI {
			t.Fatalf("esc went to %v", m.CurrentScreen())
		}
	})
	t.Run("a form", func(t *testing.T) {
		m := newTestModel(t)
		m.width, m.height = 100, 30
		_ = m.handleHomeJoinServerMsg()
		typeText(t, m, "mine")
		login(t, m)
		if m.CurrentScreen() != ScreenJoinServer || !strings.Contains(screenText(m), "mine") {
			t.Fatalf("the form was covered, on screen %v", m.CurrentScreen())
		}
	})
	t.Run("the home screen", func(t *testing.T) {
		m := newTestModel(t)
		login(t, m)
		if m.CurrentScreen() != ScreenServerUI {
			t.Fatalf("on screen %v", m.CurrentScreen())
		}
	})
	t.Run("a list nobody waits for", func(t *testing.T) {
		m := newTestModel(t)
		_ = m.handleHomeJoinServerMsg()
		play(t, m, list)
		if m.CurrentScreen() != ScreenJoinServer {
			t.Fatalf("on screen %v", m.CurrentScreen())
		}
	})
}

func TestAFormWithChangesIsNotReplaced(t *testing.T) {
	open := func(t *testing.T, typed string) *Model {
		m := newTestModel(t)
		m.width, m.height = 100, 30
		m.prefs.Bookmarks = []Bookmark{{Name: "Spot", Addr: "spot:5500"}}
		_ = m.handleHomeJoinServerMsg()
		if typed != "" {
			typeText(t, m, typed)
		}
		play(t, m, ctrlKey('k'))
		play(t, m, keyPress("b"))
		if m.CurrentScreen() != ScreenBookmarks {
			t.Fatalf("on screen %v", m.CurrentScreen())
		}
		return m
	}
	for name, keys := range map[string][]tea.Msg{
		"join":   {ctrlKey('k'), keyPress("j")},
		"open":   {keyPress("o")},
		"edit":   {keyPress("e")},
		"create": {keyPress("n")},
	} {
		t.Run(name, func(t *testing.T) {
			m := open(t, "typed")
			for _, key := range keys {
				play(t, m, key)
			}
			if m.CurrentScreen() != ScreenJoinServer || !strings.Contains(screenText(m), "typed") || !toasted(m, "Finish or close this form") {
				t.Fatalf("on screen %v, toasts %v:\n%s", m.CurrentScreen(), toastTexts(m), screenText(m))
			}
		})
	}
	t.Run("untouched", func(t *testing.T) {
		m := open(t, "")
		play(t, m, keyPress("o"))
		if m.CurrentScreen() != ScreenJoinServer || m.joinServerScreen.server != "spot:5500" {
			t.Fatalf("on screen %v with %q", m.CurrentScreen(), m.joinServerScreen.server)
		}
	})
	t.Run("settings", func(t *testing.T) {
		m := newTestModel(t)
		m.width, m.height = 100, 30
		_ = m.handleHomeSettingsMsg()
		form := m.settingsScreen
		m.handleHomeBookmarksMsg()
		_ = m.handleHomeSettingsMsg()
		if m.settingsScreen != form || m.CurrentScreen() != ScreenSettings {
			t.Fatal("the settings were opened afresh")
		}
	})
}

func TestTheDisconnectDialogNamesItsServer(t *testing.T) {
	m, session, _ := droppingModel(t)
	play(t, m, ServerDisconnectRequestedMsg{})
	if !strings.Contains(screenText(m), "Disconnect from Middle?") {
		t.Fatalf("the dialog doesn't name the server:\n%s", screenText(m))
	}
	play(t, m, modalButtonMessage(m, ModalTypeDisconnect, "Disconnect", session.ID))
	if m.getSessionByID(session.ID) != nil || len(m.sessions) != 2 || m.visibleScreen() != ScreenServerUI {
		t.Fatalf("%d servers left, on screen %v", len(m.sessions), m.visibleScreen())
	}
}

func TestATrackerListDoesNotCoverADialog(t *testing.T) {
	m, _, _ := droppingModel(t)
	id, _ := m.startConnectAttempt()
	_ = m.showConnectAttemptLoading(id, "Connecting to tracker...")
	play(t, m, errorMsg{text: "Bad news"})
	play(t, m, trackerFetchResultMsg{attemptID: id, msg: trackerListMsg{}})
	if m.CurrentScreen() != ScreenModal {
		t.Fatalf("on screen %v", m.CurrentScreen())
	}
	settleModal(m)
	play(t, m, specialKey(tea.KeyEscape))
	if m.CurrentScreen() != ScreenTracker {
		t.Fatalf("on screen %v, want the list", m.CurrentScreen())
	}
}

func TestAFailedConnectionLeavesNoSpinner(t *testing.T) {
	m, _, _ := droppingModel(t)
	id, _ := m.startConnectAttempt()
	_ = m.showConnectAttemptLoading(id, "Connecting to tracker...")
	play(t, m, errorMsg{text: "Bad news"})
	play(t, m, trackerFetchResultMsg{attemptID: id, msg: errorMsg{text: "no answer"}})
	for _, want := range []string{"Bad news", "no answer"} {
		if m.CurrentScreen() != ScreenModal || !strings.Contains(screenText(m), want) {
			t.Fatalf("on screen %v, want %q", m.CurrentScreen(), want)
		}
		settleModal(m)
		play(t, m, specialKey(tea.KeyEscape))
	}
	if m.visibleScreen() != ScreenServerUI {
		t.Fatalf("on screen %v, history %v", m.visibleScreen(), m.screenHistory)
	}
}

func TestASavedBookmarkFormClosesUnderTheMenu(t *testing.T) {
	m := newTestModel(t)
	m.width, m.height = 100, 30
	m.preferencesWriter = func(string, Settings) error { return nil }
	m.prefs.Bookmarks = []Bookmark{{Name: "Spot", Addr: "spot:5500"}}
	play(t, m, HomeBookmarksMsg{})
	play(t, m, keyPress("n"))
	typeText(t, m, "typed")
	_ = m.handleJoinServerBookmarkCreatedMsg(JoinServerBookmarkCreatedMsg{Name: "typed", Addr: "typed:5500"})
	play(t, m, ctrlKey('k'))
	finishPreferenceSaves(t, m)
	if m.CurrentScreen() != ScreenQuickMenu || len(m.prefs.Bookmarks) != 2 {
		t.Fatalf("on screen %v with %d bookmarks", m.CurrentScreen(), len(m.prefs.Bookmarks))
	}
	play(t, m, keyPress("b"))
	m.bookmarkScreen.list.Select(0)
	play(t, m, keyPress("e"))
	if m.CurrentScreen() != ScreenJoinServer || m.joinServerScreen.server != "spot:5500" {
		t.Fatalf("on screen %v with %q", m.CurrentScreen(), m.joinServerScreen.server)
	}
}
