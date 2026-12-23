package internal

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"slices"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/jhalter/hotline"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// Messages sent from AccountsScreen to parent

// AccountsCancelledMsg signals user wants to close accounts screen
type AccountsCancelledMsg struct{}

// AccountsSaveMsg signals user wants to save account changes
type AccountsSaveMsg struct {
	Login           string
	OriginalLogin   string // the login the account has now; "" for a new one
	Name            string
	Password        string
	PasswordChanged bool
	AccessBits      hotline.AccessBitmap
	IsNew           bool
}

// AccountsDeleteMsg signals user wants to delete an account
type AccountsDeleteMsg struct {
	Login string
}

// AccountEditRequestMsg signals user wants to edit an existing account
type AccountEditRequestMsg struct {
	Account accountItem
}

// AccountNewRequestMsg signals user wants to create a new account
type AccountNewRequestMsg struct{}

// Access bit definitions organized by category
var accessBitsByCategory = []struct {
	category string
	bits     []accessBitInfo
}{
	{
		category: "File System Maintenance",
		bits: []accessBitInfo{
			{hotline.AccessDeleteFile, "Delete Files"},
			{hotline.AccessUploadFile, "Upload Files"},
			{hotline.AccessDownloadFile, "Download Files"},
			{hotline.AccessRenameFile, "Rename Files"},
			{hotline.AccessMoveFile, "Move Files"},
			{hotline.AccessCreateFolder, "Create Folders"},
			{hotline.AccessDeleteFolder, "Delete Folders"},
			{hotline.AccessRenameFolder, "Rename Folders"},
			{hotline.AccessMoveFolder, "Move Folders"},
			{hotline.AccessUploadAnywhere, "Upload Anywhere"},
			{hotline.AccessSetFileComment, "Comment Files"},
			{hotline.AccessSetFolderComment, "Comment Folders"},
			{hotline.AccessViewDropBoxes, "View Drop Boxes"},
			{hotline.AccessMakeAlias, "Make Aliases"},
			{hotline.AccessUploadFolder, "Upload Folders"},
			{hotline.AccessDownloadFolder, "Download Folders"},
		},
	},
	{
		category: "Chat",
		bits: []accessBitInfo{
			{hotline.AccessReadChat, "Read Chat"},
			{hotline.AccessSendChat, "Send Chat"},
			{hotline.AccessOpenChat, "Initiate Private Chat"},
		},
	},
	{
		category: "User Maintenance",
		bits: []accessBitInfo{
			{hotline.AccessCreateUser, "Create Accounts"},
			{hotline.AccessDeleteUser, "Delete Accounts"},
			{hotline.AccessOpenUser, "Read Accounts"},
			{hotline.AccessModifyUser, "Modify Accounts"},
			{hotline.AccessDisconUser, "Disconnect Users"},
			{hotline.AccessCannotBeDiscon, "Cannot Be Disconnected"},
			{hotline.AccessGetClientInfo, "Get User Info"},
		},
	},
	{
		category: "News",
		bits: []accessBitInfo{
			{hotline.AccessNewsReadArt, "Read Articles"},
			{hotline.AccessNewsPostArt, "Post Articles"},
			{hotline.AccessNewsDeleteArt, "Delete Articles"},
			{hotline.AccessNewsCreateCat, "Create Categories"},
			{hotline.AccessNewsDeleteCat, "Delete Categories"},
			{hotline.AccessNewsCreateFldr, "Create Bundles"},
			{hotline.AccessNewsDeleteFldr, "Delete Bundles"},
		},
	},
	{
		category: "Messaging",
		bits: []accessBitInfo{
			{hotline.AccessBroadcast, "Broadcast"},
			{hotline.AccessSendPrivMsg, "Send Messages"},
		},
	},
	{
		category: "Miscellaneous",
		bits: []accessBitInfo{
			{hotline.AccessAnyName, "Use Any Name"},
			{hotline.AccessNoAgreement, "No Agreement"},
		},
	},
}

// accountsScreenKeyMap defines key bindings for the accounts screen
type accountsScreenKeyMap struct {
	New   key.Binding
	Enter key.Binding
	Esc   key.Binding
}

func (k accountsScreenKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.New, k.Enter, k.Esc, moreHelpBinding}
}

func (k accountsScreenKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{accountsNavigateBinding, accountsFilterBinding},
		{k.New, k.Enter, k.Esc, lessHelpBinding},
	}
}

var (
	accountsNavigateBinding = key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑/↓", "navigate"))
	accountsFilterBinding   = key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter"))
)

