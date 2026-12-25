package internal

import (
	"errors"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/jhalter/hotline"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// JoinServerMode represents the mode the join server screen is in
type JoinServerMode int

// joinServerKeyMap defines the keybindings for the join server screen
type joinServerKeyMap struct {
	Tab    key.Binding
	Enter  key.Binding
	Escape key.Binding
}

func (k joinServerKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Tab, k.Enter, k.Escape}
}

func (k joinServerKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.Tab, k.Enter, k.Escape}}
}

func newJoinServerKeyMap() joinServerKeyMap {
	return joinServerKeyMap{
		Tab:    key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next")),
		Enter:  key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "connect")),
		Escape: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
	}
}

const (
	JoinServerModeConnect JoinServerMode = iota
	JoinServerModeEditBookmark
	JoinServerModeCreateBookmark
)

// Messages sent from JoinServerScreen to parent
type JoinServerConnectMsg struct {
	Name     string
	Addr     string
	Login    string
	Password string
	TLS      bool
	UTF8     bool // see Bookmark
	Save     bool // Save as bookmark
}

type JoinServerBookmarkSavedMsg struct {
	Name     string
	Addr     string
	Login    string
	Password string
	TLS      bool
	UTF8     bool     // see Bookmark
	Index    int      // Index of bookmark being edited
	Original Bookmark // The bookmark as it was
}

type JoinServerBookmarkCreatedMsg struct {
	Name     string
	Addr     string
	Login    string
	Password string
	TLS      bool
	UTF8     bool // see Bookmark
}

type JoinServerCancelledMsg struct{}

// JoinServerScreen is a self-contained BubbleTea model for the join server form
type JoinServerScreen struct {
	form                 *huh.Form
	fit                  formFit // keeps the form inside the screen
	mode                 JoinServerMode
	editingBookmarkIndex int
	editingBookmark      Bookmark        // as it was
	opened               *joinFormValues // what the form was opened with
	width, height        int
	help                 help.Model
	keys                 joinServerKeyMap

	// Form field values (bound to form inputs)
	name         string
	server       string
	login        string
	password     string
	useTLS       bool
	utf8         bool
	saveBookmark bool
}

// joinFormValues is what the user can change in the form.
type joinFormValues struct {
	name, server, login, password string
	useTLS, utf8, saveBookmark    bool
}

func (s *JoinServerScreen) values() joinFormValues {
	return joinFormValues{s.name, s.server, s.login, s.password, s.useTLS, s.utf8, s.saveBookmark}
}

// changed reports whether the user has changed anything in the form.
func (s *JoinServerScreen) changed() bool {
	return s != nil && s.opened != nil && *s.opened != s.values()
}

// enterSubmitsKeyMap creates a keymap where Enter submits the form immediately
// instead of tabbing through fields.
func enterSubmitsKeyMap() *huh.KeyMap {
	km := newFormKeyMap()
	// Remove enter from Next so it only navigates with tab
	km.Input.Next = key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next"))
	km.Confirm.Next = key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next"))
	// Add enter to submit so it shows in help
	km.Input.Submit = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "connect"))
	km.Confirm.Submit = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "connect"))
	return km
}

// validateServerAddress refuses a blank address, which would connect to this
// computer.
func validateServerAddress(addr string) error {
	if strings.TrimSpace(addr) == "" {
		return errors.New("enter a server address")
	}
	return nil
}

// newTextEncodingField asks how to send text to the server.
func newTextEncodingField(utf8 *bool) huh.Field {
	return newFormConfirm().
		Key("encoding").
		Title("Text Encoding").
		Affirmative("UTF-8").
		Negative("Mac Roman").
		Value(utf8)
}

