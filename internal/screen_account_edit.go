package internal

import (
	"fmt"
	"unicode/utf8"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/jhalter/hotline"
	"github.com/jhalter/mobius-hotline-client/internal/style"
	"golang.org/x/text/encoding/charmap"
)

// AccountEditCancelledMsg signals user cancelled account editing
type AccountEditCancelledMsg struct{}

// accountEditScreenKeyMap defines key bindings for the account edit screen
type accountEditScreenKeyMap struct {
	Enter  key.Binding
	Delete key.Binding
	Esc    key.Binding
}

func (k accountEditScreenKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Enter, k.Delete, k.Esc}
}

func (k accountEditScreenKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Enter, k.Delete, k.Esc},
	}
}

// AccountEditScreen is a full-screen view for editing a single user account
type AccountEditScreen struct {
	writingState

	width, height int

	// Account data
	isNewAccount   bool
	originalLogin  string // as the server sent it, maybe in Mac Roman
	shownLogin     string // the same as text
	editedLogin    string
	editedName     string
	editedPassword string
	// selectedPerms holds the selected permission bits of each category in
	// accessBitsByCategory, one slice per MultiSelect. Each MultiSelect
	// overwrites its bound slice with only its own selections, so the
	// categories must not share one.
	selectedPerms [][]hotline.Access

	// UI state
	form       *huh.Form
	fit        formFit // keeps the form inside the screen
	userAccess hotline.AccessBitmap
	help       help.Model
	keys       accountEditScreenKeyMap
}

// buildAccountForm creates a huh form for Login, Name, Password fields and permissions MultiSelects
func buildAccountForm(login, name, password *string, selectedPerms [][]hotline.Access, accessBits hotline.AccessBitmap) *huh.Form {
	fields := []huh.Field{
		huh.NewInput().
			Key("login").
			Title("Login").
			Value(login),

		huh.NewInput().
			Key("name").
			Title("Name").
			Value(name),

		huh.NewInput().
			Key("password").
			Title("Password").
			EchoMode(huh.EchoModePassword).
			Value(password),
	}

	// Add a MultiSelect for each permission category
	for i, category := range accessBitsByCategory {
		var permOptions []huh.Option[hotline.Access]
		for _, bit := range category.bits {
			opt := huh.NewOption(bit.name, bit.bit)
			if accessBits.IsSet(bit.bit) {
				opt = opt.Selected(true)
			}
			permOptions = append(permOptions, opt)
		}

		height := len(category.bits) + 1
		if height > 17 {
			height = 17
		}

		fields = append(fields,
			huh.NewMultiSelect[hotline.Access]().
				Key("perms_"+category.category).
				Title(category.category).
				Options(permOptions...).
				Value(&selectedPerms[i]).
				Height(height),
		)
	}

	return huh.NewForm(huh.NewGroup(fields...)).
		WithWidth(60).
		WithShowHelp(true).
		WithShowErrors(true).
		WithKeyMap(enterSubmitsKeyMap()).
		WithTheme(style.FormTheme)
}

// NewAccountEditScreen creates a new account edit screen
func NewAccountEditScreen(account *accountItem, userAccess hotline.AccessBitmap, m *Model) (*AccountEditScreen, tea.Cmd) {
	isNewAccount := account == nil
	canEdit := userAccess.IsSet(hotline.AccessModifyUser) || isNewAccount

	keys := accountEditScreenKeyMap{
		Enter: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "save"),
		),
		Delete: key.NewBinding(
			key.WithKeys("ctrl+d"),
			key.WithHelp("ctrl+d", "delete"),
		),
		Esc: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "cancel"),
		),
	}

	// Configure key availability based on permissions
	keys.Enter.SetEnabled(canEdit)
	keys.Delete.SetEnabled(!isNewAccount && userAccess.IsSet(hotline.AccessDeleteUser))

	screen := &AccountEditScreen{
		width:      m.width,
		height:     m.sessionScreenHeight(),
		userAccess: userAccess,
		help:       style.NewHelp(),
		keys:       keys,
	}

	var accessBits hotline.AccessBitmap
	if account != nil {
		// Editing existing account
		screen.isNewAccount = false
		screen.originalLogin = account.login
		screen.shownLogin = singleLineText(decodeHotlineText([]byte(account.login)))
		screen.editedLogin = screen.shownLogin
		screen.editedName = account.name
		screen.editedPassword = ""
		accessBits = account.access
	} else {
		// Creating new account
		screen.isNewAccount = true
		screen.editedLogin = ""
		screen.editedName = ""
		screen.editedPassword = ""
		accessBits = hotline.AccessBitmap{}
	}

	// Initialize selectedPerms from accessBits
	screen.selectedPerms = make([][]hotline.Access, len(accessBitsByCategory))
	for i, category := range accessBitsByCategory {
		screen.selectedPerms[i] = []hotline.Access{}
		for _, bit := range category.bits {
			if accessBits.IsSet(bit.bit) {
				screen.selectedPerms[i] = append(screen.selectedPerms[i], bit.bit)
			}
		}
	}

	// Build form with pointers to edited values. It is built at its full
	// height; fit then sizes it to the screen.
	screen.form = buildAccountForm(&screen.editedLogin, &screen.editedName, &screen.editedPassword,
		screen.selectedPerms, accessBits)

	cmd := screen.form.Init()
	screen.fit = newFormFit(screen.form, 60, 5)
	screen.form = screen.fit.apply(screen.form, screen.width, screen.height)
	return screen, cmd
}

