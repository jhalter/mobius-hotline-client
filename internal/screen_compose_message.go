package internal

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// Messages sent from ComposeMessageScreen to parent

// ComposeMessageSentMsg signals user sent a private message
type ComposeMessageSentMsg struct {
	TargetID   hotline.ClientID
	TargetName string
	Text       string
	QuoteText  string

	connection int // which of the session's connections TargetID is from
}

// ComposeMessageCancelledMsg signals user cancelled composing
type ComposeMessageCancelledMsg struct{}

// ComposeMessageScreen is a self-contained BubbleTea model for composing private messages
type ComposeMessageScreen struct {
	writingState

	form          *huh.Form
	fit           formFit // keeps the form inside the screen
	help          help.Model
	keys          composeKeyMap
	width, height int

	targetID   hotline.ClientID
	connection int // which of the session's connections targetID is from
	targetName string
	quoteText  string
	message    string // the text so far, kept up to date by the form
}

// composeKeyMap is the compose screen's help: enter sends, so there are no
// buttons to tab to.
type composeKeyMap struct {
	Send    key.Binding
	NewLine key.Binding
	Editor  key.Binding
	Cancel  key.Binding
}

func (k composeKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Send, k.NewLine, k.Editor, k.Cancel}
}

func (k composeKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{k.ShortHelp()}
}

// composeWidth is the width of the message box.
const composeWidth = 60

// quoteRows is the most lines of a quoted message the compose screen shows.
const quoteRows = 3

// Private messages are limited to messageCharLimit characters; a counter
// appears once a message reaches messageCountFrom of them.
const (
	messageCharLimit = 1000
	messageCountFrom = 900
)

// NewComposeMessageScreen creates a new compose message screen
func NewComposeMessageScreen(targetID hotline.ClientID, targetName string, quoteText string, m *Model) (*ComposeMessageScreen, tea.Cmd) {
	// The message is the form's only field, so enter submits it, which
	// sends the message.
	keys := composeKeyMap{
		Send:    key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "send")),
		NewLine: key.NewBinding(key.WithKeys("alt+enter", "ctrl+j"), key.WithHelp("alt+enter", "new line")),
		Editor:  key.NewBinding(key.WithKeys("ctrl+e"), key.WithHelp("ctrl+e", "editor")),
		Cancel:  key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
	}
	screen := &ComposeMessageScreen{
		keys:       keys,
		width:      m.width,
		height:     m.sessionScreenHeight(),
		targetID:   targetID,
		targetName: targetName,
		quoteText:  quoteText,
		help:       style.NewHelp(),
	}
	return screen, screen.buildForm()
}

// buildForm makes the form from the message so far. A submitted form draws
// nothing, so it is made again in case the message can't be sent.
func (s *ComposeMessageScreen) buildForm() tea.Cmd {
	formKeys := newFormKeyMap()
	formKeys.Text.Submit = s.keys.Send
	formKeys.Text.NewLine = s.keys.NewLine
	s.form = huh.NewForm(
		huh.NewGroup(
			huh.NewText().
				Key("message").
				Placeholder("Write a message…").
				CharLimit(messageCharLimit).
				Value(&s.message).
				Validate(func(str string) error {
					if len(strings.TrimSpace(str)) == 0 {
						return fmt.Errorf("message cannot be empty")
					}
					return nil
				}),
		),
	).
		WithWidth(composeWidth).
		WithKeyMap(formKeys).
		WithShowHelp(false).
		WithShowErrors(true).
		WithTheme(style.FormTheme)

	cmd := s.form.Init()
	// Around the form: the frame, with the title in its border, the counter
	// and help, and any quote with the blank line under it.
	chrome := 5
	if s.quoteText != "" {
		chrome += quoteRows + 1
	}
	s.fit = newFormFit(s.form, composeWidth, chrome)
	s.SetSize(s.width, s.height)
	return cmd
}

