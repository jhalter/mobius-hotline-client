package internal

import (
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/go-hotline"
)

func TestMaterialChatSendFailureRestoresOriginatingScreenInput(t *testing.T) {
	m := newTestModel(t)
	origin := newTestSession("chat-send-origin")
	attachRecordingClient(m, origin)
	origin.hlClient = loggedInClient(m, failingTransactionConn{})
	origin.serverScreen = NewServerScreen(m)
	other := newTestSession("chat-send-other")
	otherConn := attachRecordingClient(m, other)
	other.serverScreen = NewServerScreen(m)
	m.sessions = []*ServerSession{origin, other}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	origin.serverScreen.chatInput.SetValue("keep this draft")

	beforeHistory := append([]Screen(nil), m.screenHistory...)
	beforeMessages := append([]string(nil), origin.serverScreen.publicRoom().messages...)
	_, actionCmd := m.Update(keyPress("enter"))
	if actionCmd == nil || origin.serverScreen.chatInput.Value() != "" {
		t.Fatalf("enter returned cmd=%v with input %q", actionCmd != nil, origin.serverScreen.chatInput.Value())
	}
	_, resultCmd := m.Update(actionCmd())
	if resultCmd == nil {
		t.Fatal("failed chat send returned no scoped result command")
	}
	m.switchToSession(1)
	result, ok := runOutboxAs[tea.Msg](t, m, origin, resultCmd).(SessionMsg)
	if !ok || result.SessionID != origin.ID {
		t.Fatalf("failed chat send returned %#v", result)
	}
	_, followupCmd := m.Update(result)
	if followupCmd != nil {
		t.Fatal("chat failure reducer returned a command")
	}
	if !reflect.DeepEqual(m.screenHistory, beforeHistory) {
		t.Fatalf("failed chat send changed history from %v to %v", beforeHistory, m.screenHistory)
	}
	if !reflect.DeepEqual(origin.serverScreen.publicRoom().messages, beforeMessages) {
		t.Fatalf("failed chat send changed local chat from %v to %v", beforeMessages, origin.serverScreen.publicRoom().messages)
	}
	if origin.serverScreen.chatInput.Value() != "keep this draft" || !strings.Contains(origin.serverScreen.chatError, "write failed") ||
		!strings.Contains(ansi.Strip(origin.serverScreen.View().Content), "write failed") {
		t.Fatalf("origin input/error = %q / %q", origin.serverScreen.chatInput.Value(), origin.serverScreen.chatError)
	}
	if other.serverScreen.chatInput.Value() != "" || other.serverScreen.chatError != "" || otherConn.buffer.Len() != 0 {
		t.Fatalf("other session received chat failure state: input=%q error=%q bytes=%d", other.serverScreen.chatInput.Value(), other.serverScreen.chatError, otherConn.buffer.Len())
	}
}

func TestMaterialChatSendSuccessPreservesTransactionAndState(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("chat-send-success")
	conn := attachRecordingClient(m, session)
	session.serverScreen = NewServerScreen(m)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)

	_, cmd := m.Update(ServerSendChatMsg{Text: "hello"})
	if results := runOutbox(t, m, session, cmd); len(results) != 0 {
		t.Fatalf("successful chat send produced results %#v", results)
	}
	transactions := conn.transactions(t)
	if len(transactions) != 1 || transactions[0].Type != hotline.TranChatSend || string(transactions[0].Field(hotline.FieldData).Data) != "hello" {
		t.Fatalf("chat transactions = %#v", transactions)
	}
	if len(session.serverScreen.publicRoom().messages) != 0 || m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("successful chat send changed local state: messages=%v screen=%v", session.serverScreen.publicRoom().messages, m.CurrentScreen())
	}
}

