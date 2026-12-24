package internal

import (
	"strings"
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// ModalType identifies the type of modal for proper handling
type ModalType int

const (
	ModalTypeGeneric ModalType = iota
	ModalTypePrivateMessage
	ModalTypeAgreement
	ModalTypeDisconnect
	ModalTypeError
	ModalTypeUserInfo
	ModalTypeChatInvite // an invitation to a private chat: Decline or Join
	ModalTypeLeaveChat  // confirms leaving a private chat
	ModalTypeConfirm    // asks before doing something; see Model.confirm
	ModalTypeQuit       // the same, for quitting during a transfer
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
	model *Model

	// Bubble Tea components
	form *huh.Form
	text viewport.Model // the content, which scrolls when it is too long

	// Screen dimensions
	width, height int

	// Modal state
	modalType      ModalType
	title          string
	content        string
	buttons        []string
	sessionID      string
	chatID         hotline.ChatID // the private chat a chat modal is about
	agreementToken uint64
	joining        bool // the agreement was accepted, and the server has yet to answer
	modalToken     uint64
	errorText      string
	onConfirm      func() tea.Cmd // what a ModalTypeConfirm dialog asks about
	file           *fileInfoMsg   // the file a file information dialog is about

	// settling is set while a dialog nobody asked for ignores the keyboard:
	// it may have opened in the middle of a word. It ends once no key has
	// been pressed for a moment; keysHeld tells the latest wait from the
	// ones each key cut short.
	settling bool
	keysHeld int
}

// modalSettleTime is how long the keyboard must be quiet before a dialog that
// opened by itself takes keys.
const modalSettleTime = 700 * time.Millisecond

// modalSettledMsg reports that a dialog's wait for a quiet keyboard is over.
type modalSettledMsg struct {
	token    uint64
	keysHeld int
}

// opensUnasked reports whether a type of dialog can open by itself, rather
// than in answer to a key.
func (t ModalType) opensUnasked() bool {
	switch t {
	case ModalTypePrivateMessage, ModalTypeAgreement, ModalTypeError, ModalTypeChatInvite:
		return true
	}
	return false
}

// settle waits for the keyboard to be quiet.
func (s *ModalScreen) settle() tea.Cmd {
	if !s.settling {
		return nil
	}
	s.keysHeld++
	settled := modalSettledMsg{token: s.modalToken, keysHeld: s.keysHeld}
	return tea.Tick(modalSettleTime, func(time.Time) tea.Msg { return settled })
}

// NewModalScreen creates a new modal screen instance
func NewModalScreen(modalType ModalType, title, content string, buttons []string, m *Model) *ModalScreen {
	if len(buttons) == 0 {
		buttons = []string{"OK"}
	}

	m.nextModalToken++
	s := &ModalScreen{
		model:      m,
		modalType:  modalType,
		title:      title,
		content:    content,
		buttons:    buttons,
		width:      m.width,
		height:     m.height,
		modalToken: m.nextModalToken,
		settling:   modalType.opensUnasked(),
		text:       viewport.New(),
	}

	s.initForm()
	s.SetSize(m.width, m.height)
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
		// Two button modal - second button is affirmative, first is negative.
		// The second is the default, unless it does something that can't be
		// taken back.
		confirmed := s.modalType != ModalTypeConfirm && s.modalType != ModalTypeQuit
		confirmField = huh.NewConfirm().
			Key("confirm").
			Value(&confirmed).
			Affirmative(s.buttons[1]).
			Negative(s.buttons[0])
	}

	// Letters do nothing in a dialog. Huh's y, n, h and l would let a word
	// typed as one opens answer it.
	keyMap := newFormKeyMap()
	keyMap.Confirm.Toggle.SetKeys("left", "right", "tab", "shift+tab")
	keyMap.Confirm.Accept.SetEnabled(false)
	keyMap.Confirm.Reject.SetEnabled(false)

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
		return tea.Batch(s.form.Init(), s.settle())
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

	case tea.MouseWheelMsg:
		s.text, _ = s.text.Update(msg)
		return s, nil

	case tea.MouseClickMsg:
		if s.joining {
			return s, nil // the buttons have gone
		}
		// The root model sends clicks in the dialog's own coordinates. Only
		// the last rows have the buttons: the text can hold the same words.
		view := s.View().Content
		if msg.Y < lipgloss.Height(view)-lipgloss.Height(s.form.View())-2 {
			return s, nil
		}
		if i, ok := labelAt(view, msg.X, msg.Y, 2, s.buttons...); ok {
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

	switch msg.String() {
	case "enter", "left", "right", "tab", "shift+tab": // the buttons' keys
	case "home":
		s.text.GotoTop()
		return s, nil
	case "end":
		s.text.GotoBottom()
		return s, nil
	default:
		s.text, _ = s.text.Update(msg)
		return s, nil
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

func (s *ModalScreen) contentWidth() int {
	// The text is at most 56 columns, less in a narrow window: the dialog
	// adds its border and padding, and keeps a margin from the window's edge.
	return max(min(56, s.width-10), 20)
}

func (s *ModalScreen) footer() []string {
	contentWidth := s.contentWidth()
	var tail []string
	if s.errorText != "" {
		tail = append(tail,
			lipgloss.NewStyle().
				Foreground(style.CurrentTheme.Error).
				Width(contentWidth).
				Render("✗ "+s.shortError(contentWidth-2)),
			"",
		)
	}

	if s.joining {
		return append(tail, lipgloss.NewStyle().
			Foreground(style.CurrentTheme.TextMuted).
			Width(contentWidth).
			Align(lipgloss.Center).
			Render("Joining… · esc leaves the server"))
	}

	// Render the huh form buttons
	if s.form != nil {
		tail = append(tail, lipgloss.NewStyle().
			Width(contentWidth).
			Align(lipgloss.Center).
			Render(s.form.View()))
	}

	return tail
}

// errorRows is the most lines of an error shown under an agreement, so that
// the buttons stay on screen.
const errorRows = 4

// shortError is the error text wrapped to width, and cut short after a few
// lines.
func (s *ModalScreen) shortError(width int) string {
	lines := strings.Split(ansi.Wrap(s.errorText, width, ""), "\n")
	if len(lines) > errorRows {
		lines = lines[:errorRows]
		lines[errorRows-1] = ansi.Truncate(lines[errorRows-1], width-1, "") + "…"
	}
	return strings.Join(lines, "\n")
}

func (s *ModalScreen) contentRoom(tail []string) int {
	// Leave a row above and below the dialog and one before the buttons.
	frame := s.render(lipgloss.JoinVertical(lipgloss.Left, tail...))
	return max(1, s.height-lipgloss.Height(frame)-3)
}

// View renders the modal dialog box. The root model draws it centered over
// a dimmed copy of the screen beneath.
func (s *ModalScreen) View() tea.View {
	tail := s.footer()
	parts := tail
	if s.content != "" {
		hint := ""
		if s.text.TotalLineCount() > s.text.Height() {
			hint = lipgloss.NewStyle().Foreground(style.CurrentTheme.TextMuted).Render("↑/↓ scroll")
		}
		parts = append([]string{s.text.View(), hint}, tail...)
	}

	dialog := s.render(lipgloss.JoinVertical(lipgloss.Left, parts...))
	if s.file == nil {
		return tea.NewView(dialog)
	}
	return s.model.iconPreviewView(dialog, s.file.kind().iconID)
}

// render draws body in the dialog box for the modal's type.
func (s *ModalScreen) render(body string) string {
	if s.modalType == ModalTypeError {
		return style.RenderErrorDialog(ansi.Truncate(s.title, s.contentWidth()-2, "…"), body)
	}
	return style.RenderDialog(ansi.Truncate(s.title, s.contentWidth(), "…"), body)
}

// SetSize updates dimensions
func (s *ModalScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	// Long words, such as paths, are wrapped as well as ordinary text, so
	// everything can be reached by scrolling.
	offset := s.text.YOffset()
	if s.file != nil {
		s.content = s.file.card(s.contentWidth(), s.model.terminalDrawsImages())
	}
	content := strings.Split(ansi.Wrap(s.content, s.contentWidth(), ""), "\n")
	widest := 0
	for _, line := range content {
		widest = max(widest, ansi.StringWidth(line))
	}
	s.text.SetWidth(max(widest, 1))
	s.text.SetContentLines(content)
	s.text.SetHeight(min(s.contentRoom(s.footer()), len(content)))
	s.text.SetYOffset(offset)
}

// showFile makes the dialog show a file's information.
func (s *ModalScreen) showFile(file fileInfoMsg) {
	s.file = &file
	s.SetSize(s.width, s.height)
}

// GetTitle returns the modal title (for parent context)
func (s *ModalScreen) GetTitle() string {
	return s.title
}

func (s *ModalScreen) bindAgreement(sessionID string, token uint64) {
	s.sessionID = sessionID
	s.agreementToken = token
}

// setJoining swaps an agreement's buttons for a note that the server has yet
// to let the user in.
func (s *ModalScreen) setJoining() {
	s.errorText = ""
	s.joining = true
	s.SetSize(s.width, s.height)
}

func (s *ModalScreen) bindSession(sessionID string) {
	s.sessionID = sessionID
}

// bindChat records the private chat a chat modal is about.
func (s *ModalScreen) bindChat(id hotline.ChatID) {
	s.chatID = id
}

func (s *ModalScreen) setAgreementError(text string) tea.Cmd {
	s.errorText = text
	s.joining = false
	s.initForm()
	s.SetSize(s.width, s.height) // the error takes room from the text
	return s.Init()
}

func (s *ModalScreen) setAgreementNotice(text string) {
	s.errorText = text
	s.SetSize(s.width, s.height) // the error takes room from the text
}
