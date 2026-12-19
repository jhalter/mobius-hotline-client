package internal

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestConcurrentAgreementArrivalNeverReplacesVisibleAgreement(t *testing.T) {
	m := newTestModel(t)
	sessionA := newTestSession("arrival-a")
	sessionB := newTestSession("arrival-b")
	attachRecordingClient(m, sessionA)
	attachRecordingClient(m, sessionB)
	m.sessions = []*ServerSession{sessionA, sessionB}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)

	_, firstCmd := m.Update(SessionMsg{SessionID: sessionB.ID, Msg: agreementMsg{text: "First arrival from B"}})
	firstModal := m.modalScreen
	_, secondCmd := m.Update(SessionMsg{SessionID: sessionA.ID, Msg: agreementMsg{text: "Second arrival from A"}})
	if firstCmd == nil || secondCmd != nil || m.modalScreen != firstModal || !m.isAgreementModalForSession(sessionB.ID) ||
		m.modalScreen.content != "First arrival from B" || !sessionA.hasPendingAgreement || !sessionB.hasPendingAgreement ||
		countScreen(m.screenHistory, ScreenModal) != 1 {
		t.Fatalf("later agreement replaced visible arrival: first=%v second=%v modal=%#v history=%v", firstCmd != nil, secondCmd != nil, m.modalScreen, m.screenHistory)
	}
}

func TestAgreementQueuePreservesArrivalOrderAndDeduplicatesSessions(t *testing.T) {
	m := newTestModel(t)
	sessionA := newTestSession("fifo-a")
	sessionB := newTestSession("fifo-b")
	sessionC := newTestSession("fifo-c")
	for _, session := range []*ServerSession{sessionA, sessionB, sessionC} {
		attachRecordingClient(m, session)
	}
	m.sessions = []*ServerSession{sessionA, sessionB, sessionC}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)

	_, _ = m.Update(SessionMsg{SessionID: sessionB.ID, Msg: agreementMsg{text: "Terms B"}})
	_, _ = m.Update(SessionMsg{SessionID: sessionC.ID, Msg: agreementMsg{text: "Terms C"}})
	_, duplicateCmd := m.Update(SessionMsg{SessionID: sessionC.ID, Msg: agreementMsg{text: "Duplicate C"}})
	_, _ = m.Update(SessionMsg{SessionID: sessionA.ID, Msg: agreementMsg{text: "Terms A"}})
	if duplicateCmd != nil || len(m.agreementQueue) != 3 || !m.isAgreementModalForSession(sessionB.ID) {
		t.Fatalf("initial FIFO = %v, duplicate cmd=%v, modal=%#v", m.agreementQueue, duplicateCmd != nil, m.modalScreen)
	}

	_, cmd := m.Update(SessionMsg{SessionID: sessionB.ID, Msg: agreedMsg{}})
	if cmd == nil || !m.isAgreementModalForSession(sessionC.ID) || m.modalScreen.content != "Terms C" || len(m.agreementQueue) != 2 {
		t.Fatalf("B did not advance to original C: cmd=%v queue=%v modal=%#v", cmd != nil, m.agreementQueue, m.modalScreen)
	}
	_, cmd = m.Update(SessionMsg{SessionID: sessionC.ID, Msg: agreedMsg{}})
	if cmd == nil || !m.isAgreementModalForSession(sessionA.ID) || m.modalScreen.content != "Terms A" || len(m.agreementQueue) != 1 {
		t.Fatalf("C did not advance to A: cmd=%v queue=%v modal=%#v", cmd != nil, m.agreementQueue, m.modalScreen)
	}
	_, cmd = m.Update(SessionMsg{SessionID: sessionA.ID, Msg: agreedMsg{}})
	if cmd != nil || len(m.agreementQueue) != 0 || m.CurrentScreen() == ScreenModal || countScreen(m.screenHistory, ScreenModal) != 0 {
		t.Fatalf("A did not finish FIFO: cmd=%v queue=%v screen=%v history=%v", cmd != nil, m.agreementQueue, m.CurrentScreen(), m.screenHistory)
	}
}

