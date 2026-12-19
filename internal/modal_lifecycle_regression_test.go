package internal

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/mobius/hotline"
)

func TestComposeCompletionAdvancesDeferredModal(t *testing.T) {
	tests := []struct {
		name      string
		complete  func(*Model) tea.Cmd
		deferNext func(*Model, *ServerSession)
		wantTitle string
	}{
		{
			name: "cancel reveals queued agreement",
			complete: func(m *Model) tea.Cmd {
				_, cmd := m.Update(ComposeMessageCancelledMsg{})
				return cmd
			},
			deferNext: func(m *Model, session *ServerSession) {
				_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: "Terms after compose"}})
			},
			wantTitle: "Server Agreement",
		},
		{
			name: "send reveals deferred error",
			complete: func(m *Model) tea.Cmd {
				_, cmd := m.Update(ComposeMessageSentMsg{TargetID: [2]byte{0, 7}, Text: "reply"})
				return cmd
			},
			deferNext: func(m *Model, _ *ServerSession) {
				_, _ = m.Update(errorMsg{text: "deferred compose error"})
			},
			wantTitle: "✖ Error",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := newTestModel(t)
			session := newTestSession("compose-modal")
			attachRecordingClient(m, session)
			session.serverScreen = NewServerScreen(m)
			m.sessions = []*ServerSession{session}
			m.activeSessionIndex = 0
			m.NavigateTo(ScreenServerUI)
			_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: serverMsgMsg{from: "Alice", userID: [2]byte{0, 7}, text: "reply to me", time: "now"}})
			test.deferNext(m, session)
			if countScreen(m.screenHistory, ScreenModal) != 1 {
				t.Fatalf("deferred setup history = %v", m.screenHistory)
			}

			reply := modalAction(t, m, "Reply")
			_, replyCmd := m.Update(reply)
			if replyCmd == nil || m.CurrentScreen() != ScreenComposeMessage || countScreen(m.screenHistory, ScreenModal) != 0 {
				t.Fatalf("reply transition: cmd=%v screen=%v history=%v", replyCmd != nil, m.CurrentScreen(), m.screenHistory)
			}
			cmd := test.complete(m)
			if cmd == nil || m.CurrentScreen() != ScreenModal || m.modalScreen.GetTitle() != test.wantTitle || countScreen(m.screenHistory, ScreenModal) != 1 {
				t.Fatalf("compose completion: cmd=%v title=%q screen=%v history=%v", cmd != nil, m.modalScreen.GetTitle(), m.CurrentScreen(), m.screenHistory)
			}
			if test.wantTitle == "✖ Error" && !strings.Contains(m.modalScreen.content, "deferred compose error") {
				t.Fatalf("deferred error payload = %q", m.modalScreen.content)
			}
		})
	}
}

func TestGlobalNoticesAndPrivateMessagesShareOneModalSlot(t *testing.T) {
	for _, order := range []string{"pm then global", "global then pm"} {
		for _, kind := range []string{"error", "file info"} {
			t.Run(order+"/"+kind, func(t *testing.T) {
				m := newTestModel(t)
				session := newTestSession("global-pm-slot")
				attachRecordingClient(m, session)
				session.serverScreen = NewServerScreen(m)
				m.sessions = []*ServerSession{session}
				m.activeSessionIndex = 0
				m.NavigateTo(ScreenServerUI)

				if order == "pm then global" {
					_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: serverMsgMsg{from: "Alice", text: "private payload", time: "now"}})
					pmModal := m.modalScreen
					wantTitle, wantPayload := dispatchGlobalNotice(t, m, kind)
					if m.modalScreen != pmModal || len(m.deferredModals) != 1 || countScreen(m.screenHistory, ScreenModal) != 1 {
						t.Fatalf("global overwrote PM: modal=%#v deferred=%v history=%v", m.modalScreen, m.deferredModals, m.screenHistory)
					}
					_, cmd := m.Update(modalAction(t, m, "Close"))
					if cmd == nil || m.modalScreen.GetTitle() != wantTitle || !strings.Contains(m.modalScreen.content, wantPayload) || len(m.deferredModals) != 0 || countScreen(m.screenHistory, ScreenModal) != 1 {
						t.Fatalf("deferred global payload: cmd=%v title=%q content=%q deferred=%v history=%v", cmd != nil, m.modalScreen.GetTitle(), m.modalScreen.content, m.deferredModals, m.screenHistory)
					}
					return
				}

				wantTitle, _ := dispatchGlobalNotice(t, m, kind)
				globalModal := m.modalScreen
				_, pmCmd := m.Update(SessionMsg{SessionID: session.ID, Msg: serverMsgMsg{from: "Alice", text: "private payload", time: "now"}})
				if pmCmd != nil || m.modalScreen != globalModal || len(session.privateMessages) != 1 || countScreen(m.screenHistory, ScreenModal) != 1 {
					t.Fatalf("PM overwrote %q: cmd=%v modal=%#v PMs=%v history=%v", wantTitle, pmCmd != nil, m.modalScreen, session.privateMessages, m.screenHistory)
				}
				_, cmd := m.Update(modalAction(t, m, "Close"))
				if cmd == nil || !m.isShowingPrivateMessageModalForSession(session.ID) || !strings.Contains(m.modalScreen.content, "private payload") || countScreen(m.screenHistory, ScreenModal) != 1 {
					t.Fatalf("global close did not reveal PM: cmd=%v modal=%#v history=%v", cmd != nil, m.modalScreen, m.screenHistory)
				}
			})
		}
	}
}

