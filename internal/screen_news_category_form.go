package internal

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// Messages sent from NewsCategoryFormScreen to parent
type NewsCategoryCreatedMsg struct {
	Name string
	Path []string
}

type NewsCategoryFormCancelledMsg struct{}

// NewsCategoryFormScreen is a self-contained BubbleTea model for creating news categories
type NewsCategoryFormScreen struct {
	writingState
	name string // kept up to date by the form

	form          *huh.Form
	fit           formFit // keeps the form inside the screen
	path          []string
	width, height int
}

// NewNewsCategoryFormScreen creates a new screen for creating a news category
func NewNewsCategoryFormScreen(path []string, m *Model) (*NewsCategoryFormScreen, tea.Cmd) {
	// Copy path to avoid mutation
	pathCopy := make([]string, len(path))
	copy(pathCopy, path)

	screen := &NewsCategoryFormScreen{
		path:   pathCopy,
		width:  m.width,
		height: m.sessionScreenHeight(),
	}
	cmd := screen.buildForm()
	return screen, cmd
}

// buildForm makes the form with the name typed so far. Submitting a Huh form
// ends it, so it is made again then, in case the server refuses.
func (s *NewsCategoryFormScreen) buildForm() tea.Cmd {
	create := true
	s.form = huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Key("categoryName").
				Title("Category Name").
				Placeholder("Enter category name").
				Value(&s.name).
				CharLimit(255).
				Validate(func(str string) error {
					if len(strings.TrimSpace(str)) == 0 {
						return fmt.Errorf("category name cannot be empty")
					}
					return nil
				}),

			newFormConfirm().
				Key("confirm").
				Title("Create this category?").
				Value(&create).
				Affirmative("Create").
				Negative("Cancel"),
		),
	).
		WithWidth(60).
		WithShowHelp(true).
		WithShowErrors(true).
		WithKeyMap(newFormKeyMap()).
		WithTheme(style.FormTheme)

	cmd := s.form.Init()
	s.fit = newFormFit(s.form, 60, 4)
	s.form = s.fit.apply(s.form, s.width, s.height)
	return cmd
}

// Init implements tea.Model
func (s *NewsCategoryFormScreen) Init() tea.Cmd {
	cmd := s.form.Init()
	return cmd
}

// Update implements ScreenModel
func (s *NewsCategoryFormScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	if msg, ok := msg.(tea.WindowSizeMsg); ok {
		s.width = msg.Width
		s.height = msg.Height
		return s, nil
	}
	if cmd, handled := s.intercept(msg, false, NewsCategoryFormCancelledMsg{}); handled {
		return s, cmd
	}

	// Update the form
	form, cmd := s.form.Update(msg)
	if f, ok := form.(*huh.Form); ok {
		s.form = f
	}

	// Check if form is complete
	if s.form.State == huh.StateCompleted {
		categoryName := s.form.GetString("categoryName")
		confirmed := s.form.GetBool("confirm")

		if confirmed && strings.TrimSpace(categoryName) != "" {
			pathCopy := make([]string, len(s.path))
			copy(pathCopy, s.path)
			_ = s.buildForm() // only starts the cursor blinking

			return s, func() tea.Msg {
				return NewsCategoryCreatedMsg{
					Name: categoryName,
					Path: pathCopy,
				}
			}
		}
		// Cancelled or invalid - return cancel message
		return s, func() tea.Msg { return NewsCategoryFormCancelledMsg{} }
	}

	return s, cmd
}

// View implements ScreenModel
func (s *NewsCategoryFormScreen) View() tea.View {
	return tea.NewView(style.RenderSubscreen(
		s.width,
		s.height,
		s.sendingTitle("New News Category"),
		s.form.View(),
	))
}

// SetSize updates the screen dimensions
func (s *NewsCategoryFormScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	if s.form != nil {
		s.form = s.fit.apply(s.form, width, height)
	}
}

// restyle takes on the current theme after it changes.
func (s *NewsCategoryFormScreen) restyle() {
	if s.form != nil {
		s.form = s.form.WithTheme(style.FormTheme)
	}
}