func TestStaleAgreementActionsCannotAffectAdvancedModal(t *testing.T) {
	m, sessionA, sessionB := newQueuedAgreementModel(t)
	staleAgree := agreementAction(t, m, "Agree")
	staleDisagree := staleAgree
	staleDisagree.ButtonClicked = "Disagree"

	_, _ = m.Update(SessionMsg{SessionID: sessionA.ID, Msg: agreedMsg{}})
	if !m.isAgreementModalForSession(sessionB.ID) {
		t.Fatalf("queue did not advance to B: %#v", m.modalScreen)
	}
	_, agreeCmd := m.Update(staleAgree)
	_, disagreeCmd := m.Update(staleDisagree)
	connA := sessionA.hlClient.Connection.(*recordingConn)
	if agreeCmd != nil || disagreeCmd != nil || len(connA.transactions(t)) != 0 || len(m.sessions) != 2 ||
		sessionA.clientDisconnecting || !m.isAgreementModalForSession(sessionB.ID) || countScreen(m.screenHistory, ScreenModal) != 1 {
		t.Fatalf("stale A action affected B: agree=%v disagree=%v sessions=%v modal=%#v", agreeCmd != nil, disagreeCmd != nil, m.sessions, m.modalScreen)
	}
}

func TestAgreementGenerationRejectsSameSessionStaleActionsAndResults(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("same-session-generation")
	conn := attachRecordingClient(m, session)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)

	_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: "First terms"}})
	staleAgree := agreementAction(t, m, "Agree")
	staleDisagree := staleAgree
	staleDisagree.ButtonClicked = "Disagree"
	oldToken := staleAgree.AgreementToken
	_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: agreedMsg{}})
	_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: "Later terms"}})
	if oldToken == 0 || m.modalScreen.agreementToken == oldToken {
		t.Fatalf("agreement token did not advance: old=%d current=%d", oldToken, m.modalScreen.agreementToken)
	}

	_, agreeCmd := m.Update(staleAgree)
	_, disagreeCmd := m.Update(staleDisagree)
	currentAgree := agreementAction(t, m, "Agree")
	_, currentCmd := m.Update(currentAgree)
	_, resultCmd := m.Update(SessionMsg{SessionID: session.ID, Msg: agreementSendResultMsg{token: oldToken, err: errors.New("old failure")}})
	if agreeCmd != nil || disagreeCmd != nil || currentCmd == nil || resultCmd != nil || len(conn.transactions(t)) != 0 || len(m.sessions) != 1 ||
		session.clientDisconnecting || !session.hasPendingAgreement || !m.isAgreementModalForSession(session.ID) ||
		!session.agreementSubmitting || m.modalScreen.content != "Later terms" || m.modalScreen.errorText != "" {
		t.Fatalf("stale generation changed later agreement: agree=%v disagree=%v current=%v result=%v session=%#v modal=%#v", agreeCmd != nil, disagreeCmd != nil, currentCmd != nil, resultCmd != nil, session, m.modalScreen)
	}
}

func TestAgreementAgreeSubmissionIsSingleFlightAndRetryable(t *testing.T) {
	t.Run("duplicate action sends once", func(t *testing.T) {
		m := newTestModel(t)
		session := newTestSession("single-flight")
		conn := attachRecordingClient(m, session)
		m.sessions = []*ServerSession{session}
		m.activeSessionIndex = 0
		m.NavigateTo(ScreenServerUI)
		_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: "Terms"}})
		action := agreementAction(t, m, "Agree")

		_, firstCmd := m.Update(action)
		_, duplicateCmd := m.Update(action)
		if firstCmd == nil || duplicateCmd != nil || !session.agreementSubmitting {
			t.Fatalf("duplicate submission: first=%v duplicate=%v submitting=%v", firstCmd != nil, duplicateCmd != nil, session.agreementSubmitting)
		}
		form := m.modalScreen.form
		_, noticeCmd := m.Update(errorMsg{text: "unrelated background error"})
		_, afterNoticeCmd := m.Update(action)
		if noticeCmd != nil || afterNoticeCmd != nil || m.modalScreen.form != form || !session.agreementSubmitting ||
			!strings.Contains(m.modalScreen.errorText, "unrelated background error") {
			t.Fatalf("background error changed in-flight agreement: notice=%v agree=%v submitting=%v", noticeCmd != nil, afterNoticeCmd != nil, session.agreementSubmitting)
		}
		result := runOutboxAs[tea.Msg](t, m, session, firstCmd)
		_, _ = m.Update(result)
		_, afterSuccessCmd := m.Update(action)
		if afterSuccessCmd != nil || !session.agreementSubmitting || len(conn.transactions(t)) != 1 {
			t.Fatalf("successful send unlocked early: cmd=%v submitting=%v transactions=%d", afterSuccessCmd != nil, session.agreementSubmitting, len(conn.transactions(t)))
		}
	})

	t.Run("matching failure unlocks retry", func(t *testing.T) {
		m := newTestModel(t)
		session := newTestSession("single-flight-retry")
		attachRecordingClient(m, session)
		session.hlClient.Connection = failingTransactionConn{}
		m.sessions = []*ServerSession{session}
		m.activeSessionIndex = 0
		m.NavigateTo(ScreenServerUI)
		_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: "Terms"}})
		action := agreementAction(t, m, "Agree")

		_, firstCmd := m.Update(action)
		_, duplicateCmd := m.Update(action)
		if firstCmd == nil || duplicateCmd != nil {
			t.Fatalf("initial failure submission: first=%v duplicate=%v", firstCmd != nil, duplicateCmd != nil)
		}
		_, errorCmd := m.Update(runOutboxAs[tea.Msg](t, m, session, firstCmd))
		if errorCmd == nil || session.agreementSubmitting || !strings.Contains(m.modalScreen.errorText, "write failed") {
			t.Fatalf("failure did not unlock retry: cmd=%v submitting=%v error=%q", errorCmd != nil, session.agreementSubmitting, m.modalScreen.errorText)
		}

		retryConn := attachRecordingClient(m, session)
		_, retryCmd := m.Update(action)
		if retryCmd == nil || !session.agreementSubmitting {
			t.Fatalf("retry was not accepted: cmd=%v submitting=%v", retryCmd != nil, session.agreementSubmitting)
		}
		_, _ = m.Update(runOutboxAs[tea.Msg](t, m, session, retryCmd))
		if len(retryConn.transactions(t)) != 1 || !session.agreementSubmitting {
			t.Fatalf("retry transactions=%d submitting=%v", len(retryConn.transactions(t)), session.agreementSubmitting)
		}
	})
}

