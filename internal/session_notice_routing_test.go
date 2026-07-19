package internal

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jhalter/mobius/hotline"
)

func TestScopedSessionErrorQueuesOnOriginAndRejectsStaleActions(t *testing.T) {
	m, origin, other, sound, _ := newTwoSessionNotificationModel(t)
	_ = m.switchToSession(1)

	_, cmd := m.Update(SessionMsg{SessionID: origin.ID, Msg: errorMsg{text: "origin failed"}})
	if cmd != nil || len(origin.deferredModals) != 1 || !origin.hasUnreadActivity ||
		m.CurrentScreen() == ScreenModal || len(sound.eventSnapshot()) != 0 {
		t.Fatalf("background error routing: cmd=%v deferred=%v unread=%v screen=%v sound=%v",
			cmd != nil, origin.deferredModals, origin.hasUnreadActivity, m.CurrentScreen(), sound.eventSnapshot())
	}

	showOriginCmd := m.switchToSession(0)
	if showOriginCmd == nil || len(origin.deferredModals) != 0 ||
		!m.isShowingDeferredSessionModalForSession(origin.ID) || !strings.Contains(m.modalScreen.content, "origin failed") {
		t.Fatalf("origin notice presentation: cmd=%v deferred=%v modal=%#v", showOriginCmd != nil, origin.deferredModals, m.modalScreen)
	}
	originClose := modalAction(t, m, "Close")

	_ = m.switchToSession(1)
	_, _ = m.Update(SessionMsg{SessionID: other.ID, Msg: errorMsg{text: "other failed"}})
	if len(other.deferredModals) != 1 || !reflect.DeepEqual(sound.eventSnapshot(), []SoundEvent{SoundError}) {
		t.Fatalf("active queued error: deferred=%v sound=%v", other.deferredModals, sound.eventSnapshot())
	}
	_, nextCmd := m.Update(originClose)
	if nextCmd == nil || !m.isShowingDeferredSessionModalForSession(other.ID) || !strings.Contains(m.modalScreen.content, "other failed") {
		t.Fatalf("origin close did not reveal active notice: cmd=%v modal=%#v", nextCmd != nil, m.modalScreen)
	}

	_, staleCmd := m.Update(originClose)
	if staleCmd != nil || !m.isShowingDeferredSessionModalForSession(other.ID) || !strings.Contains(m.modalScreen.content, "other failed") {
		t.Fatalf("stale origin action changed other notice: cmd=%v modal=%#v", staleCmd != nil, m.modalScreen)
	}
}

func TestDismissedSessionNoticeRejectsReplayedActions(t *testing.T) {
	m, origin, _, _, _ := newTwoSessionNotificationModel(t)
	_, _ = m.Update(SessionMsg{SessionID: origin.ID, Msg: errorMsg{text: "one notice"}})
	closeAction := modalAction(t, m, "Close")
	cancelAction := modalCancelMessage(m, origin.ID)
	_, _ = m.Update(closeAction)
	if m.CurrentScreen() == ScreenModal {
		t.Fatalf("notice did not close: history=%v", m.screenHistory)
	}
	before := append([]Screen(nil), m.screenHistory...)

	_, closeCmd := m.Update(closeAction)
	_, cancelCmd := m.Update(cancelAction)
	if closeCmd != nil || cancelCmd != nil || !reflect.DeepEqual(m.screenHistory, before) {
		t.Fatalf("replayed notice action changed history: close=%v cancel=%v before=%v after=%v",
			closeCmd != nil, cancelCmd != nil, before, m.screenHistory)
	}
}

func TestSessionNoticeTokenRejectsSameOwnerAndTypeReplay(t *testing.T) {
	m, origin, _, _, _ := newTwoSessionNotificationModel(t)
	_, _ = m.Update(SessionMsg{SessionID: origin.ID, Msg: errorMsg{text: "first notice"}})
	firstClose := modalAction(t, m, "Close")
	_, _ = m.Update(SessionMsg{SessionID: origin.ID, Msg: errorMsg{text: "second notice"}})

	_, nextCmd := m.Update(firstClose)
	if nextCmd == nil || !m.isShowingDeferredSessionModalForSession(origin.ID) ||
		!strings.Contains(m.modalScreen.content, "second notice") {
		t.Fatalf("first close did not reveal second notice: cmd=%v modal=%#v", nextCmd != nil, m.modalScreen)
	}
	secondModal := m.modalScreen
	_, staleCmd := m.Update(firstClose)
	if staleCmd != nil || m.modalScreen != secondModal || !strings.Contains(m.modalScreen.content, "second notice") {
		t.Fatalf("same-owner replay changed second notice: cmd=%v modal=%#v", staleCmd != nil, m.modalScreen)
	}
}