func TestDisconnectVisiblePrivateMessageOriginAdvancesModalSlot(t *testing.T) {
	t.Run("next agreement", func(t *testing.T) {
		m, origin, other := visibleOriginPMWithOtherSession(t)
		_, _ = m.Update(SessionMsg{SessionID: other.ID, Msg: agreementMsg{text: "Other terms"}})
		_ = m.switchToSession(1)
		origin.clientDisconnecting = true

		_, cmd := m.Update(disconnectSessionMsg{sessionID: origin.ID})
		if cmd == nil || len(m.sessions) != 1 || m.sessions[0] != other || !m.isAgreementModalForSession(other.ID) ||
			m.modalScreen.content != "Other terms" || countScreen(m.screenHistory, ScreenModal) != 1 {
			t.Fatalf("disconnect agreement advance: cmd=%v sessions=%v modal=%#v history=%v", cmd != nil, m.sessions, m.modalScreen, m.screenHistory)
		}
	})

	t.Run("active private message", func(t *testing.T) {
		m, origin, other := visibleOriginPMWithOtherSession(t)
		_ = m.switchToSession(1)
		_, _ = m.Update(SessionMsg{SessionID: other.ID, Msg: serverMsgMsg{from: "Bob", text: "other private", time: "now"}})
		if !m.isShowingPrivateMessageModalForSession(origin.ID) {
			t.Fatalf("background PM replaced origin before disconnect: %#v", m.modalScreen)
		}
		origin.clientDisconnecting = true

		_, cmd := m.Update(disconnectSessionMsg{sessionID: origin.ID})
		if cmd == nil || len(m.sessions) != 1 || m.sessions[0] != other || !m.isShowingPrivateMessageModalForSession(other.ID) ||
			!strings.Contains(m.modalScreen.content, "other private") || countScreen(m.screenHistory, ScreenModal) != 1 {
			t.Fatalf("disconnect PM advance: cmd=%v sessions=%v modal=%#v history=%v", cmd != nil, m.sessions, m.modalScreen, m.screenHistory)
		}
	})
}