func TestErrorWhileAgreementVisibleStaysInlineAndActionable(t *testing.T) {
	t.Run("retry", func(t *testing.T) {
		m, sessionA, _ := newQueuedAgreementModel(t)
		modal := m.modalScreen

		_, errorCmd := m.Update(errorMsg{text: "agreement rejected"})
		if errorCmd != nil || m.modalScreen != modal || !m.isAgreementModalForSession(sessionA.ID) ||
			!strings.Contains(m.modalScreen.errorText, "agreement rejected") || countScreen(m.screenHistory, ScreenModal) != 1 {
			t.Fatalf("error replaced agreement: cmd=%v modal=%#v history=%v", errorCmd != nil, m.modalScreen, m.screenHistory)
		}
		_, cancelCmd := m.Update(modalCancelMessage(m, m.modalScreen.sessionID))
		if cancelCmd != nil || m.modalScreen != modal || countScreen(m.screenHistory, ScreenModal) != 1 {
			t.Fatalf("escape closed inline error agreement: cmd=%v modal=%#v history=%v", cancelCmd != nil, m.modalScreen, m.screenHistory)
		}

		retry := agreementAction(t, m, "Agree")
		_, retryCmd := m.Update(retry)
		if retryCmd == nil || m.modalScreen != modal || m.modalScreen.errorText != "" || countScreen(m.screenHistory, ScreenModal) != 1 {
			t.Fatalf("inline agreement not retryable: cmd=%v error=%q history=%v", retryCmd != nil, m.modalScreen.errorText, m.screenHistory)
		}
	})

	t.Run("decline closes errored agreement and advances", func(t *testing.T) {
		m, sessionA, sessionB := newQueuedAgreementModel(t)
		_, _ = m.Update(errorMsg{text: "agreement rejected"})

		decline := agreementAction(t, m, "Disagree")
		_, cmd := m.Update(decline)
		if cmd == nil || len(m.sessions) != 1 || m.sessions[0] != sessionB || !sessionA.clientDisconnecting ||
			!m.isAgreementModalForSession(sessionB.ID) || m.modalScreen.errorText != "" || countScreen(m.screenHistory, ScreenModal) != 1 {
			t.Fatalf("decline did not close/advance inline error: cmd=%v sessions=%v modal=%#v history=%v", cmd != nil, m.sessions, m.modalScreen, m.screenHistory)
		}
	})
}

