package internal

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/jhalter/mobius/hotline"
)

func TestScopedChatCallbackSurvivesTabSwitch(t *testing.T) {
	m, origin, other, sound, bell := newTwoSessionNotificationModel(t)
	m.prefs.EnableBell = true
	collector := &messageCollector{}
	m.messageSink = collector.send
	tx := &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldData, []byte("Alice: background")),
	}}

	if _, err := m.makeSessionHandler(origin.ID, m.HandleClientChatMsg)(context.Background(), nil, tx); err != nil {
		t.Fatalf("chat callback: %v", err)
	}
	scoped := onlyMessage(t, collector.all()).(SessionMsg)
	_ = m.switchToSession(1)
	_, _ = m.Update(scoped)
	if len(origin.serverScreen.publicRoom().messages) != 1 || !strings.Contains(origin.serverScreen.publicRoom().messages[0], "background") ||
		len(other.serverScreen.publicRoom().messages) != 0 || !origin.hasUnreadActivity {
		t.Fatalf("background chat routing: origin=%v other=%v unread=%v", origin.serverScreen.publicRoom().messages, other.serverScreen.publicRoom().messages, origin.hasUnreadActivity)
	}
	if len(sound.eventSnapshot()) != 0 || bell.calls() != 0 {
		t.Fatalf("background chat emitted sound=%v bell=%d", sound.eventSnapshot(), bell.calls())
	}

	_ = m.switchToSession(0)
	collector = &messageCollector{}
	m.messageSink = collector.send
	tx.Fields[0] = hotline.NewField(hotline.FieldData, []byte("Alice: foreground"))
	if _, err := m.makeSessionHandler(origin.ID, m.HandleClientChatMsg)(context.Background(), nil, tx); err != nil {
		t.Fatalf("foreground chat callback: %v", err)
	}
	_, _ = m.Update(onlyMessage(t, collector.all()).(SessionMsg))
	if got := sound.eventSnapshot(); !reflect.DeepEqual(got, []SoundEvent{SoundChatMsg}) || bell.calls() != 1 {
		t.Fatalf("foreground chat sound=%v bell=%d", got, bell.calls())
	}
}

func TestScopedNewNewsCallbackUsesOriginActivity(t *testing.T) {
	m, origin, _, sound, _ := newTwoSessionNotificationModel(t)
	collector := &messageCollector{}
	m.messageSink = collector.send

	if _, err := m.makeSessionHandler(origin.ID, m.HandleNewMsg)(context.Background(), nil, &hotline.Transaction{}); err != nil {
		t.Fatalf("news callback: %v", err)
	}
	_ = m.switchToSession(1)
	_, _ = m.Update(onlyMessage(t, collector.all()).(SessionMsg))
	if !origin.hasUnreadActivity || len(sound.eventSnapshot()) != 0 {
		t.Fatalf("background news unread=%v sound=%v", origin.hasUnreadActivity, sound.eventSnapshot())
	}

	_ = m.switchToSession(0)
	collector = &messageCollector{}
	m.messageSink = collector.send
	_, _ = m.makeSessionHandler(origin.ID, m.HandleNewMsg)(context.Background(), nil, &hotline.Transaction{})
	_, _ = m.Update(onlyMessage(t, collector.all()).(SessionMsg))
	if got := sound.eventSnapshot(); !reflect.DeepEqual(got, []SoundEvent{SoundNewNews}) {
		t.Fatalf("foreground news sounds = %v", got)
	}
}

func TestInactiveJoinAndLeaveMutateOriginWithoutSound(t *testing.T) {
	m, origin, other, sound, _ := newTwoSessionNotificationModel(t)
	collector := &messageCollector{}
	m.messageSink = collector.send
	join := &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldUserID, []byte{0, 7}),
		hotline.NewField(hotline.FieldUserName, []byte("Alice")),
	}}

	if _, err := m.makeSessionHandler(origin.ID, m.HandleNotifyChangeUser)(context.Background(), nil, join); err != nil {
		t.Fatalf("join callback: %v", err)
	}
	_ = m.switchToSession(1)
	_, _ = m.Update(onlyMessage(t, collector.all()).(SessionMsg))
	if len(origin.userList) != 1 || len(other.userList) != 0 || !origin.hasUnreadActivity || len(sound.eventSnapshot()) != 0 {
		t.Fatalf("inactive join: origin=%v other=%v unread=%v sound=%v", origin.userList, other.userList, origin.hasUnreadActivity, sound.eventSnapshot())
	}

	collector = &messageCollector{}
	m.messageSink = collector.send
	leave := &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldUserID, []byte{0, 7}),
	}}
	if _, err := m.makeSessionHandler(origin.ID, m.HandleNotifyDeleteUser)(context.Background(), nil, leave); err != nil {
		t.Fatalf("leave callback: %v", err)
	}
	_, _ = m.Update(onlyMessage(t, collector.all()).(SessionMsg))
	if len(origin.userList) != 0 || len(other.userList) != 0 || !origin.hasUnreadActivity || len(sound.eventSnapshot()) != 0 {
		t.Fatalf("inactive leave: origin=%v other=%v unread=%v sound=%v", origin.userList, other.userList, origin.hasUnreadActivity, sound.eventSnapshot())
	}
}