// buildJoinServerForm creates a Huh form based on the mode and initial values
func buildJoinServerForm(mode JoinServerMode, name, server, login, password *string, useTLS, utf8, saveBookmark *bool) *huh.Form {
	var groups []*huh.Group

	if mode == JoinServerModeEditBookmark || mode == JoinServerModeCreateBookmark {
		// Edit/Create mode: name, server, login, password, TLS
		groups = append(groups, huh.NewGroup(
			huh.NewInput().
				Key("name").
				Title("Name").
				Placeholder("Bookmark Name").
				Value(name),

			huh.NewInput().
				Key("server").
				Title("Server").
				Placeholder("hostname:port").
				Value(server).
				Validate(validateServerAddress),

			huh.NewInput().
				Key("login").
				Title("Login").
				Placeholder("guest").
				Value(login),

			huh.NewInput().
				Key("password").
				Title("Password").
				Placeholder("password").
				EchoMode(huh.EchoModePassword).
				Value(password),

			newFormConfirm().
				Key("tls").
				Title("Use TLS").
				Affirmative("Yes").
				Negative("No").
				Value(useTLS),

			newTextEncodingField(utf8),
		))
	} else {
		// Connect mode: server, login, password, TLS, Save
		groups = append(groups, huh.NewGroup(
			huh.NewInput().
				Key("server").
				Title("Server").
				Placeholder("server:port").
				Value(server).
				Validate(validateServerAddress),

			huh.NewInput().
				Key("login").
				Title("Login").
				Placeholder("guest").
				Value(login),

			huh.NewInput().
				Key("password").
				Title("Password").
				Placeholder("password").
				EchoMode(huh.EchoModePassword).
				Value(password),

			newFormConfirm().
				Key("tls").
				Title("Use TLS").
				Affirmative("Yes").
				Negative("No").
				Value(useTLS),

			newTextEncodingField(utf8),

			newFormConfirm().
				Key("save").
				Title("Save as Bookmark").
				Affirmative("Yes").
				Negative("No").
				Value(saveBookmark),
		))
	}

	return huh.NewForm(groups...).
		WithWidth(50).
		WithShowHelp(false).
		WithShowErrors(true).
		WithKeyMap(enterSubmitsKeyMap()).
		WithTheme(style.FormTheme)
}

// NewJoinServerScreen creates a new join server screen for connecting to a server
func NewJoinServerScreen(m *Model) (*JoinServerScreen, tea.Cmd) {
	screen := &JoinServerScreen{
		mode:                 JoinServerModeConnect,
		editingBookmarkIndex: -1,
		width:                m.width,
		height:               m.height,
		help:                 style.NewHelp(),
		keys:                 newJoinServerKeyMap(),
	}

	return screen, screen.buildForm()
}

// NewJoinServerScreenForConnect creates a new screen pre-populated for connecting
func NewJoinServerScreenForConnect(server Bookmark, m *Model) (*JoinServerScreen, tea.Cmd) {
	screen := &JoinServerScreen{
		mode:                 JoinServerModeConnect,
		editingBookmarkIndex: -1,
		width:                m.width,
		height:               m.height,
		help:                 style.NewHelp(),
		keys:                 newJoinServerKeyMap(),
		name:                 server.Name,
		server:               server.Addr,
		login:                server.Login,
		password:             server.Password,
		useTLS:               server.TLS,
		utf8:                 server.UTF8,
	}

	return screen, screen.buildForm()
}

// NewJoinServerScreenForEdit creates a new screen for editing a bookmark
func NewJoinServerScreenForEdit(bm Bookmark, index int, m *Model) (*JoinServerScreen, tea.Cmd) {
	screen := &JoinServerScreen{
		mode:                 JoinServerModeEditBookmark,
		editingBookmarkIndex: index,
		editingBookmark:      bm,
		width:                m.width,
		height:               m.height,
		help:                 style.NewHelp(),
		keys:                 newJoinServerKeyMap(),
		name:                 bm.Name,
		server:               bm.Addr,
		login:                bm.Login,
		password:             bm.Password,
		useTLS:               bm.TLS,
		utf8:                 bm.UTF8,
	}

	return screen, screen.buildForm()
}

// NewJoinServerScreenForCreate creates a new screen for creating a bookmark
func NewJoinServerScreenForCreate(m *Model) (*JoinServerScreen, tea.Cmd) {
	screen := &JoinServerScreen{
		mode:                 JoinServerModeCreateBookmark,
		editingBookmarkIndex: -1,
		width:                m.width,
		height:               m.height,
		help:                 style.NewHelp(),
		keys:                 newJoinServerKeyMap(),
	}

	return screen, screen.buildForm()
}

// Init implements tea.Model
func (s *JoinServerScreen) Init() tea.Cmd {
	cmd := s.form.Init()
	return cmd
}