// Init implements tea.Model
func (s *ComposeMessageScreen) Init() tea.Cmd {
	cmd := s.form.Init()
	return cmd
}

// Update implements ScreenModel
func (s *ComposeMessageScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	if msg, ok := msg.(tea.WindowSizeMsg); ok {
		s.width = msg.Width
		s.height = msg.Height
		return s, nil
	}
	if cmd, handled := s.intercept(msg, strings.TrimSpace(s.message) != "", ComposeMessageCancelledMsg{}); handled {
		return s, cmd
	}

	// Update the form
	form, cmd := s.form.Update(msg)
	if f, ok := form.(*huh.Form); ok {
		s.form = f
	}

	// Check if form is complete
	if s.form.State == huh.StateCompleted {
		messageText := s.form.GetString("message")
		if strings.TrimSpace(messageText) != "" {
			sent := ComposeMessageSentMsg{
				TargetID:   s.targetID,
				TargetName: s.targetName,
				Text:       messageText,
				QuoteText:  s.quoteText,
				connection: s.connection,
			}
			_ = s.buildForm() // only starts the cursor blinking
			return s, func() tea.Msg { return sent }
		}
		// Aborted or empty - return cancel message
		return s, func() tea.Msg { return ComposeMessageCancelledMsg{} }
	}

	return s, cmd
}

// View implements ScreenModel
func (s *ComposeMessageScreen) View() tea.View {
	var content strings.Builder

	// Show quoted message if this is a reply
	if s.quoteText != "" {
		content.WriteString(s.quoteView())
		content.WriteString("\n\n")
	}

	content.WriteString(s.form.View())
	content.WriteString("\n")
	content.WriteString(s.charCounter())
	content.WriteString("\n")
	content.WriteString(s.help.View(s.keys))

	return tea.NewView(style.RenderCompactSubscreen(s.width, s.height, s.title(), content.String()))
}

// contentWidth is the width of the message box and the lines around it.
func (s *ComposeMessageScreen) contentWidth() int {
	return max(min(composeWidth, s.width-subscreenSideMargin), 20)
}

// quoteView is the message being replied to, wrapped to the message box and
// cut short after a few lines.
func (s *ComposeMessageScreen) quoteView() string {
	width := s.contentWidth()
	lines := strings.Split(ansi.Wrap("> "+s.quoteText, width, ""), "\n")
	if len(lines) > quoteRows {
		lines = lines[:quoteRows]
		lines[quoteRows-1] = ansi.Truncate(lines[quoteRows-1], width-1, "") + "…"
	}
	return lipgloss.NewStyle().
		Foreground(style.CurrentTheme.TextMuted).
		Italic(true).
		Render(strings.Join(lines, "\n"))
}

// title names who the message is for.
func (s *ComposeMessageScreen) title() string {
	if s.targetName == "" {
		return "New Message"
	}
	return "Message to " + s.targetName
}

// charCounter is the right-aligned count of characters used, shown once the
// message nears the limit and blank before then.
func (s *ComposeMessageScreen) charCounter() string {
	count := utf8.RuneCountInString(s.message)
	if count < messageCountFrom {
		return ""
	}
	color := style.CurrentTheme.Warning
	if count >= messageCharLimit {
		color = style.CurrentTheme.Error
	}
	return lipgloss.PlaceHorizontal(s.contentWidth(), lipgloss.Right,
		lipgloss.NewStyle().Foreground(color).Render(fmt.Sprintf("%d/%d", count, messageCharLimit)))
}

// SetSize updates dimensions
func (s *ComposeMessageScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	s.help.SetWidth(s.contentWidth())
	if s.form != nil {
		s.form = s.fit.apply(s.form, width, height)
	}
}

// restyle takes on the current theme after it changes.
func (s *ComposeMessageScreen) restyle() {
	if s.form != nil {
		s.form = s.form.WithTheme(style.FormTheme)
	}
	s.help.Styles = style.HelpStyles
}
