package internal

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// Messages sent from LegacyNewsPostScreen to parent
type LegacyNewsPostedMsg struct {
	Content string
}

type LegacyNewsPostCancelledMsg struct{}

// LegacyNewsPostScreen is a self-contained BubbleTea model for legacy messageboard-style news posts
type LegacyNewsPostScreen struct {
	form          *huh.Form
	fit           formFit // keeps the form inside the screen
	width, height int
}

// NewLegacyNewsPostScreen creates a new screen for posting legacy-style news
func NewLegacyNewsPostScreen(m *Model) (*LegacyNewsPostScreen, tea.Cmd) {
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewText().
				Key("newsPost").
				CharLimit(1000),

			newFormConfirm().
				Key("done").
				Value(func() *bool { t := true; return &t }()).
				Affirmative("Post").
				Negative("Cancel"),
		),
	).
		WithWidth(45).
		WithShowHelp(false).
		WithShowErrors(false).
		WithKeyMap(newFormKeyMap()).
		WithTheme(style.FormTheme)

	screen := &LegacyNewsPostScreen{
		form:   form,
		width:  m.width,
		height: m.sessionScreenHeight(),
	}

	cmd := form.Init()
	screen.fit = newFormFit(screen.form, 45, 4)
	screen.form = screen.fit.apply(screen.form, screen.width, screen.height)
	return screen, cmd
}

// Init implements tea.Model
func (s *LegacyNewsPostScreen) Init() tea.Cmd {
	cmd := s.form.Init()
	return cmd
}

// Update implements ScreenModel
func (s *LegacyNewsPostScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.width = msg.Width
		s.height = msg.Height
		return s, nil

	case tea.KeyPressMsg:
		if msg.String() == "esc" {
			return s, func() tea.Msg { return LegacyNewsPostCancelledMsg{} }
		}
	}

	// Update the form
	form, cmd := s.form.Update(msg)
	if f, ok := form.(*huh.Form); ok {
		s.form = f
	}

	// Check if form is complete
	if s.form.State == huh.StateCompleted {
		newsText := s.form.GetString("newsPost")
		confirmed := s.form.GetBool("done")

		if newsText != "" && confirmed {
			return s, func() tea.Msg {
				return LegacyNewsPostedMsg{
					Content: newsText,
				}
			}
		}
		// Cancelled or empty - return cancel message
		return s, func() tea.Msg { return LegacyNewsPostCancelledMsg{} }
	}

	return s, cmd
}

// View implements ScreenModel
func (s *LegacyNewsPostScreen) View() tea.View {
	return tea.NewView(style.RenderSubscreen(
		s.width,
		s.height,
		"New Messageboard Post",
		s.form.View(),
	))
}

// SetSize updates the screen dimensions
func (s *LegacyNewsPostScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	if s.form != nil {
		s.form = s.fit.apply(s.form, width, height)
	}
}

// restyle takes on the current theme after it changes.
func (s *LegacyNewsPostScreen) restyle() {
	if s.form != nil {
		s.form = s.form.WithTheme(style.FormTheme)
	}
}
