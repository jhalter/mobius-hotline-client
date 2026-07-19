package internal

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/mobius/hotline"
)

// updatePrivateMessageModal creates or updates the modal for the current PM stack
// Shows the top message with count indicator if multiple messages are pending
func (m *Model) updatePrivateMessageModal() {
	session := m.activeSession()
	if session == nil || len(session.privateMessages) == 0 {
		return
	}

	// Get current message (top of stack - most recent)
	current := session.privateMessages[len(session.privateMessages)-1]

	// Build title with count if multiple messages
	title := "Private Message from " + current.From
	if len(session.privateMessages) > 1 {
		title += fmt.Sprintf(" (1 of %d)", len(session.privateMessages))
	}

	content := current.Text + "\n\nAt " + current.Time

	m.modalScreen = NewModalScreen(ModalTypePrivateMessage, title, content, []string{"Close", "Reply"}, m)
}

// isShowingPrivateMessageModal returns true if the current screen is a PM modal
func (m *Model) isShowingPrivateMessageModal() bool {
	return m.CurrentScreen() == ScreenModal &&
		m.modalScreen != nil &&
		m.modalScreen.modalType == ModalTypePrivateMessage
}

// handleModalCancelledMsgHandler wraps handleModalCancelledMsg for the msgHandler signature
func (m *Model) handleModalCancelledMsgHandler(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleModalCancelledMsg()
}

// handleModalButtonClickedMsgHandler wraps handleModalButtonClickedMsg for the msgHandler signature
func (m *Model) handleModalButtonClickedMsgHandler(msg tea.Msg) (tea.Model, tea.Cmd) {
	return m, m.handleModalButtonClickedMsg(msg.(ModalButtonClickedMsg))
}

// handleModalCancelledMsg handles when the modal is cancelled (ESC pressed)
func (m *Model) handleModalCancelledMsg() tea.Cmd {
	// Agreements are not dismissible without an explicit decision. Keeping the
	// modal open also prevents a pending agreement from becoming hidden with no
	// event available to present it again.
	if m.isShowingAgreementModal() {
		return nil
	}

	// If this is a PM modal, pop from the PM stack
	if session := m.activeSession(); session != nil && m.isShowingPrivateMessageModal() && len(session.privateMessages) > 0 {
		session.privateMessages = session.privateMessages[:len(session.privateMessages)-1]

		// Check if there are more PMs pending
		if len(session.privateMessages) > 0 {
			m.updatePrivateMessageModal()
			cmd := m.modalScreen.Init()
			return cmd
		}
	}

	m.PopScreen()
	return m.showNextPendingAgreement()
}

// handleLoadingCancelledMsgHandler handles when the loading screen is cancelled (ESC pressed)
func (m *Model) handleLoadingCancelledMsgHandler(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}

// handleModalButtonClickedMsg handles modal button clicks
func (m *Model) handleModalButtonClickedMsg(msg ModalButtonClickedMsg) tea.Cmd {
	session := m.activeSession()

	// Handle different modal types
	switch msg.Type {
	case ModalTypeAgreement:
		if msg.SessionID != "" {
			if !m.isAgreementModalForSession(msg.SessionID) {
				return nil
			}
			session = m.getSessionByID(msg.SessionID)
			if session == nil || !session.hasPendingAgreement ||
				m.modalScreen.agreementToken != session.pendingAgreementToken ||
				(msg.AgreementToken != 0 && msg.AgreementToken != m.modalScreen.agreementToken) {
				return nil
			}
		}
		if session == nil {
			cmd := m.advanceAgreementModal()
			if m.isShowingAgreementModal() {
				return cmd
			}
			if len(m.sessions) == 0 {
				m.NavigateTo(ScreenHome)
			} else {
				m.NavigateTo(ScreenServerUI)
			}
			return cmd
		}
		if msg.ButtonClicked == "Agree" {
			if session.agreementSubmitting {
				return nil
			}
			session.agreementSubmitting = true
			// User agreed - send TranAgreed asynchronously
			client := session.hlClient
			sessionID := session.ID
			agreementToken := session.pendingAgreementToken
			username := m.prefs.Username
			icon := append([]byte(nil), m.prefs.IconBytes()...)
			if m.modalScreen != nil && m.modalScreen.modalType == ModalTypeAgreement && m.modalScreen.sessionID == sessionID {
				m.modalScreen.errorText = ""
			}
			return func() tea.Msg {
				err := client.Send(hotline.NewTransaction(
					hotline.TranAgreed,
					[2]byte{},
					hotline.NewField(hotline.FieldUserName, []byte(username)),
					hotline.NewField(hotline.FieldUserIconID, icon),
					hotline.NewField(hotline.FieldUserFlags, []byte{0x00, 0x00}),
					hotline.NewField(hotline.FieldOptions, []byte{0x00, 0x00}),
				))
				if err != nil {
					m.logger.Error("Error accepting server agreement", "err", err)
				}
				return SessionMsg{
					SessionID: sessionID,
					Msg: agreementSendResultMsg{
						token: agreementToken,
						err:   err,
					},
				}
			}
		}
		// User disagreed. Remove only the originating session and reuse the
		// existing modal slot for the next pending agreement, if any.
		wasVisible := msg.SessionID == "" || m.isAgreementModalForSession(session.ID)
		m.clearPendingAgreement(session)
		session.clientDisconnecting = true
		sessionIndex := m.getSessionIndex(session.ID)
		if sessionIndex >= 0 {
			m.removeSession(sessionIndex)
		}
		if wasVisible {
			cmd := m.advanceAgreementModal()
			if m.isShowingAgreementModal() {
				return cmd
			}
		}
		if len(m.sessions) == 0 {
			m.NavigateTo(ScreenHome)
		} else if !m.isShowingAgreementModal() {
			m.NavigateTo(ScreenServerUI)
		}
		return nil

	case ModalTypeDisconnect:
		if session == nil {
			m.PopScreen()
			return nil
		}
		if msg.ButtonClicked == "Exit" {
			// Signal that client is initiating disconnect
			m.clearPendingAgreement(session)
			session.clientDisconnecting = true
			sessionIndex := m.getSessionIndex(session.ID)
			if sessionIndex >= 0 {
				m.removeSession(sessionIndex)
			}
			if len(m.sessions) == 0 {
				m.NavigateTo(ScreenHome)
			} else {
				m.NavigateTo(ScreenServerUI)
			}
			return m.showNextPendingAgreement()
		}
		// Cancel - return to previous screen
		m.PopScreen()
		return m.showNextPendingAgreement()

	case ModalTypePrivateMessage:
		if session == nil {
			m.PopScreen()
			return nil
		}
		// Get and pop current message from stack
		if len(session.privateMessages) > 0 {
			current := session.privateMessages[len(session.privateMessages)-1]
			session.privateMessages = session.privateMessages[:len(session.privateMessages)-1]

			if msg.ButtonClicked == "Reply" {
				// Reply button clicked - open compose screen with current message data
				var cmd tea.Cmd
				session.composeMessageScreen, cmd = NewComposeMessageScreen(
					current.UserID,
					current.From,
					current.Text,
					m,
				)
				m.ReplaceScreen(ScreenComposeMessage)
				return cmd
			}
		}

		// Close button: check if more PMs pending
		if len(session.privateMessages) > 0 {
			m.updatePrivateMessageModal()
			cmd := m.modalScreen.Init()
			return cmd
		}
		m.PopScreen()
		return m.showNextPendingAgreement()

	default:
		// Generic modal (errors, file info, etc.) - return to previous screen
		m.PopScreen()
		return m.showNextPendingAgreement()
	}
}