// Init implements tea.Model
func (s *AccountEditScreen) Init() tea.Cmd {
	cmd := s.form.Init()
	return cmd
}

// Update handles messages and returns updated screen + commands
func (s *AccountEditScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.width = msg.Width
		s.height = msg.Height
		// Pass to form so it can adjust its internal layout
		form, cmd := s.form.Update(msg)
		if f, ok := form.(*huh.Form); ok {
			s.form = f
		}
		return s, cmd

	case tea.KeyPressMsg:
		return s.handleKeys(msg)
	}

	// Delegate other messages to the form
	form, cmd := s.form.Update(msg)
	if f, ok := form.(*huh.Form); ok {
		s.form = f
	}

	return s, cmd
}

// View renders the screen
func (s *AccountEditScreen) View() tea.View {
	var title string
	if s.isNewAccount {
		title = "New Account"
	} else {
		title = fmt.Sprintf("Edit Account: %s", singleLineText(decodeHotlineText([]byte(s.originalLogin))))
	}

	content := style.RenderSubscreen(s.width, s.height, s.sendingTitle(title),
		s.form.View()+"\n"+s.help.View(s.keys))
	return tea.NewView(content)
}

// SetSize updates dimensions
func (s *AccountEditScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	if s.form != nil {
		s.form = s.fit.apply(s.form, width, height)
	}
}

// handleKeys handles keyboard input
func (s *AccountEditScreen) handleKeys(msg tea.KeyPressMsg) (ScreenModel, tea.Cmd) {
	canEdit := s.userAccess.IsSet(hotline.AccessModifyUser) || s.isNewAccount

	// ESC always cancels
	if cmd, handled := s.intercept(msg, false, AccountEditCancelledMsg{}); handled {
		return s, cmd
	}

	// Enter always saves (when editable)
	if msg.String() == "enter" && canEdit {
		// Update form to commit current field value
		form, _ := s.form.Update(msg)
		if f, ok := form.(*huh.Form); ok {
			s.form = f
		}
		// Copy the values now: the command runs off the Update goroutine.
		// A non-empty password means it was changed for an existing account.
		save := AccountsSaveMsg{
			Login:           s.login(),
			OriginalLogin:   s.originalLogin,
			Name:            s.editedName,
			Password:        s.editedPassword,
			PasswordChanged: s.editedPassword != "",
			AccessBits:      s.selectedAccessBits(),
			IsNew:           s.isNewAccount,
		}
		return s, func() tea.Msg { return save }
	}

	// Delete account
	if msg.String() == "ctrl+d" {
		if !s.isNewAccount && s.userAccess.IsSet(hotline.AccessDeleteUser) {
			deleteMsg := AccountsDeleteMsg{Login: s.originalLogin}
			return s, func() tea.Msg { return deleteMsg }
		}
		return s, nil
	}

	// Delegate all other keys to the form
	form, cmd := s.form.Update(msg)
	if f, ok := form.(*huh.Form); ok {
		s.form = f
	}

	return s, cmd
}

// login is the login to save, in the server's own bytes unless it was changed.
func (s *AccountEditScreen) login() string {
	if !s.isNewAccount && s.editedLogin == s.shownLogin {
		return s.originalLogin
	}
	if !utf8.ValidString(s.originalLogin) {
		if encoded, err := charmap.Macintosh.NewEncoder().String(s.editedLogin); err == nil {
			return encoded
		}
	}
	return s.editedLogin
}

// selectedAccessBits combines the selections of every permission category.
func (s *AccountEditScreen) selectedAccessBits() hotline.AccessBitmap {
	accessBits := hotline.AccessBitmap{}
	for _, category := range s.selectedPerms {
		for _, bit := range category {
			accessBits.Set(bit)
		}
	}
	return accessBits
}

// restyle takes on the current theme after it changes.
func (s *AccountEditScreen) restyle() {
	if s.form != nil {
		s.form = s.form.WithTheme(style.FormTheme)
	}
	s.help.Styles = style.HelpStyles
}
