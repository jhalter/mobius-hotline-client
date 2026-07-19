package internal

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/jhalter/mobius-hotline-client/internal/style"
	"github.com/jhalter/mobius/hotline"
)

func (m *Model) handleChatMsgfunc(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}

	chatMessage := msg.(chatMsg)
	if m.soundPlayer != nil {
		m.soundPlayer.PlayAsync(SoundChatMsg)
	}
	if m.prefs.EnableBell {
		fmt.Print("\a")
	}
	m.addChatMessage(session, chatMessage.text)

	return m, nil
}

func (m *Model) addChatMessage(session *ServerSession, text string) {
	var formattedMsg string

	// Check if this is a system message (already styled, starts with <<<)
	if strings.Contains(text, "<<<") {
		// System messages are already styled, use as-is
		formattedMsg = text
	} else {
		// Use regex to extract username (everything up to and including first colon)
		re := regexp.MustCompile(`^[^:]*:`)
		match := re.FindString(text)

		// Apply bold styling to username
		message := strings.TrimPrefix(text, match)
		formattedMsg = style.UsernameStyle.Render(match) + message
	}

	// Add to server screen if it exists
	if session.serverScreen != nil {
		session.serverScreen.AddChatMessage(formattedMsg)
	}
}

// handleSessionMsg applies transaction results to their originating session on
// the Bubble Tea update loop.
func (m *Model) handleSessionMsg(msg SessionMsg) (tea.Model, tea.Cmd) {
	session := m.getSessionByID(msg.SessionID)
	if session == nil {
		return m, nil
	}

	switch sessionUpdate := msg.Msg.(type) {
	case userChangedMsg:
		newUser := sessionUpdate.user
		updated := false
		newUserList := make([]hotline.User, 0, len(session.userList)+1)
		for _, user := range session.userList {
			if user.ID == newUser.ID {
				if user.Name != newUser.Name {
					m.addChatMessage(session, fmt.Sprintf(" <<< %s is now known as %s >>>", user.Name, newUser.Name))
				}
				user = newUser
				updated = true
			}
			newUserList = append(newUserList, user)
		}
		if !updated {
			newUserList = append(newUserList, newUser)
			if m.soundPlayer != nil {
				m.soundPlayer.PlayAsync(SoundUserJoin)
			}
			joinStyle := lipgloss.NewStyle().Bold(true).Foreground(style.CurrentTheme.TextMuted)
			m.addChatMessage(session, joinStyle.Render(fmt.Sprintf(" <<<   %s has joined   >>>", newUser.Name)))
			m.addChatMessage(session, joinStyle.Render(fmt.Sprintf(" <<<   %s    >>>", time.Now().Format("1/2/06 3:04:05 PM"))))
		}
		session.userList = newUserList
		if session.serverScreen != nil {
			session.serverScreen.SetUserList(newUserList)
		}

	case userDeletedMsg:
		newUserList := make([]hotline.User, 0, len(session.userList))
		leavingUsername := ""
		for _, user := range session.userList {
			if user.ID == sessionUpdate.userID {
				leavingUsername = user.Name
				continue
			}
			newUserList = append(newUserList, user)
		}
		if leavingUsername != "" {
			if m.soundPlayer != nil {
				m.soundPlayer.PlayAsync(SoundUserLeave)
			}
			leaveStyle := lipgloss.NewStyle().Bold(true).Foreground(style.CurrentTheme.TextMuted)
			m.addChatMessage(session, leaveStyle.Render(fmt.Sprintf(" <<<   %s has left   >>>", leavingUsername)))
			m.addChatMessage(session, leaveStyle.Render(fmt.Sprintf(" <<<   %s    >>>", time.Now().Format("1/2/06 3:04:05 PM"))))
		}
		session.userList = newUserList
		if session.serverScreen != nil {
			session.serverScreen.SetUserList(newUserList)
		}

	case userAccessMsg:
		session.userAccess = sessionUpdate.access
		m.logger.Debug("Permissions", "bits", fmt.Sprintf("%b", session.userAccess))
		if session.serverScreen != nil {
			session.serverScreen.SetUserAccess(session.userAccess)
		}
		if session.messageBoardScreen != nil {
			session.messageBoardScreen.SetUserAccess(session.userAccess)
		}

	case agreedMsg:
		if session == m.activeSession() {
			m.NavigateTo(ScreenServerUI)
		}
	}

	return m, nil
}