func TestConcurrentAgreementsResolveInEitherResponseOrder(t *testing.T) {
	for _, order := range []struct {
		name  string
		first string
	}{
		{name: "visible then queued", first: "agreement-a"},
		{name: "queued then visible", first: "agreement-b"},
	} {
		t.Run(order.name, func(t *testing.T) {
			m, sessionA, sessionB := newQueuedAgreementModel(t)
			m.activeSessionIndex = 1

			first := sessionA
			second := sessionB
			if order.first == sessionB.ID {
				first, second = second, first
			}

			_, firstCmd := m.Update(SessionMsg{SessionID: first.ID, Msg: agreedMsg{}})
			if first == sessionA {
				if firstCmd == nil || !m.isAgreementModalForSession(sessionB.ID) || m.modalScreen.content != "Terms B" {
					t.Fatalf("A then B did not advance to B: cmd=%v modal=%#v", firstCmd != nil, m.modalScreen)
				}
			} else if firstCmd != nil || !m.isAgreementModalForSession(sessionA.ID) || m.modalScreen.content != "Terms A" {
				t.Fatalf("B then A disturbed unresolved A: cmd=%v modal=%#v", firstCmd != nil, m.modalScreen)
			}
			if first.hasPendingAgreement || !second.hasPendingAgreement || countScreen(m.screenHistory, ScreenModal) != 1 {
				t.Fatalf("after first response: A pending=%v B pending=%v history=%v", sessionA.hasPendingAgreement, sessionB.hasPendingAgreement, m.screenHistory)
			}

			_, secondCmd := m.Update(SessionMsg{SessionID: second.ID, Msg: agreedMsg{}})
			if secondCmd != nil || sessionA.hasPendingAgreement || sessionB.hasPendingAgreement || m.CurrentScreen() == ScreenModal || countScreen(m.screenHistory, ScreenModal) != 0 {
				t.Fatalf("after second response: cmd=%v A pending=%v B pending=%v screen=%v history=%v", secondCmd != nil, sessionA.hasPendingAgreement, sessionB.hasPendingAgreement, m.CurrentScreen(), m.screenHistory)
			}
		})
	}
}

func TestConcurrentAgreementFailureRetryAndDeclineAdvanceQueue(t *testing.T) {
	m, sessionA, sessionB := newQueuedAgreementModel(t)
	sessionA.hlClient.Connection = failingTransactionConn{}
	visibleModal := m.modalScreen

	_, sendCmd := m.Update(modalButtonMessage(m, ModalTypeAgreement, "Agree", sessionA.ID))
	if sendCmd == nil {
		t.Fatal("initial agreement send returned no command")
	}
	failedResult, ok := runOutboxAs[tea.Msg](t, m, sessionA, sendCmd).(SessionMsg)
	if !ok || failedResult.SessionID != sessionA.ID {
		t.Fatalf("failed result = %#v", failedResult)
	}
	_, errorCmd := m.Update(failedResult)
	if errorCmd == nil || m.modalScreen != visibleModal || !strings.Contains(m.modalScreen.errorText, "write failed") ||
		!sessionA.hasPendingAgreement || !sessionB.hasPendingAgreement || countScreen(m.screenHistory, ScreenModal) != 1 {
		t.Fatalf("failure changed queue/modal: error=%q A=%v B=%v history=%v", m.modalScreen.errorText, sessionA.hasPendingAgreement, sessionB.hasPendingAgreement, m.screenHistory)
	}

	retryConn := attachRecordingClient(m, sessionA)
	_, retryCmd := m.Update(modalButtonMessage(m, ModalTypeAgreement, "Agree", sessionA.ID))
	if retryCmd == nil {
		t.Fatal("agreement retry returned no command")
	}
	retryResult, ok := runOutboxAs[tea.Msg](t, m, sessionA, retryCmd).(SessionMsg)
	if !ok || retryResult.SessionID != sessionA.ID || retryResult.Msg.(agreementSendResultMsg).err != nil {
		t.Fatalf("retry result = %#v", retryResult)
	}
	_, _ = m.Update(retryResult)
	if len(retryConn.transactions(t)) != 1 || !m.isAgreementModalForSession(sessionA.ID) || countScreen(m.screenHistory, ScreenModal) != 1 {
		t.Fatalf("retry advanced agreement prematurely: modal=%#v history=%v", m.modalScreen, m.screenHistory)
	}

	_, advanceCmd := m.Update(modalButtonMessage(m, ModalTypeAgreement, "Disagree", sessionA.ID))
	if advanceCmd == nil || len(m.sessions) != 1 || m.sessions[0] != sessionB || !m.isAgreementModalForSession(sessionB.ID) ||
		m.modalScreen.content != "Terms B" || countScreen(m.screenHistory, ScreenModal) != 1 {
		t.Fatalf("decline did not advance singleton modal: cmd=%v sessions=%v modal=%#v history=%v", advanceCmd != nil, m.sessions, m.modalScreen, m.screenHistory)
	}

	_, finalCmd := m.Update(modalButtonMessage(m, ModalTypeAgreement, "Disagree", sessionB.ID))
	if len(runCommands(t, finalCmd)) != 0 || len(m.sessions) != 0 || m.CurrentScreen() != ScreenHome || countScreen(m.screenHistory, ScreenModal) != 0 {
		t.Fatalf("final decline: cmd=%v sessions=%v screen=%v history=%v", finalCmd != nil, m.sessions, m.CurrentScreen(), m.screenHistory)
	}
}

