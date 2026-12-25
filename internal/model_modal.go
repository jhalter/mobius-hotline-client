package internal

import (
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

// confirm asks before doing something. confirmed runs if the second button is
// chosen; the first, which is the default, and esc do nothing.
func (m *Model) confirm(modalType ModalType, title, content string, buttons []string, confirmed func() tea.Cmd) tea.Cmd {
	m.modalScreen = NewModalScreen(modalType, title, content, buttons, m)
	m.modalScreen.onConfirm = confirmed
	m.PushScreen(ScreenModal)
	return m.modalScreen.Init()
}

// isWritingScreen reports whether a screen is a form with text of the
// user's in it.
func isWritingScreen(screen Screen) bool {
	switch screen {
	case ScreenComposeMessage, ScreenNewsArticlePost, ScreenLegacyNewsPost, ScreenNewsBundleForm,
		ScreenNewsCategoryForm, ScreenAccountEdit, ScreenChatSubject, ScreenJoinServer, ScreenSettings:
		return true
	}
	return false
}

// writing reports whether the user is filling in a form, even one that
// something else, such as the quick menu, is over for now.
func (m *Model) writing() bool {
	if session := m.activeSession(); session != nil && isWritingScreen(session.CurrentScreen()) {
		return true
	}
	return slices.ContainsFunc(m.screenHistory, func(screen Screen) bool {
		return !isServerScreen(screen) && isWritingScreen(screen)
	})
}

// busy reports whether the user is writing, or waiting for a connection. A
// reply to a message would open over either.
func (m *Model) busy() bool {
	return m.writing() || slices.Contains(m.screenHistory, ScreenLoading)
}

// holdDialog reports whether a message or invitation has to wait for the
// user to finish writing or connecting. showHeldDialogs shows it then.
func (m *Model) holdDialog() bool {
	held := m.busy()
	m.dialogHeld = m.dialogHeld || held
	return held
}

// showHeldDialogs shows what waited for the user to finish. Update calls it
// after every message.
func (m *Model) showHeldDialogs() tea.Cmd {
	if !m.dialogHeld || m.CurrentScreen() == ScreenModal || m.busy() {
		return nil
	}
	m.dialogHeld = false
	return m.showNextDeferredModal()
}

// holdKey handles typing while a dialog that opened by itself waits for the
// keyboard to be quiet. Text goes on to the chat line it was meant for.
func (m *Model) holdKey(msg tea.Msg) tea.Cmd {
	cmd := m.modalScreen.settle()
	if key, ok := msg.(tea.KeyPressMsg); ok && key.Text == "" {
		return cmd
	}
	session := m.activeSession()
	if session == nil || session.serverScreen == nil || session.CurrentScreen() != ScreenServerUI ||
		!isServerScreen(m.PreviousScreen()) {
		return cmd
	}
	return tea.Batch(cmd, session.serverScreen.typeInChat(msg))
}

func (m *Model) handleModalSettled(msg tea.Msg) (tea.Model, tea.Cmd) {
	settled := msg.(modalSettledMsg)
	if m.modalScreen != nil && m.modalScreen.modalToken == settled.token && m.modalScreen.keysHeld == settled.keysHeld {
		m.modalScreen.settling = false
	}
	return m, nil
}

// afterDialog lets a dialog that follows straight on from another take keys
// at once: the user is answering dialogs, not typing.
func (m *Model) afterDialog(answered *ModalScreen, cmd tea.Cmd) tea.Cmd {
	if m.CurrentScreen() == ScreenModal && m.modalScreen != answered {
		m.modalScreen.settling = false
	}
	return cmd
}

type deferredGlobalModal struct {
	modalType ModalType
	title     string
	content   string
	buttons   []string
	sessionID string
	file      *fileInfoMsg // what a file information dialog shows, instead of content
}

func (m *Model) showOrDeferGlobalModal(modalType ModalType, title, content string, buttons []string) tea.Cmd {
	return m.showOrDeferGlobalNotice(deferredGlobalModal{
		modalType: modalType,
		title:     title,
		content:   content,
		buttons:   append([]string(nil), buttons...),
	})
}

func (m *Model) showOrDeferGlobalNotice(notice deferredGlobalModal) tea.Cmd {
	if m.CurrentScreen() == ScreenModal {
		m.deferredModals = append(m.deferredModals, notice)
		return nil
	}
	return m.showDeferredGlobalModal(notice)
}

func (m *Model) showDeferredGlobalModal(notice deferredGlobalModal) tea.Cmd {
	m.modalScreen = NewModalScreen(notice.modalType, notice.title, notice.content, notice.buttons, m)
	if notice.file != nil {
		m.modalScreen.showFile(*notice.file)
	}
	if notice.sessionID != "" {
		m.modalScreen.bindSession(notice.sessionID)
	}
	m.PushScreen(ScreenModal)
	return m.modalScreen.Init()
}

func (m *Model) showNextDeferredGlobalModal() tea.Cmd {
	if m.CurrentScreen() == ScreenModal || len(m.deferredModals) == 0 {
		return nil
	}
	notice := m.deferredModals[0]
	m.deferredModals = m.deferredModals[1:]
	return m.showDeferredGlobalModal(notice)
}

func (m *Model) showOrDeferSessionModal(session *ServerSession, modalType ModalType, title, content string, buttons []string) tea.Cmd {
	return m.showOrDeferSessionNotice(session, deferredGlobalModal{
		modalType: modalType,
		title:     title,
		content:   content,
		buttons:   append([]string(nil), buttons...),
	})
}

func (m *Model) showOrDeferSessionNotice(session *ServerSession, notice deferredGlobalModal) tea.Cmd {
	if session == nil {
		return nil
	}
	notice.sessionID = session.ID
	if session != m.activeSession() || m.CurrentScreen() == ScreenModal {
		session.deferredModals = append(session.deferredModals, notice)
		if session != m.activeSession() {
			session.hasUnreadActivity = true
		}
		return nil
	}
	return m.showDeferredGlobalModal(notice)
}

func (m *Model) showNextDeferredSessionModal() tea.Cmd {
	if m.CurrentScreen() == ScreenModal {
		return nil
	}
	session := m.activeSession()
	if session == nil || len(session.deferredModals) == 0 {
		return nil
	}
	notice := session.deferredModals[0]
	session.deferredModals = session.deferredModals[1:]
	return m.showDeferredGlobalModal(notice)
}

func (m *Model) isShowingDeferredSessionModalForSession(sessionID string) bool {
	return m.CurrentScreen() == ScreenModal &&
		m.modalScreen != nil &&
		m.modalScreen.sessionID == sessionID &&
		m.modalScreen.modalType != ModalTypeAgreement &&
		m.modalScreen.modalType != ModalTypePrivateMessage
}

// updatePrivateMessageModal creates or updates the modal for the current PM stack
// Shows the top message with count indicator if multiple messages are pending
func (m *Model) updatePrivateMessageModal() {
	session := m.activeSession()
	m.updatePrivateMessageModalForSession(session)
}

func (m *Model) updatePrivateMessageModalForSession(session *ServerSession) {
	if session == nil || len(session.privateMessages) == 0 {
		return
	}

	// Get current message (top of stack - most recent)
	current := session.privateMessages[len(session.privateMessages)-1]

	// Build title with count if multiple messages
	title := "Private Message from " + displayedName(current.From)
	buttons := []string{"Close", "Reply"}
	if current.Broadcast {
		title = "Broadcast from " + displayedName(current.From)
	}
	if fromServer(current.From, current.UserID) {
		title = "Message from the server"
		buttons = []string{"Close"} // there is nobody to reply to
	}
	if len(session.privateMessages) > 1 {
		title += fmt.Sprintf(" (1 of %d)", len(session.privateMessages))
	}

	content := current.Text + "\n\nAt " + current.Time

	m.modalScreen = NewModalScreen(ModalTypePrivateMessage, title, content, buttons, m)
	m.modalScreen.bindSession(session.ID)
}

// isShowingPrivateMessageModal returns true if the current screen is a PM modal
func (m *Model) isShowingPrivateMessageModal() bool {
	return m.CurrentScreen() == ScreenModal &&
		m.modalScreen != nil &&
		m.modalScreen.modalType == ModalTypePrivateMessage
}

func (m *Model) isShowingPrivateMessageModalForSession(sessionID string) bool {
	return m.isShowingPrivateMessageModal() && m.modalScreen.sessionID == sessionID
}

func (m *Model) showPrivateMessageModal(session *ServerSession) tea.Cmd {
	if session == nil || len(session.privateMessages) == 0 {
		return nil
	}
	if session == m.activeSession() && m.holdDialog() {
		return nil
	}
	if m.CurrentScreen() == ScreenModal {
		if !m.isShowingPrivateMessageModalForSession(session.ID) {
			return nil
		}
		m.updatePrivateMessageModalForSession(session)
		return m.modalScreen.Init()
	}
	m.updatePrivateMessageModalForSession(session)
	m.PushScreen(ScreenModal)
	return m.modalScreen.Init()
}

func (m *Model) showPendingPrivateMessageForActiveSession() tea.Cmd {
	return m.showPrivateMessageModal(m.activeSession())
}

func (m *Model) showNextDeferredModal() tea.Cmd {
	if m.CurrentScreen() == ScreenModal {
		return nil
	}
	cmd := m.showNextPendingAgreement()
	if m.CurrentScreen() == ScreenModal {
		return cmd
	}
	cmd = m.showNextDeferredGlobalModal()
	if m.CurrentScreen() == ScreenModal {
		return cmd
	}
	cmd = m.showNextDeferredSessionModal()
	if m.CurrentScreen() == ScreenModal {
		return cmd
	}
	cmd = m.showPendingPrivateMessageForActiveSession()
	if m.CurrentScreen() == ScreenModal {
		return cmd
	}
	return m.showChatInviteModal(m.activeSession())
}

// handleModalCancelledMsgHandler wraps handleModalCancelledMsg for the msgHandler signature
func (m *Model) handleModalCancelledMsgHandler(msg tea.Msg) (tea.Model, tea.Cmd) {
	answered := m.modalScreen
	return m, m.afterDialog(answered, m.handleModalCancelledMsgForSession(msg.(ModalCancelledMsg)))
}

// handleModalButtonClickedMsgHandler wraps handleModalButtonClickedMsg for the msgHandler signature
func (m *Model) handleModalButtonClickedMsgHandler(msg tea.Msg) (tea.Model, tea.Cmd) {
	answered := m.modalScreen
	return m, m.afterDialog(answered, m.handleModalButtonClickedMsg(msg.(ModalButtonClickedMsg)))
}

// handleModalCancelledMsg handles when the modal is cancelled (ESC pressed)
func (m *Model) handleModalCancelledMsg() tea.Cmd {
	sessionID := ""
	modalToken := uint64(0)
	if m.modalScreen != nil {
		sessionID = m.modalScreen.sessionID
		modalToken = m.modalScreen.modalToken
	}
	return m.handleModalCancelledMsgForSession(ModalCancelledMsg{SessionID: sessionID, ModalToken: modalToken})
}

func (m *Model) handleModalCancelledMsgForSession(msg ModalCancelledMsg) tea.Cmd {
	if m.CurrentScreen() != ScreenModal || m.modalScreen == nil || msg.ModalToken != m.modalScreen.modalToken {
		return nil
	}
	// Agreements are not dismissible without an explicit decision. Keeping the
	// modal open also prevents a pending agreement from becoming hidden with no
	// event available to present it again. Once accepted, all there is left to
	// do is give up on a server that doesn't answer.
	if m.isShowingAgreementModal() {
		if !m.modalScreen.joining {
			return nil
		}
		return m.handleModalButtonClickedMsg(ModalButtonClickedMsg{
			ButtonClicked: "Disagree",
			Type:          ModalTypeAgreement,
			SessionID:     m.modalScreen.sessionID,
			ModalToken:    m.modalScreen.modalToken,
		})
	}
	if msg.SessionID != m.modalScreen.sessionID {
		return nil
	}

	// Dismissing an invitation declines it.
	if m.modalScreen.modalType == ModalTypeChatInvite {
		return m.answerChatInvite(msg.SessionID, false)
	}

	// If this is a PM modal, pop from its originating session's PM stack.
	if m.isShowingPrivateMessageModal() {
		if m.modalScreen.sessionID != "" && msg.SessionID != m.modalScreen.sessionID {
			return nil
		}
		session := m.activeSession()
		if m.modalScreen.sessionID != "" {
			session = m.getSessionByID(m.modalScreen.sessionID)
		}
		if session == nil {
			m.PopScreen()
			return m.showNextDeferredModal()
		}
		if len(session.privateMessages) == 0 {
			return nil
		}
		session.privateMessages = session.privateMessages[:len(session.privateMessages)-1]
	}

	// Relinquish the shared modal slot after every dismissal. Agreements and
	// queued global notices take priority over any remaining active-session PM.
	m.PopScreen()
	return m.showNextDeferredModal()
}

// handleModalButtonClickedMsg handles modal button clicks
func (m *Model) handleModalButtonClickedMsg(msg ModalButtonClickedMsg) tea.Cmd {
	if m.CurrentScreen() != ScreenModal || m.modalScreen == nil || msg.ModalToken != m.modalScreen.modalToken {
		return nil
	}
	if msg.Type != m.modalScreen.modalType {
		return nil
	}
	if msg.SessionID != m.modalScreen.sessionID {
		return nil
	}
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
			m.showActiveSessionBeneath()
			return cmd
		}
		if msg.ButtonClicked == "Agree" {
			if session.agreementSubmitting {
				return nil
			}
			session.agreementSubmitting = true
			sessionID := session.ID
			// A 1.2.3 server has nothing more to hear: it has our name and
			// icon already and does not know TranAgreed.
			if session.legacyLogin {
				return func() tea.Msg {
					return SessionMsg{SessionID: sessionID, Msg: agreedMsg{}}
				}
			}
			// User agreed - send TranAgreed asynchronously
			agreementToken := session.pendingAgreementToken
			if m.modalScreen != nil && m.modalScreen.modalType == ModalTypeAgreement && m.modalScreen.sessionID == sessionID {
				m.modalScreen.setJoining()
			}
			return m.queueSend(session, outboundTransaction{
				tran:   m.agreedTransaction(session),
				action: "accept server agreement",
				result: func(err error) tea.Msg {
					return SessionMsg{
						SessionID: sessionID,
						Msg: agreementSendResultMsg{
							token: agreementToken,
							err:   err,
						},
					}
				},
			})
		}
		// User disagreed. Remove only the originating session and reuse the
		// existing modal slot for the next pending agreement, if any.
		wasVisible := msg.SessionID == "" || m.isAgreementModalForSession(session.ID)
		m.clearPendingAgreement(session)
		session.clientDisconnecting = true
		onScreen := session == m.activeSession()
		sessionIndex := m.getSessionIndex(session.ID)
		if sessionIndex >= 0 {
			m.removeSession(sessionIndex)
		}
		if onScreen {
			m.showActiveSessionBeneath()
		}
		if wasVisible {
			cmd := m.advanceAgreementModal()
			if m.isShowingAgreementModal() {
				return cmd
			}
		}
		return m.showNextDeferredModal()

	case ModalTypeDisconnect:
		if msg.SessionID != "" {
			session = m.getSessionByID(msg.SessionID)
		}
		if session == nil {
			m.PopScreen()
			return m.showNextDeferredModal()
		}
		if msg.ButtonClicked == "Disconnect" {
			return m.closeTab(session)
		}
		// Cancel - return to previous screen
		m.PopScreen()
		return m.showNextDeferredModal()

	case ModalTypePrivateMessage:
		if m.isShowingPrivateMessageModal() && m.modalScreen.sessionID != "" {
			if msg.SessionID != m.modalScreen.sessionID {
				return nil
			}
			session = m.getSessionByID(msg.SessionID)
		} else if msg.SessionID != "" {
			return nil
		}
		if session == nil {
			m.PopScreen()
			return m.showNextDeferredModal()
		}
		// Get and pop current message from stack
		if len(session.privateMessages) > 0 {
			current := session.privateMessages[len(session.privateMessages)-1]
			session.privateMessages = session.privateMessages[:len(session.privateMessages)-1]

			if msg.ButtonClicked == "Reply" {
				if index := m.getSessionIndex(session.ID); index >= 0 {
					_ = m.switchToSession(index)
				}
				// Reply button clicked - open compose screen with current message data
				var cmd tea.Cmd
				session.composeMessageScreen, cmd = NewComposeMessageScreen(
					current.UserID,
					current.From,
					current.Text,
					m,
				)
				session.composeMessageScreen.connection = current.connection
				m.PopScreen()
				m.PushScreen(ScreenComposeMessage)
				return cmd
			}
		}

		// Relinquish the shared modal slot after every dismissal. The unified
		// selector will redisplay a remaining active-session PM after any pending
		// agreement or global notice.
		m.PopScreen()
		return m.showNextDeferredModal()

	case ModalTypeChatInvite:
		return m.answerChatInvite(msg.SessionID, msg.ButtonClicked == "Join")

	case ModalTypeConfirm, ModalTypeQuit:
		dialog := m.modalScreen
		m.PopScreen()
		var cmd tea.Cmd
		if msg.ButtonClicked == dialog.buttons[1] {
			cmd = dialog.onConfirm()
		}
		return tea.Batch(cmd, m.showNextDeferredModal())

	case ModalTypeLeaveChat:
		chatID := m.modalScreen.chatID
		m.PopScreen()
		var cmd tea.Cmd
		if msg.ButtonClicked == "Leave" {
			cmd = m.leavePrivateChat(m.getSessionByID(msg.SessionID), chatID)
		}
		return tea.Batch(cmd, m.showNextDeferredModal())

	default:
		// Generic modal (errors, file info, etc.) - return to previous screen
		m.PopScreen()
		return m.showNextDeferredModal()
	}
}

// agreedTransaction accepts a 1.5+ server's agreement. It also gives the
// server our name, icon and options.
func (m *Model) agreedTransaction(session *ServerSession) hotline.Transaction {
	return hotline.NewTransaction(hotline.TranAgreed,
		hotline.NewField(hotline.FieldUserName, session.encoding.encode(m.prefs.Username)),
		hotline.NewField(hotline.FieldUserIconID, append([]byte(nil), m.prefs.IconBytes()...)),
		hotline.NewField(hotline.FieldUserFlags, []byte{0x00, 0x00}),
		hotline.NewField(hotline.FieldOptions, userOptions(m.prefs)),
	)
}