func (m *Model) handleUserListMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}

	userListMessage := msg.(userListMsg)
	session.userList = userListMessage.users

	// Update server screen if it exists
	if session.serverScreen != nil {
		session.serverScreen.SetUserList(userListMessage.users)
	}

	return m, nil
}

func (m *Model) handleErrorMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	errorMessage := msg.(errorMsg)
	m.logger.Error("Received error message", "text", errorMessage.text)
	if m.soundPlayer != nil {
		m.soundPlayer.PlayAsync(SoundError)
	}
	// Pop loading screen if it's active, so error modal replaces it properly
	if m.CurrentScreen() == ScreenLoading {
		m.PopScreen()
	}
	m.modalScreen = NewModalScreen(ModalTypeError, "⚠️  Error", errorMessage.text, []string{"Close"}, m)
	m.PushScreen(ScreenModal)
	return m, m.modalScreen.Init()
}

func (m *Model) handleServerMsgMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}

	serverMessage := msg.(serverMsgMsg)
	if m.soundPlayer != nil {
		m.soundPlayer.PlayAsync(SoundServerMsg)
	}

	// Add to private message stack
	pm := PrivateMessage{
		From:   serverMessage.from,
		UserID: serverMessage.userID,
		Text:   serverMessage.text,
		Time:   serverMessage.time,
	}
	session.privateMessages = append(session.privateMessages, pm)

	// Update or create the PM modal
	m.updatePrivateMessageModal()

	// Only push screen if not already showing a PM modal
	if !m.isShowingPrivateMessageModal() {
		m.PushScreen(ScreenModal)
	}

	return m, m.modalScreen.Init()
}

func (m *Model) handleAgreementMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Pop loading screen if it's active
	if m.CurrentScreen() == ScreenLoading {
		m.PopScreen()
	}
	agreementMessage := msg.(agreementMsg)
	m.modalScreen = NewModalScreen(
		ModalTypeAgreement,
		"Server Agreement",
		agreementMessage.text,
		[]string{"Disagree", "Agree"},
		m,
	)
	m.PushScreen(ScreenModal)
	return m, m.modalScreen.Init()
}

func (m *Model) handleServerConnectedMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	serverConnected := msg.(serverConnectedMsg)
	session := m.getSessionByID(serverConnected.sessionID)
	if session == nil {
		return m, nil
	}
	isActive := session == m.activeSession()

	// Pop loading screen if it's active
	if isActive && m.CurrentScreen() == ScreenLoading {
		m.PopScreen()
	}

	session.serverName = session.DisplayName

	// Create and initialize ServerScreen for this session
	session.serverScreen = NewServerScreen(m)
	session.serverScreen.SetServerName(session.DisplayName)
	session.serverScreen.SetSize(m.width, m.height)
	session.serverScreen.SetUserAccess(session.userAccess)
	session.serverScreen.FocusChatInput()

	if isActive {
		m.NavigateTo(ScreenServerUI)
		if m.soundPlayer != nil {
			m.soundPlayer.PlayAsync(SoundLoggedIn)
		}
	}

	// Add initial join message to chat viewport
	joinStyle := lipgloss.NewStyle().Bold(true).Foreground(style.CurrentTheme.TextMuted)
	timestamp := time.Now().Format("1/2/06 3:04:05 PM")
	session.serverScreen.AddChatMessage(joinStyle.Render(fmt.Sprintf(" <<<   %s has joined   >>>", m.prefs.Username)))
	session.serverScreen.AddChatMessage(joinStyle.Render(fmt.Sprintf(" <<<   %s    >>>", timestamp)))

	return m, nil
}
