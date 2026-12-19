package internal

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/jhalter/mobius-hotline-client/internal/style"
	"github.com/muesli/reflow/wordwrap"
)

// ModalType identifies the type of modal for proper handling
type ModalType int

const (
	ModalTypeGeneric ModalType = iota
	ModalTypePrivateMessage
	ModalTypeAgreement
	ModalTypeDisconnect
	ModalTypeError
)

// Messages sent from ModalScreen to parent
type ModalCancelledMsg struct {
	SessionID  string
	ModalToken uint64
}

type ModalButtonClickedMsg struct {
	Title          string    // Modal title for context
	ButtonClicked  string    // Which button was clicked
	Type           ModalType // Modal type for proper handling
	SessionID      string    // Originating session for session-bound modals
	AgreementToken uint64    // Identity of the agreement that produced this action
	ModalToken     uint64    // Identity of the modal presentation that produced this action
}

// ModalScreen encapsulates the modal dialog component
type ModalScreen struct {
	// Bubble Tea components
	form *huh.Form

	// Screen dimensions
	width, height int

	// Modal state
	modalType      ModalType
	title          string
	content        string
	buttons        []string
	sessionID      string
	agreementToken uint64
	modalToken     uint64
	errorText      string
}

// NewModalScreen creates a new modal screen instance
func NewModalScreen(modalType ModalType, title, content string, buttons []string, m *Model) *ModalScreen {
	if len(buttons) == 0 {
		buttons = []string{"OK"}
	}

	m.nextModalToken++
	s := &ModalScreen{
		modalType:  modalType,
		title:      title,
		content:    content,
		buttons:    buttons,
		width:      m.width,
		height:     m.height,
		modalToken: m.nextModalToken,
	}

	s.initForm()
	return s
}

// initForm creates the huh form for the modal buttons
func (s *ModalScreen) initForm() {
	var confirmField *huh.Confirm
	if len(s.buttons) == 1 {
		// Single button modal - just shows one button (always returns true)
		confirmed := true
		confirmField = huh.NewConfirm().
			Key("confirm").
			Value(&confirmed).
			Affirmative(s.buttons[0]).
			Negative("")
	} else if len(s.buttons) >= 2 {
		// Two button modal - second button is affirmative (default), first is negative
		confirmField = huh.NewConfirm().
			Key("confirm").
			Value(func() *bool { t := true; return &t }()).
			Affirmative(s.buttons[1]).
			Negative(s.buttons[0])
	}

	// Get default key map and add Tab to toggle binding
	keyMap := huh.NewDefaultKeyMap()
	keyMap.Confirm.Toggle.SetKeys("left", "right", "h", "l", "tab")

	// Create custom theme function that modifies the base theme
	modalTheme := huh.ThemeFunc(func(isDark bool) *huh.Styles {
		styles := style.FormTheme.Theme(isDark)
		styles.Focused.Base = styles.Focused.Base.
			UnsetBorderLeft().
			UnsetBorderStyle()
		return styles
	})

	s.form = huh.NewForm(
		huh.NewGroup(confirmField),
	).
		WithWidth(60).
		WithShowHelp(false).
		WithShowErrors(false).
		WithKeyMap(keyMap).
		WithTheme(modalTheme)
}

// Init returns initial commands
func (s *ModalScreen) Init() tea.Cmd {
	if s.form != nil {
		cmd := s.form.Init()
		return cmd
	}
	return nil
}

// Update handles messages and returns updated screen + commands
func (s *ModalScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.SetSize(msg.Width, msg.Height)
		return s, nil

	case tea.KeyPressMsg:
		return s.handleKeys(msg)

	case tea.MouseClickMsg:
		// The root model sends clicks in the dialog's own coordinates.
		if i, ok := labelAt(s.View().Content, msg.X, msg.Y, 2, s.buttons...); ok {
			return s, s.buttonClicked(s.buttons[i])
		}
		return s, nil
	}

	// Delegate to form component
	if s.form != nil {
		form, cmd := s.form.Update(msg)
		if f, ok := form.(*huh.Form); ok {
			s.form = f
		}

		// Check if form is complete
		if s.form.State == huh.StateCompleted {
			return s, s.handleFormComplete()
		}

		return s, cmd
	}

	return s, nil
}