func TestConnectionFailureUsesSharedModalLifecycle(t *testing.T) {
	t.Run("visible loading", func(t *testing.T) {
		m := newTestModel(t)
		m.PushScreen(ScreenLoading)

		_, cmd := m.Update(serverConnectionAttemptMsg{attemptID: startTestConnectAttempt(m), err: errors.New("normal dial failure")})
		if cmd == nil || m.CurrentScreen() != ScreenModal || m.modalScreen.GetTitle() != "Connection Error" ||
			!strings.Contains(m.modalScreen.content, "normal dial failure") || countScreen(m.screenHistory, ScreenLoading) != 0 ||
			countScreen(m.screenHistory, ScreenModal) != 1 || len(m.screenHistory) != 2 || m.PreviousScreen() != ScreenHome {
			t.Fatalf("connection error: cmd=%v modal=%#v history=%v", cmd != nil, m.modalScreen, m.screenHistory)
		}

		_, _ = m.Update(modalAction(t, m, "OK"))
		if m.CurrentScreen() != ScreenHome || countScreen(m.screenHistory, ScreenLoading) != 0 {
			t.Fatalf("connection error close returned to stale loading: screen=%v history=%v", m.CurrentScreen(), m.screenHistory)
		}
	})

	t.Run("private message over loading", func(t *testing.T) {
		m := newTestModel(t)
		session := newTestSession("connection-error-pm")
		session.serverScreen = NewServerScreen(m)
		m.sessions = []*ServerSession{session}
		m.activeSessionIndex = 0
		m.NavigateTo(ScreenServerUI)
		m.PushScreen(ScreenLoading)
		_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: serverMsgMsg{from: "Alice", text: "PM over loading", time: "now"}})
		pmModal := m.modalScreen

		_, failureCmd := m.Update(serverConnectionAttemptMsg{attemptID: startTestConnectAttempt(m), err: errors.New("deferred dial failure")})
		if failureCmd != nil || m.modalScreen != pmModal || len(m.deferredModals) != 1 ||
			countScreen(m.screenHistory, ScreenLoading) != 0 || countScreen(m.screenHistory, ScreenModal) != 1 ||
			len(m.screenHistory) != 2 || m.PreviousScreen() != ScreenServerUI {
			t.Fatalf("deferred connection failure: cmd=%v modal=%#v deferred=%v history=%v", failureCmd != nil, m.modalScreen, m.deferredModals, m.screenHistory)
		}

		_, revealCmd := m.Update(modalAction(t, m, "Close"))
		if revealCmd == nil || m.modalScreen.GetTitle() != "Connection Error" ||
			!strings.Contains(m.modalScreen.content, "deferred dial failure") || countScreen(m.screenHistory, ScreenModal) != 1 {
			t.Fatalf("PM close did not reveal connection error: cmd=%v modal=%#v history=%v", revealCmd != nil, m.modalScreen, m.screenHistory)
		}

		_, _ = m.Update(modalAction(t, m, "OK"))
		if m.CurrentScreen() != ScreenServerUI || countScreen(m.screenHistory, ScreenLoading) != 0 || countScreen(m.screenHistory, ScreenModal) != 0 {
			t.Fatalf("deferred connection error close: screen=%v history=%v", m.CurrentScreen(), m.screenHistory)
		}
	})

	t.Run("nil session over private message over loading", func(t *testing.T) {
		m := newTestModel(t)
		session := newTestSession("connection-invariant-pm")
		session.serverScreen = NewServerScreen(m)
		m.sessions = []*ServerSession{session}
		m.activeSessionIndex = 0
		m.NavigateTo(ScreenServerUI)
		m.PushScreen(ScreenLoading)
		_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: serverMsgMsg{from: "Alice", text: "PM over invariant loading", time: "now"}})
		pmModal := m.modalScreen

		_, invariantCmd := m.Update(serverConnectionAttemptMsg{attemptID: startTestConnectAttempt(m)})
		if invariantCmd != nil || m.modalScreen != pmModal || len(m.deferredModals) != 1 ||
			countScreen(m.screenHistory, ScreenLoading) != 0 || countScreen(m.screenHistory, ScreenModal) != 1 ||
			len(m.screenHistory) != 2 || m.PreviousScreen() != ScreenServerUI {
			t.Fatalf("deferred connection invariant: cmd=%v modal=%#v deferred=%v history=%v", invariantCmd != nil, m.modalScreen, m.deferredModals, m.screenHistory)
		}

		_, revealCmd := m.Update(modalAction(t, m, "Close"))
		if revealCmd == nil || m.modalScreen.GetTitle() != "Connection Error" ||
			m.modalScreen.content != "Connection completed without a session" || countScreen(m.screenHistory, ScreenModal) != 1 {
			t.Fatalf("PM close did not reveal connection invariant: cmd=%v modal=%#v history=%v", revealCmd != nil, m.modalScreen, m.screenHistory)
		}

		_, _ = m.Update(modalAction(t, m, "OK"))
		if m.CurrentScreen() != ScreenServerUI || countScreen(m.screenHistory, ScreenLoading) != 0 || countScreen(m.screenHistory, ScreenModal) != 0 {
			t.Fatalf("connection invariant close: screen=%v history=%v", m.CurrentScreen(), m.screenHistory)
		}
	})
}

