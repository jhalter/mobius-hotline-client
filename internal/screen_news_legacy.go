package internal

import (
	"strings"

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
	writingState
	text string // kept up to date by the form

	form          *huh.Form
	fit           formFit // keeps the form inside the screen
	width, height int
}

// NewLegacyNewsPostScreen creates a new screen for posting legacy-style news
func NewLegacyNewsPostScreen(m *Model) (*LegacyNewsPostScreen, tea.Cmd) {
	screen := &LegacyNewsPostScreen{
		width:  m.width,
		height: m.sessionScreenHeight(),
	}
	cmd := screen.buildForm()
	return screen, cmd
}

// buildForm makes the form with what has been written so far. Submitting a
// Huh form ends it, so it is made again then, in case the server refuses.
func (s *LegacyNewsPostScreen) buildForm() tea.Cmd {
	post := true
	s.form = huh.NewForm(
		huh.NewGroup(
			huh.NewText().
				Key("newsPost").
				Value(&s.text).
				CharLimit(1000),

			newFormConfirm().
				Key("done").
				Value(&post).
				Affirmative("Post").
				Negative("Cancel"),
		),
	).
		WithWidth(45).
		WithShowHelp(false).
		WithShowErrors(false).
		WithKeyMap(newFormKeyMap()).
		WithTheme(style.FormTheme)

	cmd := s.form.Init()
	s.fit = newFormFit(s.form, 45, 4)
	s.form = s.fit.apply(s.form, s.width, s.height)
	return cmd
}

// Init implements tea.Model
func (s *LegacyNewsPostScreen) Init() tea.Cmd {
	cmd := s.form.Init()
	return cmd
}

// Update implements ScreenModel
func (s *LegacyNewsPostScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	if msg, ok := msg.(tea.WindowSizeMsg); ok {
		s.width = msg.Width
		s.height = msg.Height
		return s, nil
	}
	if cmd, handled := s.intercept(msg, strings.TrimSpace(s.text) != "", LegacyNewsPostCancelledMsg{}); handled {
		return s, cmd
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
			_ = s.buildForm() // only starts the cursor blinking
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
		s.sendingTitle("New Messageboard Post"),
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