// handleKeys handles keyboard input
func (s *ModalScreen) handleKeys(msg tea.KeyPressMsg) (ScreenModel, tea.Cmd) {
	switch msg.String() {
	case "esc":
		sessionID := s.sessionID
		modalToken := s.modalToken
		return s, func() tea.Msg { return ModalCancelledMsg{SessionID: sessionID, ModalToken: modalToken} }
	}

	// Pass to form component
	if s.form != nil {
		form, cmd := s.form.Update(msg)
		if f, ok := form.(*huh.Form); ok {
			s.form = f
		}

		// Check if form is complete after key handling
		if s.form.State == huh.StateCompleted {
			return s, s.handleFormComplete()
		}

		return s, cmd
	}

	return s, nil
}

// handleFormComplete processes form completion and sends appropriate message
func (s *ModalScreen) handleFormComplete() tea.Cmd {
	// Get boolean from Confirm field and map to button label
	confirmed := s.form.GetBool("confirm")

	var buttonClicked string
	if confirmed {
		buttonClicked = s.buttons[len(s.buttons)-1] // Affirmative is last button
	} else if len(s.buttons) > 1 {
		buttonClicked = s.buttons[0] // Negative is first button
	}

	return s.buttonClicked(buttonClicked)
}

// buttonClicked reports that a button was chosen, by key or by mouse. The
// message is built now, not when the command runs, so it names the modal as
// it was when the button was chosen.
func (s *ModalScreen) buttonClicked(buttonClicked string) tea.Cmd {
	msg := ModalButtonClickedMsg{
		Title:          s.title,
		ButtonClicked:  buttonClicked,
		Type:           s.modalType,
		SessionID:      s.sessionID,
		AgreementToken: s.agreementToken,
		ModalToken:     s.modalToken,
	}
	return func() tea.Msg { return msg }
}

// View renders the modal dialog box. The root model draws it centered over
// a dimmed copy of the screen beneath.
func (s *ModalScreen) View() tea.View {
	const contentWidth = 56

	var parts []string
	if s.content != "" {
		parts = append(parts, lipgloss.NewStyle().MaxWidth(contentWidth).Render(wordwrap.String(s.content, contentWidth)), "")
	}
	if s.errorText != "" {
		parts = append(parts,
			lipgloss.NewStyle().
				Foreground(style.CurrentTheme.Error).
				Width(contentWidth).
				Render("✗ "+wordwrap.String(s.errorText, contentWidth-2)),
			"",
		)
	}

	// Render the huh form buttons
	if s.form != nil {
		parts = append(parts, lipgloss.NewStyle().
			Width(contentWidth).
			Align(lipgloss.Center).
			Render(s.form.View()))
	}

	box := style.RenderDialog(s.title, lipgloss.JoinVertical(lipgloss.Left, parts...))
	if s.modalType == ModalTypeError {
		box = style.DialogBoxStyle.BorderForeground(style.CurrentTheme.Error).Render(
			lipgloss.JoinVertical(lipgloss.Left,
				lipgloss.NewStyle().Bold(true).Foreground(style.CurrentTheme.Error).Render(s.title),
				"",
				lipgloss.JoinVertical(lipgloss.Left, parts...),
			),
		)
	}
	return tea.NewView(box)
}

// SetSize updates dimensions
func (s *ModalScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
}

// GetTitle returns the modal title (for parent context)
func (s *ModalScreen) GetTitle() string {
	return s.title
}

func (s *ModalScreen) bindAgreement(sessionID string, token uint64) {
	s.sessionID = sessionID
	s.agreementToken = token
}

func (s *ModalScreen) bindSession(sessionID string) {
	s.sessionID = sessionID
}

func (s *ModalScreen) setAgreementError(text string) tea.Cmd {
	s.errorText = text
	s.initForm()
	return s.Init()
}

func (s *ModalScreen) setAgreementNotice(text string) {
	s.errorText = text
}
