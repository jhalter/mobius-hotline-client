package internal

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

// ServerScreen message handlers

func (m *Model) handleServerDisconnectRequestedMsg() tea.Cmd {
	session := m.activeSession()
	if session != nil && session.offline {
		return m.closeTab(session)
	}
	title := "Disconnect from the server?"
	if session != nil {
		title = "Disconnect from " + session.tabName() + "?"
	}
	m.modalScreen = NewModalScreen(ModalTypeDisconnect, title, "", []string{"Cancel", "Disconnect"}, m)
	if session != nil {
		m.modalScreen.bindSession(session.ID) // another tab may be showing by the time it is answered
	}
	m.PushScreen(ScreenModal)
	return m.modalScreen.Init()
}

// chatOptionAction is the chat options value for an action: the server shows
// "*** name does something" in place of "name:  something".
var chatOptionAction = []byte{0, 1}

func (m *Model) handleServerSendChatMsg(msg ServerSendChatMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	t := hotline.NewTransaction(hotline.TranChatSend,
		hotline.NewField(hotline.FieldData, session.encoding.encode(msg.Text)),
	)
	if msg.Action {
		t.Fields = append(t.Fields, hotline.NewField(hotline.FieldChatOptions, chatOptionAction))
	}
	chatID := msg.ChatID
	if chatID != 0 {
		if session.findPrivateChat(chatID) == nil {
			// It ended while the message was on its way here.
			if session.serverScreen != nil {
				session.serverScreen.restoreFailedChat(chatID, msg.typed(), "")
			}
			return m.pushToast(toastInfo, "This chat has ended")
		}
		t.Fields = append(t.Fields, hotline.NewField(hotline.FieldChatID, chatID.Bytes()))
	}
	sessionID := session.ID
	text := msg.typed()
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
	session.composeMessageScreen.connection = session.connection
	m.PushScreen(ScreenComposeMessage)
	return cmd
}

// ComposeMessageScreen message handlers

func (m *Model) handleComposeMessageSentMsg(msg ComposeMessageSentMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	var problem string
	if msg.TargetID, problem = session.findUserAgain(msg.TargetID, msg.TargetName, msg.connection); problem != "" {
		return m.pushToast(toastError, problem)
	}
	// Build transaction fields
	fields := []hotline.Field{
		hotline.NewField(hotline.FieldData, session.encoding.encode(msg.Text)),
		hotline.NewField(hotline.FieldUserID, msg.TargetID.Bytes()),
	}

	// Add quoted message if replying
	if msg.QuoteText != "" {
		fields = append(fields, hotline.NewField(hotline.FieldQuotingMsg, session.encoding.encode(msg.QuoteText)))
	}

	t := hotline.NewTransaction(hotline.TranSendInstantMsg, fields...)
	sendCmd := m.submit(session, t, "send private message", submission{
		message: true, to: msg.TargetID, toName: msg.TargetName,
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