// AccountsScreen is a self-contained BubbleTea model for managing user accounts
type AccountsScreen struct {
	panelState

	// Bubble Tea components
	list list.Model

	// Screen dimensions
	width, height int

	// Screen-specific state
	allAccounts []accountItem // Complete account dataset

	// User permissions
	userAccess hotline.AccessBitmap

	// Help system
	help help.Model
	keys accountsScreenKeyMap
}

// NewAccountsScreen creates a new accounts screen with the given account list
func NewAccountsScreen(accounts []accountItem, userAccess hotline.AccessBitmap, m *Model) *AccountsScreen {
	slices.SortFunc(accounts, func(a, b accountItem) int {
		return cmp.Compare(strings.ToLower(a.name), strings.ToLower(b.name))
	})

	items := make([]list.Item, len(accounts))
	for i, acct := range accounts {
		items[i] = acct
	}

	l := list.New(items, newAccountDelegate(), m.width-8, m.sessionScreenHeight()-10)
	style.StyleList(&l)
	l.SetShowTitle(false)
	l.SetFilteringEnabled(true)
	l.SetShowStatusBar(false)
	l.SetShowHelp(false)
	l.DisableQuitKeybindings()

	keys := accountsScreenKeyMap{
		New: key.NewBinding(
			key.WithKeys("n"),
			key.WithHelp("n", "new account"),
		),
		Enter: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "view/edit"),
		),
		Esc: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "close"),
		),
	}

	// Configure key availability based on permissions
	keys.New.SetEnabled(userAccess.IsSet(hotline.AccessCreateUser))

	return &AccountsScreen{
		list:        l,
		width:       m.width,
		height:      m.sessionScreenHeight(),
		allAccounts: accounts,
		userAccess:  userAccess,
		help:        style.NewHelp(),
		keys:        keys,
	}
}

func newAccountDelegate() columnDelegate {
	return newColumnDelegate([]listColumn{
		{Title: "Login", Width: 20},
		{Title: "Name"},
		{Title: "Password", Width: 8},
	})
}

// Init implements tea.Model
func (s *AccountsScreen) Init() tea.Cmd {
	return nil
}

// Update handles messages and returns updated screen + commands
func (s *AccountsScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.SetSize(msg.Width, msg.Height)
		return s, nil

	case tea.KeyPressMsg:
		return s.handleKeys(msg)
	}

	// Delegate to list component
	var cmd tea.Cmd
	s.list, cmd = s.list.Update(msg)
	return s, cmd
}

// View renders the screen
func (s *AccountsScreen) View() tea.View {
	content := style.RenderSubscreen(s.width, s.height, s.loadingTitle("Accounts"),
		lipgloss.JoinVertical(
			lipgloss.Left,
			newAccountDelegate().Header(s.list.Width()),
			s.body(s.list.View(), ""),
			" ",
			lipgloss.JoinHorizontal(
				lipgloss.Left,
				s.help.View(s.keys),
			),
		),
	)
	return tea.NewView(content)
}

// SetSize updates dimensions
func (s *AccountsScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	s.list.SetSize(width-8, height-10)
}

// UpdateAccounts refreshes the account list with new data
func (s *AccountsScreen) UpdateAccounts(accounts []accountItem) {
	slices.SortFunc(accounts, func(a, b accountItem) int {
		return cmp.Compare(strings.ToLower(a.name), strings.ToLower(b.name))
	})

	items := make([]list.Item, len(accounts))
	for i, acct := range accounts {
		items[i] = acct
	}
	setListItems(&s.list, items)
	s.allAccounts = accounts
	s.fill()
}

// handleKeys handles keyboard input
func (s *AccountsScreen) handleKeys(msg tea.KeyPressMsg) (ScreenModel, tea.Cmd) {
	if listOwnsKey(s.list, msg) {
		var cmd tea.Cmd
		s.list, cmd = s.list.Update(msg)
		return s, cmd
	}
	switch msg.String() {
	case "n":
		if s.userAccess.IsSet(hotline.AccessCreateUser) {
			return s, func() tea.Msg { return AccountNewRequestMsg{} }
		}
	case "enter":
		if item, ok := s.list.SelectedItem().(accountItem); ok {
			return s, func() tea.Msg { return AccountEditRequestMsg{Account: item} }
		}
	case "?":
		s.help.ShowAll = !s.help.ShowAll
		return s, nil
	case "esc":
		return s, func() tea.Msg { return AccountsCancelledMsg{} }
	default:
		var cmd tea.Cmd
		s.list, cmd = s.list.Update(msg)
		return s, cmd
	}
	return s, nil
}