func TestMaterialAgreementFailureStaysRetryableAcrossSessionSwitch(t *testing.T) {
	m := newTestModel(t)
	origin := newTestSession("agreement-send-origin")
	attachRecordingClient(m, origin)
	origin.hlClient = loggedInClient(m, failingTransactionConn{})
	other := newTestSession("agreement-send-other")
	otherConn := attachRecordingClient(m, other)
	m.sessions = []*ServerSession{origin, other}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	_, initCmd := m.Update(SessionMsg{SessionID: origin.ID, Msg: agreementMsg{text: "Terms stay visible"}})
	if initCmd == nil || m.modalScreen == nil || m.modalScreen.sessionID != origin.ID {
		t.Fatalf("scoped agreement modal = %#v, cmd=%v", m.modalScreen, initCmd != nil)
	}

	beforeModal := m.modalScreen
	beforeHistory := append([]Screen(nil), m.screenHistory...)
	button, ok := beforeModal.handleFormComplete()().(ModalButtonClickedMsg)
	if !ok || button.SessionID != origin.ID {
		t.Fatalf("agreement button = %#v", button)
	}
	button.ButtonClicked = "Agree"
	m.switchToSession(1)
	_, cmd := m.Update(button)
	if cmd == nil {
		t.Fatal("failed agreement send returned no command")
	}
	result, ok := runOutboxAs[tea.Msg](t, m, origin, cmd).(SessionMsg)
	if !ok || result.SessionID != origin.ID {
		t.Fatalf("failed agreement send returned %#v", result)
	}
	_, errorCmd := m.Update(result)
	if errorCmd == nil {
		t.Fatal("agreement failure did not reinitialize its modal form")
	}
	if m.modalScreen != beforeModal || !reflect.DeepEqual(m.screenHistory, beforeHistory) || m.CurrentScreen() != ScreenModal {
		t.Fatalf("failed agreement send changed modal state: history=%v modal=%p", m.screenHistory, m.modalScreen)
	}
	if !strings.Contains(m.modalScreen.errorText, "write failed") || !strings.Contains(ansi.Strip(m.modalScreen.View().Content), "Terms stay visible") ||
		!strings.Contains(ansi.Strip(m.modalScreen.View().Content), "write failed") {
		t.Fatalf("agreement failure view = %q", m.modalScreen.View().Content)
	}
	if len(m.sessions) != 2 || m.activeSession() != other || origin.clientDisconnecting || otherConn.buffer.Len() != 0 {
		t.Fatalf("failed agreement send changed sessions: count=%d active=%p origin disconnecting=%v other bytes=%d", len(m.sessions), m.activeSession(), origin.clientDisconnecting, otherConn.buffer.Len())
	}

	originConn := attachRecordingClient(m, origin)
	_, retryCmd := m.Update(modalButtonMessage(m, ModalTypeAgreement, "Agree", origin.ID))
	if retryCmd == nil {
		t.Fatal("agreement retry returned no command")
	}
	retryResult, ok := runOutboxAs[tea.Msg](t, m, origin, retryCmd).(SessionMsg)
	if !ok || retryResult.SessionID != origin.ID {
		t.Fatalf("agreement retry result = %#v", retryResult)
	}
	_, _ = m.Update(retryResult)
	transactions := originConn.transactions(t)
	if len(transactions) != 1 || transactions[0].Type != hotline.TranAgreed || otherConn.buffer.Len() != 0 {
		t.Fatalf("retry transactions origin=%#v other bytes=%d", transactions, otherConn.buffer.Len())
	}

	_, _ = m.Update(SessionMsg{SessionID: origin.ID, Msg: agreedMsg{}})
	if m.CurrentScreen() != ScreenServerUI || origin.CurrentScreen() != ScreenServerUI || m.activeSession() != other {
		t.Fatalf("background agreement completion: root=%v origin=%v active=%p", m.CurrentScreen(), origin.CurrentScreen(), m.activeSession())
	}
}

func TestMaterialAgreementFailureCanDeclineOriginatingSession(t *testing.T) {
	m := newTestModel(t)
	origin := newTestSession("agreement-decline-origin")
	attachRecordingClient(m, origin)
	origin.hlClient = loggedInClient(m, failingTransactionConn{})
	other := newTestSession("agreement-decline-other")
	attachRecordingClient(m, other)
	m.sessions = []*ServerSession{origin, other}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	_, _ = m.Update(SessionMsg{SessionID: origin.ID, Msg: agreementMsg{text: "Declinable terms"}})
	m.switchToSession(1)

	_, sendCmd := m.Update(modalButtonMessage(m, ModalTypeAgreement, "Agree", origin.ID))
	_, _ = m.Update(runOutboxAs[tea.Msg](t, m, origin, sendCmd))
	if m.modalScreen == nil || !strings.Contains(m.modalScreen.errorText, "write failed") {
		t.Fatal("agreement failure was not retained before decline")
	}
	_, declineCmd := m.Update(modalButtonMessage(m, ModalTypeAgreement, "Disagree", origin.ID))
	if len(runCommands(t, declineCmd)) != 0 || len(m.sessions) != 1 || m.sessions[0] != other || m.activeSession() != other || m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("decline result: cmd=%v sessions=%v active=%p screen=%v", declineCmd != nil, m.sessions, m.activeSession(), m.CurrentScreen())
	}
}

func TestMaterialAgreementSendSuccessPreservesTransactionAndNavigation(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("agreement-send-success")
	conn := attachRecordingClient(m, session)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: agreementMsg{text: "Terms"}})

	_, cmd := m.Update(modalButtonMessage(m, ModalTypeAgreement, "Agree", session.ID))
	if cmd == nil {
		t.Fatal("successful agreement send returned no command")
	}
	result, ok := cmd().(SessionMsg)
	if !ok || result.SessionID != session.ID {
		t.Fatalf("successful agreement command returned %#v", result)
	}
	_, _ = m.Update(result)
	transactions := conn.transactions(t)
	if len(transactions) != 1 || transactions[0].Type != hotline.TranAgreed || string(transactions[0].Field(hotline.FieldUserName).Data) != m.prefs.Username {
		t.Fatalf("agreement transactions = %#v", transactions)
	}
	if m.CurrentScreen() != ScreenModal || m.modalScreen == nil || len(m.sessions) != 1 {
		t.Fatalf("agreement send advanced before server response: screen=%v modal=%p sessions=%d", m.CurrentScreen(), m.modalScreen, len(m.sessions))
	}

	_, responseCmd := m.Update(SessionMsg{SessionID: session.ID, Msg: agreedMsg{}})
	if responseCmd != nil || m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("agreement response returned cmd=%v or navigated to %v", responseCmd != nil, m.CurrentScreen())
	}
}
