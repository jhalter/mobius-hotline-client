package internal

import (
	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// Messages sent from MessageBoardScreen to parent

// MessageBoardCancelledMsg signals user wants to close the message board
type MessageBoardCancelledMsg struct{}

// MessageBoardPostRequestedMsg signals user wants to post a new message
type MessageBoardPostRequestedMsg struct{}

// messageBoardScreenKeyMap defines key bindings for the message board screen
type messageBoardScreenKeyMap struct {
	Up       key.Binding
	Down     key.Binding
	PageUp   key.Binding
	PageDown key.Binding
	Post     key.Binding
	Back     key.Binding
}

func (k messageBoardScreenKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Post, k.Back, moreHelpBinding}
}

func (k messageBoardScreenKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.PageUp, k.PageDown},
		{k.Post, k.Back, lessHelpBinding},
	}
}

// MessageBoardScreen is a self-contained BubbleTea model for viewing the message board
type MessageBoardScreen struct {
	panelState

	viewport      viewport.Model
	width, height int
	help          help.Model
	keys          messageBoardScreenKeyMap
	content       string
}

// NewMessageBoardScreen creates a new message board screen
func NewMessageBoardScreen(content string, m *Model) *MessageBoardScreen {
	keys := messageBoardScreenKeyMap{
		Up: key.NewBinding(
			key.WithKeys("up", "k"),
			key.WithHelp("↑/k", "up"),
		),
		Down: key.NewBinding(
			key.WithKeys("down", "j"),
			key.WithHelp("↓/j", "down"),
		),
		PageUp: key.NewBinding(
			key.WithKeys("pgup"),
			key.WithHelp("pgup", "page up"),
		),
		PageDown: key.NewBinding(
			key.WithKeys("pgdown"),
			key.WithHelp("pgdn", "page down"),
		),
		Post: key.NewBinding(
			key.WithKeys("ctrl+p"),
			key.WithHelp("ctrl+p", "post"),
		),
		Back: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "back"),
		),
	}

	screen := &MessageBoardScreen{
		viewport: viewport.New(),
		width:    m.width,
		height:   m.sessionScreenHeight(),
		help:     style.NewHelp(),
		keys:     keys,
		content:  content,
	}
	screen.layout()
	return screen
}

// Init implements tea.Model
func (s *MessageBoardScreen) Init() tea.Cmd {
	return nil
}

// Update implements ScreenModel
func (s *MessageBoardScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.SetSize(msg.Width, msg.Height)
		return s, nil

	case tea.KeyPressMsg:
		return s.handleKeys(msg)
	}

	// Delegate to viewport for scrolling
	var cmd tea.Cmd
	s.viewport, cmd = s.viewport.Update(msg)
	return s, cmd
}

// View implements ScreenModel
func (s *MessageBoardScreen) View() tea.View {
	return tea.NewView(style.RenderSubscreen(s.width, s.height, s.loadingTitle("Message Board"),
		s.body(scrollingPanel(s.viewport, s.help.View(s.keys)), "esc back")))
}

// SetContent shows the board's posts, from the newest.
func (s *MessageBoardScreen) SetContent(content string) {
	s.content = content
	s.fill()
	s.layout()
	s.viewport.GotoTop()
}

// SetSize updates dimensions
func (s *MessageBoardScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	s.layout()
}

// layout fits the viewport to the screen and wraps the board to it.
func (s *MessageBoardScreen) layout() {
	layoutScrollingPanel(&s.viewport, &s.help, s.keys, s.width, s.height)
	s.viewport.SetContent(ansi.Wrap(linkify(s.content), s.viewport.Width(), ""))
}

// handleKeys handles keyboard input
func (s *MessageBoardScreen) handleKeys(msg tea.KeyPressMsg) (ScreenModel, tea.Cmd) {
	switch msg.String() {
	case "?":
		s.help.ShowAll = !s.help.ShowAll
		s.layout()
		return s, nil
	case "esc":
		return s, func() tea.Msg { return MessageBoardCancelledMsg{} }

	case "ctrl+p":
		if !key.Matches(msg, s.keys.Post) {
			return s, nil
		}
		return s, func() tea.Msg { return MessageBoardPostRequestedMsg{} }
	}

	// Pass all other keys to viewport for scrolling
	var cmd tea.Cmd
	s.viewport, cmd = s.viewport.Update(msg)
	return s, cmd
}

// SetUserAccess updates key bindings based on user permissions
func (s *MessageBoardScreen) SetUserAccess(access hotline.AccessBitmap) {
	s.keys.Post.SetEnabled(access.IsSet(hotline.AccessNewsPostArt))
}

// restyle takes on the current theme after it changes.
func (s *MessageBoardScreen) restyle() {
	s.help.Styles = style.HelpStyles
}