func TestBackgroundPrivateMessagesStayOwnedAndReachable(t *testing.T) {
	m, origin, other, sound, _ := newTwoSessionNotificationModel(t)
	_ = m.switchToSession(1)

	originMessage := scopedPrivateMessageFromCallback(t, m, origin.ID, "Alice", "for origin")
	_, _ = m.Update(originMessage)
	if len(origin.privateMessages) != 1 || len(other.privateMessages) != 0 || !origin.hasUnreadActivity ||
		m.CurrentScreen() == ScreenModal || len(sound.eventSnapshot()) != 0 {
		t.Fatalf("background PM routing: origin=%v other=%v unread=%v screen=%v sound=%v", origin.privateMessages, other.privateMessages, origin.hasUnreadActivity, m.CurrentScreen(), sound.eventSnapshot())
	}

	showOriginCmd := m.switchToSession(0)
	if showOriginCmd == nil || !m.isShowingPrivateMessageModalForSession(origin.ID) || !strings.Contains(m.modalScreen.content, "for origin") {
		t.Fatalf("switch did not reveal origin PM: cmd=%v modal=%#v", showOriginCmd != nil, m.modalScreen)
	}
	closeOrigin := modalAction(t, m, "Close")

	otherMessage := scopedPrivateMessageFromCallback(t, m, other.ID, "Bob", "for other")
	_, _ = m.Update(otherMessage)
	if !m.isShowingPrivateMessageModalForSession(origin.ID) || len(other.privateMessages) != 1 {
		t.Fatalf("background PM overwrote origin modal: modal=%#v other=%v", m.modalScreen, other.privateMessages)
	}
	_ = m.switchToSession(1)
	_, closeCmd := m.Update(closeOrigin)
	if closeCmd == nil || len(origin.privateMessages) != 0 || len(other.privateMessages) != 1 || !m.isShowingPrivateMessageModalForSession(other.ID) {
		t.Fatalf("origin close did not reveal active pending PM: cmd=%v origin=%v other=%v modal=%#v", closeCmd != nil, origin.privateMessages, other.privateMessages, m.modalScreen)
	}

	_, staleCloseCmd := m.Update(closeOrigin)
	_, staleCancelCmd := m.Update(modalCancelMessage(m, origin.ID))
	if staleCloseCmd != nil || staleCancelCmd != nil || len(other.privateMessages) != 1 || !m.isShowingPrivateMessageModalForSession(other.ID) {
		t.Fatalf("stale origin action changed other PM: close=%v cancel=%v other=%v modal=%#v", staleCloseCmd != nil, staleCancelCmd != nil, other.privateMessages, m.modalScreen)
	}
	_, _ = m.Update(modalCancelMessage(m, other.ID))
	if len(other.privateMessages) != 0 || m.CurrentScreen() == ScreenModal {
		t.Fatalf("owned cancel did not close other PM: other=%v screen=%v", other.privateMessages, m.CurrentScreen())
	}
}

func TestPrivateMessageReplyReturnsToModalOriginAfterTabSwitch(t *testing.T) {
	m, origin, other, _, _ := newTwoSessionNotificationModel(t)
	_, _ = m.Update(scopedPrivateMessageFromCallback(t, m, origin.ID, "Alice", "reply text"))
	if !m.isShowingPrivateMessageModalForSession(origin.ID) {
		t.Fatalf("origin PM modal = %#v", m.modalScreen)
	}
	reply := modalAction(t, m, "Reply")
	_ = m.switchToSession(1)
	_, cmd := m.Update(reply)
	if cmd == nil || m.activeSession() != origin || len(origin.privateMessages) != 0 || len(other.privateMessages) != 0 ||
		origin.composeMessageScreen == nil || m.CurrentScreen() != ScreenComposeMessage {
		t.Fatalf("reply ownership: cmd=%v active=%p originPM=%v otherPM=%v compose=%#v screen=%v", cmd != nil, m.activeSession(), origin.privateMessages, other.privateMessages, origin.composeMessageScreen, m.CurrentScreen())
	}
}

