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
	accountListMessage := msg.(accountListMsg)

	// If accounts screen is currently visible (or modal on top), just refresh it
	if (m.CurrentScreen() == ScreenAccounts || m.CurrentScreen() == ScreenModal) && session.accountsScreen != nil {
		session.accountsScreen.UpdateAccounts(accountListMessage.accounts)
		return m, nil
	}

	session.accountsScreen = NewAccountsScreen(accountListMessage.accounts, session.userAccess, m)
	m.PushScreen(ScreenAccounts)
	return m, nil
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
	m.modalScreen = NewModalScreen(ModalTypeGeneric, "Account Saved", "", []string{"Close"}, m)
	m.PushScreen(ScreenModal)
	return m, tea.Batch(m.modalScreen.Init(), m.refreshAccountList())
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
	m.modalScreen = NewModalScreen(ModalTypeGeneric, "Account Deleted", "", []string{"Close"}, m)
	m.PushScreen(ScreenModal)
	return m, tea.Batch(m.modalScreen.Init(), m.refreshAccountList())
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
