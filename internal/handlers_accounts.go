package internal

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/mobius/hotline"
)

func (m *Model) handleAccountListMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	m.reduceAccountListMessage(session, msg.(accountListMsg))
	return m, nil
}

func (m *Model) reduceAccountListMessage(session *ServerSession, accountListMessage accountListMsg) {
	if session == nil {
		return
	}

	if session == m.activeSession() {
		// Refresh the session-owned screen in place even when the root history is
		// showing a global overlay or only its generic server marker.
		if session.CurrentScreen() == ScreenAccounts && session.accountsScreen != nil {
			session.accountsScreen.UpdateAccounts(accountListMessage.accounts)
			return
		}

		session.accountsScreen = NewAccountsScreen(accountListMessage.accounts, session.userAccess, m)
		m.routeSessionResponseScreen(session, ScreenAccounts)
		return
	}

	if session.accountsScreen != nil && session.CurrentScreen() == ScreenAccounts {
		session.accountsScreen.UpdateAccounts(accountListMessage.accounts)
	} else {
		session.accountsScreen = NewAccountsScreen(accountListMessage.accounts, session.userAccess, m)
		m.routeSessionResponseScreen(session, ScreenAccounts)
	}
	session.hasUnreadActivity = true
}

func (m *Model) handleServerOpenAccountsMsg() {
	session := m.activeSession()
	if session == nil {
		return
	}
	// Request user accounts list
	if err := session.hlClient.Send(hotline.NewTransaction(hotline.TranListUsers, [2]byte{})); err != nil {
		m.logger.Error("Error requesting account list", "err", err)
	}
}

// AccountsScreen message handlers

func (m *Model) handleAccountEditRequestMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	editMsg := msg.(AccountEditRequestMsg)
	var cmd tea.Cmd
	session.accountEditScreen, cmd = NewAccountEditScreen(&editMsg.Account, session.userAccess, m)
	m.PushScreen(ScreenAccountEdit)
	return m, cmd
}

func (m *Model) handleAccountNewRequestMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	session := m.activeSession()
	if session == nil {
		return m, nil
	}
	var cmd tea.Cmd
	session.accountEditScreen, cmd = NewAccountEditScreen(nil, session.userAccess, m)
	m.PushScreen(ScreenAccountEdit)
	return m, cmd
}

func (m *Model) handleAccountEditCancelledMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.PopScreen()
	return m, nil
}

func (m *Model) handleAccountsSaveMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	saveMsg := msg.(AccountsSaveMsg)
	session := m.activeSession()
	if session == nil {
		return m, func() tea.Msg { return errorMsg{text: "No active server connection"} }
	}
	m.PopScreen()
	return m, m.submitAccountChanges(session.hlClient, saveMsg)
}

func (m *Model) handleAccountSaveSuccessMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	modalCmd := m.showOrDeferGlobalModal(ModalTypeGeneric, "Account Saved", "", []string{"Close"})
	return m, tea.Batch(modalCmd, m.refreshAccountList())
}

func (m *Model) handleAccountsDeleteMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	deleteMsg := msg.(AccountsDeleteMsg)
	session := m.activeSession()
	if session == nil {
		return m, func() tea.Msg { return errorMsg{text: "No active server connection"} }
	}
	m.PopScreen()
	return m, m.deleteAccount(session.hlClient, deleteMsg.Login)
}

func (m *Model) handleAccountDeleteSuccessMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	modalCmd := m.showOrDeferGlobalModal(ModalTypeGeneric, "Account Deleted", "", []string{"Close"})
	return m, tea.Batch(modalCmd, m.refreshAccountList())
}

func (m *Model) refreshAccountList() tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	client := session.hlClient
	return func() tea.Msg {
		if err := client.Send(hotline.NewTransaction(hotline.TranListUsers, [2]byte{})); err != nil {
			m.logger.Error("Error refreshing account list", "err", err)
			return errorMsg{text: fmt.Sprintf("Error refreshing account list: %v", err)}
		}
		return nil
	}
}
