package internal

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/jhalter/hotline"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// Messages sent from ChatSubjectScreen to parent

// ChatSubjectSetMsg asks to change a private chat's subject.
type ChatSubjectSetMsg struct {
	ChatID  hotline.ChatID
	Subject string
}

// ChatSubjectCancelledMsg closes the subject form unchanged.
type ChatSubjectCancelledMsg struct{}

// ChatSubjectScreen edits a private chat's subject.
type ChatSubjectScreen struct {
	form          *huh.Form
	fit           formFit // keeps the form inside the screen
	chatID        hotline.ChatID
	subject       *string
	width, height int
}

// NewChatSubjectScreen creates the form for a private chat's subject,
// starting from its current one.
func NewChatSubjectScreen(chatID hotline.ChatID, current string, m *Model) (*ChatSubjectScreen, tea.Cmd) {
	subject := current
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Key("subject").
				Title("Subject").
				Description("Everyone in the chat sees it. Leave it blank to clear it.").
				Placeholder("What's this chat about?").
				Value(&subject).
				CharLimit(maxChatSubjectBytes).
				Validate(func(str string) error {
					if len(str) > maxChatSubjectBytes {
						return fmt.Errorf("subject is longer than %d bytes", maxChatSubjectBytes)
					}
					return nil
				}),
		),
	).
		WithWidth(60).
		WithShowHelp(true).
		WithShowErrors(true).
		WithKeyMap(newFormKeyMap()).
		WithTheme(style.FormTheme)

	screen := &ChatSubjectScreen{
		form:    form,
		chatID:  chatID,
		subject: &subject,
		width:   m.width,
		height:  m.sessionScreenHeight(),
	}
	cmd := form.Init()
	screen.fit = newFormFit(screen.form, 60, 4)
	screen.form = screen.fit.apply(screen.form, screen.width, screen.height)
	return screen, cmd
}

// Init implements tea.Model
func (s *ChatSubjectScreen) Init() tea.Cmd {
	return s.form.Init()
}

// Update implements ScreenModel
func (s *ChatSubjectScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.SetSize(msg.Width, msg.Height)
		return s, nil

	case tea.KeyPressMsg:
		if msg.String() == "esc" {
			return s, func() tea.Msg { return ChatSubjectCancelledMsg{} }
		}
	}

	form, cmd := s.form.Update(msg)
	if f, ok := form.(*huh.Form); ok {
		s.form = f
	}
	if s.form.State == huh.StateCompleted {
		set := ChatSubjectSetMsg{ChatID: s.chatID, Subject: strings.TrimSpace(*s.subject)}
		return s, func() tea.Msg { return set }
	}
	return s, cmd
}

// View implements ScreenModel
func (s *ChatSubjectScreen) View() tea.View {
	return tea.NewView(style.RenderSubscreen(s.width, s.height, "Chat Subject", s.form.View()))
}

// SetSize updates the screen dimensions
func (s *ChatSubjectScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	if s.form != nil {
		s.form = s.fit.apply(s.form, width, height)
	}
}

// restyle takes on the current theme after it changes.
func (s *ChatSubjectScreen) restyle() {
	if s.form != nil {
		s.form = s.form.WithTheme(style.FormTheme)
	}
}