// HandleListUsers handles the transaction response for listing user accounts
func (m *Model) HandleListUsers(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if m.checkPanelRefused(ctx, t) {
		return nil, nil
	}

	var accounts []accountItem

	// Each FieldData contains one account
	for i, field := range t.Fields {
		if field.Type != hotline.FieldData {
			continue
		}
		if len(field.Data) < 2 {
			m.logger.Warn("Skipping malformed account data", "size", len(field.Data))
			continue
		}

		var acct accountItem
		acct.index = i

		// Parse sub-fields from FieldData using scanner
		scanner := bufio.NewScanner(bytes.NewReader(field.Data[2:]))
		scanner.Split(hotline.FieldScanner)

		fieldCount := int(binary.BigEndian.Uint16(field.Data[0:2]))

		// Read each sub-field. A record that ends early, or holds a field that cannot be read,
		// is skipped rather than listed with what was read of it.
		complete := true
		for j := 0; j < fieldCount; j++ {
			if !scanner.Scan() {
				m.logger.Warn("Skipping truncated account data", "fields", fieldCount, "read", j, "err", scanner.Err())
				complete = false
				break
			}

			var subField hotline.Field
			if err := subField.UnmarshalBinary(scanner.Bytes()); err != nil {
				m.logger.Error("Error reading sub-field", "err", err)
				complete = false
				break
			}

			switch subField.Type {
			case hotline.FieldUserLogin:
				acct.login = string(hotline.Obfuscate(subField.Data))
			case hotline.FieldUserName:
				acct.name = hotlineText(subField.Data)
			case hotline.FieldUserAccess:
				if len(subField.Data) >= 8 {
					copy(acct.access[:], subField.Data)
				}
			case hotline.FieldUserPassword:
				acct.hasPass = len(subField.Data) > 0
			}
		}
		if !complete {
			continue
		}

		accounts = append(accounts, acct)
	}

	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       accountListMsg{txID: t.ID, accounts: accounts},
	})
	return res, err
}

// accountUpdate is the request that creates or changes an account.
func accountUpdate(msg AccountsSaveMsg) hotline.Transaction {
	var subFields []hotline.Field
	// To rename an account, the server needs its old login too. Without it,
	// the new login makes a second account.
	if !msg.IsNew && msg.OriginalLogin != "" && msg.OriginalLogin != msg.Login {
		subFields = append(subFields,
			hotline.NewField(hotline.FieldData, hotline.Obfuscate([]byte(msg.OriginalLogin))))
	}
	subFields = append(subFields,
		hotline.NewField(hotline.FieldUserLogin, hotline.Obfuscate([]byte(msg.Login))),
		hotline.NewField(hotline.FieldUserName, []byte(msg.Name)),
		hotline.NewField(hotline.FieldUserAccess, msg.AccessBits[:]),
	)

	// An account sent without the password field has no password. A single
	// zero byte leaves the password of an existing account as it is, but
	// would become the password of a new one.
	switch {
	case msg.Password != "":
		subFields = append(subFields,
			hotline.NewField(hotline.FieldUserPassword, []byte(msg.Password)))
	case !msg.PasswordChanged && !msg.IsNew:
		subFields = append(subFields,
			hotline.NewField(hotline.FieldUserPassword, []byte{0}))
	}

	fieldData := binary.BigEndian.AppendUint16(nil, uint16(len(subFields)))
	for _, field := range subFields {
		b, _ := field.MarshalBinary()
		fieldData = append(fieldData, b...)
	}
	return hotline.NewTransaction(hotline.TranUpdateUser, hotline.NewField(hotline.FieldData, fieldData))
}

// submitAccountChanges saves the account on the session's server.
func (m *Model) submitAccountChanges(session *ServerSession, msg AccountsSaveMsg) tea.Cmd {
	return m.submit(session, accountUpdate(msg), "save the account", submission{
		screen:  ScreenAccountEdit,
		success: "Account saved",
		list:    ScreenAccounts,
		refresh: func() tea.Cmd { return m.requestAccountList(session, "refresh account list") },
	})
}

// deleteAccount deletes the account from the session's server.
func (m *Model) deleteAccount(session *ServerSession, login string) tea.Cmd {
	t := hotline.NewTransaction(hotline.TranDeleteUser,
		hotline.NewField(hotline.FieldUserLogin, hotline.Obfuscate([]byte(login))),
	)
	return m.submit(session, t, "delete the account", submission{
		screen:  ScreenAccountEdit,
		success: "Account deleted",
		list:    ScreenAccounts,
		refresh: func() tea.Cmd { return m.requestAccountList(session, "refresh account list") },
	})
}

func (m *Model) requestAccountList(session *ServerSession, action string) tea.Cmd {
	return m.requestPanel(session, ScreenAccounts, hotline.NewTransaction(hotline.TranListUsers), nil, action)
}

// restyle takes on the current theme after it changes.
func (s *AccountsScreen) restyle() {
	style.StyleList(&s.list)
	s.help.Styles = style.HelpStyles
}