// Update implements ScreenModel
func (s *JoinServerScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.SetSize(msg.Width, msg.Height)
		return s, nil

	case tea.KeyPressMsg:
		switch msg.String() {
		case "esc":
			return s, func() tea.Msg { return JoinServerCancelledMsg{} }
		case "enter":
			if validateServerAddress(s.server) != nil {
				s.showMissingServer()
				return s, nil
			}
			// First update the form to commit the current field's value
			form, _ := s.form.Update(msg)
			if f, ok := form.(*huh.Form); ok {
				s.form = f
			}
			// Then submit the form immediately
			s.form.NextGroup()
			if s.form.State == huh.StateCompleted {
				return s, s.submit()
			}
			return s, nil
		}
	}

	// Update the form
	hadError := len(s.form.Errors()) > 0
	form, cmd := s.form.Update(msg)
	if f, ok := form.(*huh.Form); ok {
		s.form = f
	}
	if hadError != (len(s.form.Errors()) > 0) {
		s.form = s.fit.apply(s.form, s.width, s.height) // the error takes a row
	}

	// Check if form is complete
	if s.form.State == huh.StateCompleted {
		return s, s.submit()
	}

	return s, cmd
}

// showMissingServer moves to the server field with its error shown. Huh
// validates a field only as it is left, so this leaves it and comes back.
func (s *JoinServerScreen) showMissingServer() {
	if s.form.GetFocusedField().GetKey() == "name" {
		s.form.NextField()
	}
	for s.form.GetFocusedField().GetKey() != "server" {
		s.form.PrevField()
	}
	s.form.NextField()
	s.form.PrevField()
	s.form = s.fit.apply(s.form, s.width, s.height) // the error takes a row
}

// buildForm makes the form, showing the screen's current values.
func (s *JoinServerScreen) buildForm() tea.Cmd {
	if s.opened == nil {
		opened := s.values()
		s.opened = &opened
	}
	s.form = buildJoinServerForm(s.mode, &s.name, &s.server, &s.login, &s.password, &s.useTLS, &s.utf8, &s.saveBookmark)
	cmd := s.form.Init()
	s.fit = newFormFit(s.form, 50, 6)
	s.form = s.fit.apply(s.form, s.width, s.height)
	return cmd
}

// submit sends what was entered and makes the form anew. Huh draws nothing
// for a form once it is submitted, and the user comes back to this one if
// connecting or saving fails.
func (s *JoinServerScreen) submit() tea.Cmd {
	cmd := s.handleSubmit()
	_ = s.buildForm() // only starts the cursor blinking
	return cmd
}

// handleSubmit processes the form submission
func (s *JoinServerScreen) handleSubmit() tea.Cmd {
	// Read values from struct fields (bound to form inputs)
	name := s.name
	addr := strings.TrimSpace(s.server)
	login := s.login
	if login == "" {
		login = hotline.GuestAccount
	}
	password := s.password
	useTLS, utf8 := s.useTLS, s.utf8
	saveBookmark := s.saveBookmark

	switch s.mode {
	case JoinServerModeEditBookmark:
		index, original := s.editingBookmarkIndex, s.editingBookmark
		return func() tea.Msg {
			return JoinServerBookmarkSavedMsg{
				Name:     name,
				Addr:     addr,
				Login:    login,
				Password: password,
				TLS:      useTLS,
				UTF8:     utf8,
				Index:    index,
				Original: original,
			}
		}

	case JoinServerModeCreateBookmark:
		return func() tea.Msg {
			return JoinServerBookmarkCreatedMsg{
				Name:     name,
				Addr:     addr,
				Login:    login,
				Password: password,
				TLS:      useTLS,
				UTF8:     utf8,
			}
		}

	default:
		// Connect mode
		return func() tea.Msg {
			return JoinServerConnectMsg{
				Name:     name,
				Addr:     addr,
				Login:    login,
				Password: password,
				TLS:      useTLS,
				UTF8:     utf8,
				Save:     saveBookmark,
			}
		}
	}
}

// View implements ScreenModel
func (s *JoinServerScreen) View() tea.View {
	var title string
	switch s.mode {
	case JoinServerModeEditBookmark:
		title = "Edit Bookmark"
	case JoinServerModeCreateBookmark:
		title = "New Bookmark"
	default:
		title = "Connect to Server"
	}

	content := lipgloss.JoinVertical(
		lipgloss.Left,
		s.form.View(),
		"",
		s.help.View(s.keys),
	)

	return tea.NewView(style.RenderSubscreen(s.width, s.height, title, content))
}

// SetSize updates the screen dimensions
func (s *JoinServerScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	if s.form != nil {
		s.form = s.fit.apply(s.form, width, height)
	}
}

// restyle takes on the current theme after it changes.
func (s *JoinServerScreen) restyle() {
	if s.form != nil {
		s.form = s.form.WithTheme(style.FormTheme)
	}
	s.help.Styles = style.HelpStyles
}