func TestBackgroundPrivateMessageRefreshesOnlyItsOwnedVisibleModal(t *testing.T) {
	m, origin, other, sound, _ := newTwoSessionNotificationModel(t)
	_, _ = m.Update(scopedPrivateMessageFromCallback(t, m, origin.ID, "Alice", "first"))
	_ = m.switchToSession(1)

	_, cmd := m.Update(scopedPrivateMessageFromCallback(t, m, origin.ID, "Alice", "second"))
	if cmd == nil || !m.isShowingPrivateMessageModalForSession(origin.ID) || !strings.Contains(m.modalScreen.content, "second") ||
		len(origin.privateMessages) != 2 || len(other.privateMessages) != 0 || !origin.hasUnreadActivity || len(sound.eventSnapshot()) != 1 {
		t.Fatalf("owned background refresh: cmd=%v modal=%#v origin=%v other=%v unread=%v sound=%v", cmd != nil, m.modalScreen, origin.privateMessages, other.privateMessages, origin.hasUnreadActivity, sound.eventSnapshot())
	}
	// Only the first, foreground PM produced a sound; the background refresh did not.
	closeSecond := modalAction(t, m, "Close")
	_, nextCmd := m.Update(closeSecond)
	if nextCmd != nil || len(origin.privateMessages) != 1 || m.CurrentScreen() == ScreenModal {
		t.Fatalf("closing refreshed PM did not release inactive origin: cmd=%v origin=%v screen=%v", nextCmd != nil, origin.privateMessages, m.CurrentScreen())
	}
	if switchCmd := m.switchToSession(0); switchCmd == nil || !m.isShowingPrivateMessageModalForSession(origin.ID) || !strings.Contains(m.modalScreen.content, "first") {
		t.Fatalf("prior origin PM was not reachable after tab switch: cmd=%v origin=%v modal=%#v", switchCmd != nil, origin.privateMessages, m.modalScreen)
	}
}

func TestPrivateMessageDefersBehindExistingOverlays(t *testing.T) {
	t.Run("generic modal", func(t *testing.T) {
		m, origin, _, _, _ := newTwoSessionNotificationModel(t)
		m.modalScreen = NewModalScreen(ModalTypeGeneric, "Notice", "keep visible", nil, m)
		m.PushScreen(ScreenModal)
		overlay := m.modalScreen

		_, cmd := m.Update(SessionMsg{SessionID: origin.ID, Msg: serverMsgMsg{from: "Alice", text: "deferred", time: "now"}})
		if cmd != nil || m.modalScreen != overlay || len(origin.privateMessages) != 1 || countScreen(m.screenHistory, ScreenModal) != 1 {
			t.Fatalf("PM overwrote generic overlay: cmd=%v modal=%#v history=%v", cmd != nil, m.modalScreen, m.screenHistory)
		}
		_, closeCmd := m.Update(modalButtonMessage(m, ModalTypeGeneric, "OK", ""))
		if closeCmd == nil || !m.isShowingPrivateMessageModalForSession(origin.ID) || countScreen(m.screenHistory, ScreenModal) != 1 {
			t.Fatalf("generic close did not reveal PM: cmd=%v modal=%#v history=%v", closeCmd != nil, m.modalScreen, m.screenHistory)
		}
	})

	t.Run("agreement modal", func(t *testing.T) {
		m, origin, _, _, _ := newTwoSessionNotificationModel(t)
		_, _ = m.Update(SessionMsg{SessionID: origin.ID, Msg: agreementMsg{text: "Terms"}})
		agreement := m.modalScreen
		_, pmCmd := m.Update(SessionMsg{SessionID: origin.ID, Msg: serverMsgMsg{from: "Alice", text: "after terms", time: "now"}})
		if pmCmd != nil || m.modalScreen != agreement || len(origin.privateMessages) != 1 || !m.isAgreementModalForSession(origin.ID) {
			t.Fatalf("PM overwrote agreement: cmd=%v modal=%#v", pmCmd != nil, m.modalScreen)
		}
		_, agreedCmd := m.Update(SessionMsg{SessionID: origin.ID, Msg: agreedMsg{}})
		if agreedCmd == nil || !m.isShowingPrivateMessageModalForSession(origin.ID) || countScreen(m.screenHistory, ScreenModal) != 1 {
			t.Fatalf("agreement completion did not reveal PM: cmd=%v modal=%#v history=%v", agreedCmd != nil, m.modalScreen, m.screenHistory)
		}
	})
}

func newTwoSessionNotificationModel(t *testing.T) (*Model, *ServerSession, *ServerSession, *recordingSoundOutput, *recordingBell) {
	t.Helper()
	m, sound, bell := newRecordingOutputModel(t)
	origin := newTestSession("notification-origin")
	other := newTestSession("notification-other")
	origin.serverScreen = NewServerScreen(m)
	other.serverScreen = NewServerScreen(m)
	m.sessions = []*ServerSession{origin, other}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	return m, origin, other, sound, bell
}

func scopedPrivateMessageFromCallback(t *testing.T, m *Model, sessionID, from, text string) SessionMsg {
	t.Helper()
	collector := &messageCollector{}
	m.messageSink = collector.send
	tx := &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldData, []byte(text)),
		hotline.NewField(hotline.FieldUserName, []byte(from)),
		hotline.NewField(hotline.FieldUserID, []byte{0, 7}),
	}}
	if _, err := m.makeSessionHandler(sessionID, m.HandleTranServerMsg)(context.Background(), nil, tx); err != nil {
		t.Fatalf("private-message callback: %v", err)
	}
	return onlyMessage(t, collector.all()).(SessionMsg)
}

func modalAction(t *testing.T, m *Model, button string) ModalButtonClickedMsg {
	t.Helper()
	msg, ok := m.modalScreen.handleFormComplete()().(ModalButtonClickedMsg)
	if !ok {
		t.Fatalf("modal action type = %T", msg)
	}
	msg.ButtonClicked = button
	return msg
}