func TestSessionNoticeActionCannotDismissUnboundGlobalModal(t *testing.T) {
	m, origin, _, _, _ := newTwoSessionNotificationModel(t)
	_, _ = m.Update(SessionMsg{SessionID: origin.ID, Msg: errorMsg{text: "session notice"}})
	sessionClose := modalAction(t, m, "Close")
	_, _ = m.Update(errorMsg{text: "global notice"})

	_, globalCmd := m.Update(sessionClose)
	if globalCmd == nil || m.modalScreen.sessionID != "" || !strings.Contains(m.modalScreen.content, "global notice") {
		t.Fatalf("session close did not reveal global notice: cmd=%v modal=%#v", globalCmd != nil, m.modalScreen)
	}
	globalModal := m.modalScreen
	_, staleCmd := m.Update(sessionClose)
	if staleCmd != nil || m.modalScreen != globalModal || !strings.Contains(m.modalScreen.content, "global notice") {
		t.Fatalf("bound stale action dismissed global modal: cmd=%v modal=%#v", staleCmd != nil, m.modalScreen)
	}
}

func TestScopedSessionErrorDoesNotAlterAnotherAgreement(t *testing.T) {
	m, origin, other, sound, _ := newTwoSessionNotificationModel(t)
	_ = m.switchToSession(1)
	_, _ = m.Update(SessionMsg{SessionID: other.ID, Msg: agreementMsg{text: "Other terms"}})
	agreement := m.modalScreen

	_, cmd := m.Update(SessionMsg{SessionID: origin.ID, Msg: errorMsg{text: "origin transaction failed"}})
	if cmd != nil || m.modalScreen != agreement || !m.isAgreementModalForSession(other.ID) ||
		m.modalScreen.errorText != "" || len(origin.deferredModals) != 1 || len(sound.eventSnapshot()) != 0 {
		t.Fatalf("background error altered agreement: cmd=%v modal=%#v deferred=%v sound=%v",
			cmd != nil, m.modalScreen, origin.deferredModals, sound.eventSnapshot())
	}
}

func TestDisconnectVisibleSessionNoticeAdvancesActiveNotice(t *testing.T) {
	m, origin, other, _, _ := newTwoSessionNotificationModel(t)
	_, _ = m.Update(SessionMsg{SessionID: origin.ID, Msg: errorMsg{text: "origin notice"}})
	if !m.isShowingDeferredSessionModalForSession(origin.ID) {
		t.Fatalf("origin notice = %#v", m.modalScreen)
	}

	_ = m.switchToSession(1)
	_, _ = m.Update(SessionMsg{SessionID: other.ID, Msg: errorMsg{text: "other notice"}})
	origin.clientDisconnecting = true
	_, cmd := m.Update(disconnectSessionMsg{sessionID: origin.ID})
	if cmd == nil || len(m.sessions) != 1 || m.sessions[0] != other ||
		!m.isShowingDeferredSessionModalForSession(other.ID) || !strings.Contains(m.modalScreen.content, "other notice") ||
		countScreen(m.screenHistory, ScreenModal) != 1 {
		t.Fatalf("disconnect notice handoff: cmd=%v sessions=%v modal=%#v history=%v", cmd != nil, m.sessions, m.modalScreen, m.screenHistory)
	}
}

func TestScopedUserListMutatesOnlyOrigin(t *testing.T) {
	m, origin, other, _, _ := newTwoSessionNotificationModel(t)
	origin.serverScreen = NewServerScreen(m)
	other.serverScreen = NewServerScreen(m)
	otherUsers := []hotline.User{{ID: [2]byte{0, 9}, Name: "Other"}}
	other.userList = append([]hotline.User(nil), otherUsers...)
	other.serverScreen.SetUserList(otherUsers)
	_ = m.switchToSession(1)

	want := []hotline.User{{ID: [2]byte{0, 7}, Name: "Origin"}}
	_, _ = m.Update(SessionMsg{SessionID: origin.ID, Msg: userListMsg{users: want}})
	if !reflect.DeepEqual(origin.userList, want) || !reflect.DeepEqual(origin.serverScreen.userList, want) ||
		!reflect.DeepEqual(other.userList, otherUsers) || !reflect.DeepEqual(other.serverScreen.userList, otherUsers) ||
		m.activeSession() != other {
		t.Fatalf("user list routing: origin=%v originScreen=%v other=%v otherScreen=%v active=%p",
			origin.userList, origin.serverScreen.userList, other.userList, other.serverScreen.userList, m.activeSession())
	}

	_, cmd := m.Update(SessionMsg{SessionID: "missing", Msg: userListMsg{users: nil}})
	if cmd != nil || !reflect.DeepEqual(origin.userList, want) || !reflect.DeepEqual(other.userList, otherUsers) {
		t.Fatalf("missing-session result mutated state: cmd=%v origin=%v other=%v", cmd != nil, origin.userList, other.userList)
	}
}