func TestPrivateMessageDismissalYieldsToHigherPriorityModals(t *testing.T) {
	for _, dismissal := range []string{"close", "cancel"} {
		t.Run(dismissal, func(t *testing.T) {
			m := newTestModel(t)
			session := newTestSession("pm-priority-" + dismissal)
			session.serverScreen = NewServerScreen(m)
			m.sessions = []*ServerSession{session}
			m.activeSessionIndex = 0
			m.NavigateTo(ScreenServerUI)
			_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: serverMsgMsg{from: "Alice", text: "older PM", time: "first"}})
			_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: serverMsgMsg{from: "Bob", text: "newer PM", time: "second"}})
			_, _ = m.Update(errorMsg{text: "queued global notice"})
			_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: "queued agreement"}})

			var dismissCmd tea.Cmd
			if dismissal == "close" {
				_, dismissCmd = m.Update(modalAction(t, m, "Close"))
			} else {
				_, dismissCmd = m.Update(modalCancelMessage(m, session.ID))
			}
			if dismissCmd == nil || len(session.privateMessages) != 1 || !m.isAgreementModalForSession(session.ID) ||
				m.modalScreen.content != "queued agreement" || countScreen(m.screenHistory, ScreenModal) != 1 {
				t.Fatalf("PM did not yield to agreement: cmd=%v PMs=%v modal=%#v history=%v", dismissCmd != nil, session.privateMessages, m.modalScreen, m.screenHistory)
			}

			_, globalCmd := m.Update(SessionMsg{SessionID: session.ID, Msg: agreedMsg{}})
			if globalCmd == nil || m.modalScreen.GetTitle() != "✖ Error" || !strings.Contains(m.modalScreen.content, "queued global notice") ||
				len(session.privateMessages) != 1 || countScreen(m.screenHistory, ScreenModal) != 1 {
				t.Fatalf("agreement did not yield to global: cmd=%v PMs=%v modal=%#v history=%v", globalCmd != nil, session.privateMessages, m.modalScreen, m.screenHistory)
			}

			_, pmCmd := m.Update(modalAction(t, m, "Close"))
			if pmCmd == nil || !m.isShowingPrivateMessageModalForSession(session.ID) || !strings.Contains(m.modalScreen.content, "older PM") ||
				len(session.privateMessages) != 1 || countScreen(m.screenHistory, ScreenModal) != 1 {
				t.Fatalf("global did not yield to remaining PM: cmd=%v PMs=%v modal=%#v history=%v", pmCmd != nil, session.privateMessages, m.modalScreen, m.screenHistory)
			}
		})
	}
}

func dispatchGlobalNotice(t *testing.T, m *Model, kind string) (string, string) {
	t.Helper()
	switch kind {
	case "error":
		_, _ = m.Update(errorMsg{text: "error payload"})
		return "✖ Error", "error payload"
	case "file info":
		_, _ = m.Update(fileInfoMsg{
			fileName:    "payload.txt",
			comment:     "file payload",
			createDate:  hotline.NewTime(time.Unix(0, 0)),
			modifyDate:  hotline.NewTime(time.Unix(0, 0)),
			hasFileSize: true,
			fileSize:    123,
		})
		return "File Information", "file payload"
	default:
		t.Fatalf("unknown global notice %q", kind)
		return "", ""
	}
}

func visibleOriginPMWithOtherSession(t *testing.T) (*Model, *ServerSession, *ServerSession) {
	t.Helper()
	m := newTestModel(t)
	origin := newTestSession("disconnect-pm-origin")
	other := newTestSession("disconnect-pm-other")
	origin.serverScreen = NewServerScreen(m)
	other.serverScreen = NewServerScreen(m)
	m.sessions = []*ServerSession{origin, other}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	_, _ = m.Update(SessionMsg{SessionID: origin.ID, Msg: serverMsgMsg{from: "Alice", text: "origin private", time: "now"}})
	return m, origin, other
}

func TestModalButtonCommandNamesTheModalAsClicked(t *testing.T) {
	m := newTestModel(t)
	modal := NewModalScreen(ModalTypeAgreement, "Server Agreement", "Terms", []string{"Disagree", "Agree"}, m)
	modal.bindAgreement("first", 7)
	clickedToken := modal.modalToken

	cmd := modal.buttonClicked("Agree")
	// The modal is rebound before the command runs.
	modal.bindAgreement("second", 8)
	modal.modalToken++

	msg, ok := cmd().(ModalButtonClickedMsg)
	if !ok || msg.SessionID != "first" || msg.AgreementToken != 7 || msg.ModalToken != clickedToken {
		t.Fatalf("button message = %#v, want the modal as it was when clicked", msg)
	}
}
