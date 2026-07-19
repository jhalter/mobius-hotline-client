package internal

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/mobius/hotline"
)

// ServerScreen message handlers

func (m *Model) handleServerDisconnectRequestedMsg() tea.Cmd {
	m.modalScreen = NewModalScreen(ModalTypeDisconnect, "Disconnect from the server?", "", []string{"Cancel", "Exit"}, m)
	m.PushScreen(ScreenModal)
	return m.modalScreen.Init()
}

func (m *Model) handleServerSendChatMsg(msg ServerSendChatMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	t := hotline.NewTransaction(hotline.TranChatSend, [2]byte{},
		hotline.NewField(hotline.FieldData, []byte(msg.Text)),
	)
	if err := session.hlClient.Send(t); err != nil {
		m.logger.Error("Error sending chat message", "err", err)
		sessionID := session.ID
		text := msg.Text
		return func() tea.Msg {
			return SessionMsg{
				SessionID: sessionID,
				Msg: chatSendResultMsg{
					text: text,
					err:  fmt.Errorf("failed to send chat message: %w", err),
				},
			}
		}
	}
	return nil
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
		hotline.NewField(hotline.FieldUserID, msg.TargetID[:]),
	}

	// Add quoted message if replying
	if msg.QuoteText != "" {
		fields = append(fields, hotline.NewField(hotline.FieldQuotingMsg, []byte(msg.QuoteText)))
	}

	t := hotline.NewTransaction(hotline.TranSendInstantMsg, [2]byte{}, fields...)
	if err := session.hlClient.Send(t); err != nil {
		m.logger.Error("Error sending private message", "err", err)
	}

	// Check if there are more pending private messages
	if len(session.privateMessages) > 0 {
		m.updatePrivateMessageModal()
		m.ReplaceScreen(ScreenModal)
		return m.modalScreen.Init()
	}

	m.PopScreen()
	return nil
}

func (m *Model) handleComposeMessageCancelledMsg() tea.Cmd {
	session := m.activeSession()
	// Check if there are more pending private messages
	if session != nil && len(session.privateMessages) > 0 {
		m.updatePrivateMessageModal()
		m.ReplaceScreen(ScreenModal)
		return m.modalScreen.Init()
	}

	m.PopScreen()
	return nil
}

func (m *Model) handleServerOpenTasksMsg() {
	m.tasksScreen = NewTasksScreen(m)
	m.PushScreen(ScreenTasks)
}