func TestDisconnectingVisibleAgreementOriginAdvancesImmediately(t *testing.T) {
	m, sessionA, sessionB := newQueuedAgreementModel(t)

	_, cmd := m.Update(disconnectSessionMsg{sessionID: sessionA.ID})
	if cmd == nil || len(m.sessions) != 1 || m.sessions[0] != sessionB || !m.isAgreementModalForSession(sessionB.ID) ||
		m.modalScreen.content != "Terms B" || len(m.agreementQueue) != 1 || m.agreementQueue[0] != sessionB.ID ||
		countScreen(m.screenHistory, ScreenModal) != 1 {
		t.Fatalf("disconnect did not advance singleton modal: cmd=%v sessions=%v modal=%#v history=%v", cmd != nil, m.sessions, m.modalScreen, m.screenHistory)
	}
}

func TestPendingAgreementWaitsForExistingModalToClose(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("agreement-after-notice")
	attachRecordingClient(m, session)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	m.modalScreen = NewModalScreen(ModalTypeGeneric, "Notice", "Read first", nil, m)
	m.PushScreen(ScreenModal)

	_, agreementCmd := m.Update(SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: "Terms"}})
	if agreementCmd != nil || m.modalScreen.modalType != ModalTypeGeneric || !session.hasPendingAgreement || countScreen(m.screenHistory, ScreenModal) != 1 {
		t.Fatalf("agreement replaced existing modal: cmd=%v modal=%#v history=%v", agreementCmd != nil, m.modalScreen, m.screenHistory)
	}

	_, closeCmd := m.Update(modalButtonMessage(m, ModalTypeGeneric, "OK", ""))
	if closeCmd == nil || !m.isAgreementModalForSession(session.ID) || countScreen(m.screenHistory, ScreenModal) != 1 {
		t.Fatalf("closing modal did not present agreement: cmd=%v modal=%#v history=%v", closeCmd != nil, m.modalScreen, m.screenHistory)
	}
}

func newQueuedAgreementModel(t *testing.T) (*Model, *ServerSession, *ServerSession) {
	t.Helper()
	m := newTestModel(t)
	sessionA := newTestSession("agreement-a")
	sessionB := newTestSession("agreement-b")
	attachRecordingClient(m, sessionA)
	attachRecordingClient(m, sessionB)
	m.sessions = []*ServerSession{sessionA, sessionB}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)

	_, firstCmd := m.Update(SessionMsg{SessionID: sessionA.ID, Msg: agreementMsg{text: "Terms A"}})
	if firstCmd == nil || !m.isAgreementModalForSession(sessionA.ID) {
		t.Fatalf("first agreement not visible: cmd=%v modal=%#v", firstCmd != nil, m.modalScreen)
	}
	firstModal := m.modalScreen
	_, secondCmd := m.Update(SessionMsg{SessionID: sessionB.ID, Msg: agreementMsg{text: "Terms B"}})
	if secondCmd != nil || m.modalScreen != firstModal || !m.isAgreementModalForSession(sessionA.ID) ||
		!sessionA.hasPendingAgreement || !sessionB.hasPendingAgreement || countScreen(m.screenHistory, ScreenModal) != 1 {
		t.Fatalf("second agreement overwrote first: cmd=%v modal=%#v history=%v", secondCmd != nil, m.modalScreen, m.screenHistory)
	}
	return m, sessionA, sessionB
}

func agreementAction(t *testing.T, m *Model, button string) ModalButtonClickedMsg {
	t.Helper()
	if m.modalScreen == nil {
		t.Fatal("agreement action requested without a modal")
	}
	msg, ok := m.modalScreen.handleFormComplete()().(ModalButtonClickedMsg)
	if !ok {
		t.Fatalf("agreement modal returned %T", msg)
	}
	msg.ButtonClicked = button
	return msg
}

func countScreen(history []Screen, target Screen) int {
	count := 0
	for _, screen := range history {
		if screen == target {
			count++
		}
	}
	return count
}
