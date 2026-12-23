package internal

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

// ServerScreen message handlers

func (m *Model) handleServerDisconnectRequestedMsg() tea.Cmd {
	m.modalScreen = NewModalScreen(ModalTypeDisconnect, "Disconnect from the server?", "", []string{"Cancel", "Disconnect"}, m)
	m.PushScreen(ScreenModal)
	return m.modalScreen.Init()
}

func (m *Model) handleServerSendChatMsg(msg ServerSendChatMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	t := hotline.NewTransaction(hotline.TranChatSend,
		hotline.NewField(hotline.FieldData, []byte(msg.Text)),
	)
	chatID := msg.ChatID
	if chatID != 0 {
		t.Fields = append(t.Fields, hotline.NewField(hotline.FieldChatID, chatID.Bytes()))
	}
	sessionID := session.ID
	text := msg.Text
	return m.queueSend(session, outboundTransaction{
		tran:   t,
		action: "send chat message",
		result: func(err error) tea.Msg {
			if err == nil {
				return nil
			}
			return SessionMsg{
				SessionID: sessionID,
				Msg: chatSendResultMsg{
					text:   text,
					chatID: chatID,
					err:    fmt.Errorf("failed to send chat message: %w", err),
				},
			}
		},
	})
}

func (m *Model) handleServerGetUserInfoMsg(msg ServerGetUserInfoMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil || !session.userAccess.IsSet(hotline.AccessGetClientInfo) {
		return nil
	}
	t := hotline.NewTransaction(hotline.TranGetClientInfoText,
		hotline.NewField(hotline.FieldUserID, msg.TargetUserID.Bytes()),
	)
	return m.sendRequest(session, "request user info", t)
}

func (m *Model) handleServerComposeMessageMsg(msg ServerComposeMessageMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Look up target username
	targetName := ""
	for _, u := range session.userList {
		if u.ID == msg.TargetUserID {
			targetName = u.Name
			break
		}
	}

	var cmd tea.Cmd
	session.composeMessageScreen, cmd = NewComposeMessageScreen(
		msg.TargetUserID,
		targetName,
		"", // No quote when composing new message
		m,
	)
	m.PushScreen(ScreenComposeMessage)
	return cmd
}

// ComposeMessageScreen message handlers

func (m *Model) handleComposeMessageSentMsg(msg ComposeMessageSentMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	// Build transaction fields
	fields := []hotline.Field{
		hotline.NewField(hotline.FieldData, []byte(msg.Text)),
		hotline.NewField(hotline.FieldUserID, msg.TargetID.Bytes()),
	}

	// Add quoted message if replying
	if msg.QuoteText != "" {
		fields = append(fields, hotline.NewField(hotline.FieldQuotingMsg, []byte(msg.QuoteText)))
	}

	t := hotline.NewTransaction(hotline.TranSendInstantMsg, fields...)
	sessionID := session.ID
	to := msg.TargetName
	sendCmd := m.queueSend(session, outboundTransaction{
		tran:   t,
		action: "send private message",
		result: func(err error) tea.Msg {
			return SessionMsg{SessionID: sessionID, Msg: privateMessageSentMsg{to: to, err: err}}
		},
	})
	m.logPrivateMessage(session, "to "+displayedName(msg.TargetName), msg.Text)

	m.PopScreen()
	return tea.Batch(sendCmd, m.showNextDeferredModal())
}

func (m *Model) handleComposeMessageCancelledMsg() tea.Cmd {
	m.PopScreen()
	return m.showNextDeferredModal()
}

func (m *Model) handleServerOpenTasksMsg() {
	m.tasksScreen = NewTasksScreen(m)
	m.PushScreen(ScreenTasks)
}
