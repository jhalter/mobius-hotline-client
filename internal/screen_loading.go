package internal

import (
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// LoadingCancelledMsg is sent when the user cancels the loading screen
type LoadingCancelledMsg struct{}

// loadingStep is one line of a loading checklist.
type loadingStep struct {
	label string
	done  bool
}

// LoadingScreen displays a modal with an animated spinner: a single message,
// or a checklist of steps in which the first unfinished step is spinning.
type LoadingScreen struct {
	spinner       spinner.Model
	title         string
	message       string
	steps         []loadingStep
	width, height int
	// attemptID identifies the connection attempt the screen waits on.
	attemptID uint64
}

// loadingWidth is the width of the loading dialog's text.
const loadingWidth = 46

// NewLoadingScreen creates a new loading screen instance
func NewLoadingScreen(message string, m *Model) (*LoadingScreen, tea.Cmd) {
	s := spinner.New()
	s.Spinner = spinner.Points
	s.Style = lipgloss.NewStyle().Foreground(style.CurrentTheme.Accent).Bold(true)

	screen := &LoadingScreen{
		spinner: s,
		title:   "Loading",
		message: message,
		width:   m.width,
		height:  m.height,
	}

	return screen, screen.spinner.Tick
}

// NewConnectingScreen creates a loading screen that checks off the steps of
// joining a server: reaching it, then logging in.
func NewConnectingScreen(addr, username string, useTLS bool, m *Model) (*LoadingScreen, tea.Cmd) {
	screen, cmd := NewLoadingScreen("Connecting to "+addr, m)
	screen.title = "Connecting"
	// A one-cell spinner keeps the step labels lined up.
	screen.spinner.Spinner = spinner.MiniDot
	reach := "Reach " + addr
	if useTLS {
		reach += " over TLS"
	}
	screen.steps = []loadingStep{
		{label: reach},
		{label: "Log in as " + username},
	}
	return screen, cmd
}

// CompleteStep checks off the step in progress, moving the spinner to the
// next one.
func (s *LoadingScreen) CompleteStep() {
	for i := range s.steps {
		if !s.steps[i].done {
			s.steps[i].done = true
			return
		}
	}
}

// Init returns initial commands
func (s *LoadingScreen) Init() tea.Cmd {
	return s.spinner.Tick
}

// Update handles messages and returns updated screen + commands
func (s *LoadingScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.SetSize(msg.Width, msg.Height)
		return s, nil

	case tea.KeyPressMsg:
		if msg.String() == "esc" {
			return s, func() tea.Msg { return LoadingCancelledMsg{} }
		}
		return s, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		s.spinner, cmd = s.spinner.Update(msg)
		return s, cmd
	}

	return s, nil
}

// View renders the loading dialog. The root model draws it centered over a
// dimmed copy of the screen beneath.
func (s *LoadingScreen) View() tea.View {
	body := lipgloss.NewStyle().
		Width(loadingWidth).
		Render(s.spinner.View() + "  " + s.message)
	if len(s.steps) > 0 {
		body = s.checklist()
	}
	hint := lipgloss.NewStyle().Foreground(style.CurrentTheme.TextMuted).Render("esc cancel")
	return tea.NewView(style.RenderDialog(s.title, lipgloss.JoinVertical(lipgloss.Left, body, "", hint)))
}

// checklist renders the steps: finished ones checked, the current one
// spinning and the rest waiting.
func (s *LoadingScreen) checklist() string {
	theme := style.CurrentTheme
	done := lipgloss.NewStyle().Foreground(theme.Success).Bold(true)
	waiting := lipgloss.NewStyle().Foreground(theme.TextDim)
	muted := lipgloss.NewStyle().Foreground(theme.TextMuted)
	current := lipgloss.NewStyle().Foreground(theme.TextColor).Bold(true)

	rows := make([]string, len(s.steps))
	active := true // the first unfinished step is the one in progress
	for i, step := range s.steps {
		label := ansi.Truncate(step.label, loadingWidth-4, "…")
		switch {
		case step.done:
			rows[i] = done.Render("✓") + "  " + muted.Render(label)
		case active:
			rows[i] = s.spinner.View() + "  " + current.Render(label)
			active = false
		default:
			rows[i] = waiting.Render("○") + "  " + waiting.Render(label)
		}
	}
	return lipgloss.NewStyle().Width(loadingWidth).Render(lipgloss.JoinVertical(lipgloss.Left, rows...))
}

// SetSize updates dimensions
func (s *LoadingScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
}
