package internal

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// Messages sent from HomeScreen to parent
type HomeJoinServerMsg struct{}

type HomeBookmarksMsg struct{}

type HomeTrackerMsg struct{}

type HomeSettingsMsg struct{}

type HomeQuitMsg struct{}

type HomeRefreshBannerMsg struct{}

// HomeScreen is a self-contained BubbleTea model for the home screen
type HomeScreen struct {
	width, height int
	welcomeBanner string
	bannerPhase   int // shifts the banner gradient to animate it
}

// NewHomeScreen creates a new home screen
func NewHomeScreen(m *Model) *HomeScreen {
	return &HomeScreen{
		width:         m.width,
		height:        m.height,
		welcomeBanner: m.welcomeBanner,
	}
}

// Init implements tea.Model
func (s *HomeScreen) Init() tea.Cmd {
	return nil
}

// AdvanceBanner moves the banner gradient one step.
func (s *HomeScreen) AdvanceBanner() {
	s.bannerPhase++
}

// Update implements ScreenModel
func (s *HomeScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.SetSize(msg.Width, msg.Height)
		return s, nil

	case tea.KeyPressMsg:
		return s.handleKeys(msg)
	}

	return s, nil
}

// homeMenuItem renders one menu entry with its hotkey drawn as a keycap.
func homeMenuItem(hotkey, label string) string {
	keycap := lipgloss.NewStyle().
		Foreground(style.CurrentTheme.BackgroundPanel).
		Background(style.CurrentTheme.HotlineRed).
		Bold(true).
		Padding(0, 1).
		Render(hotkey)
	return keycap + "  " + label
}

// View implements ScreenModel
func (s *HomeScreen) View() tea.View {
	theme := style.CurrentTheme
	banner := style.HotlineBanner(strings.TrimRight(s.welcomeBanner, "\n"), s.bannerPhase)

	menu := lipgloss.JoinVertical(
		lipgloss.Left,
		homeMenuItem("j", "Join Server"),
		homeMenuItem("b", "Bookmarks"),
		homeMenuItem("t", "Browse Tracker"),
		homeMenuItem("s", "Settings"),
		homeMenuItem("q", "Quit"),
	)

	footer := lipgloss.NewStyle().
		Foreground(theme.TextMuted).
		Render("ctrl+r new banner  ·  ctrl+l logs")

	inner := lipgloss.NewStyle().Padding(1, 3).Render(
		lipgloss.JoinVertical(lipgloss.Left, banner, "", menu, "", footer),
	)
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForegroundBlend(style.CometBorder(lipgloss.Width(inner), lipgloss.Height(inner), s.bannerPhase)...).
		Render(inner)

	content := lipgloss.Place(
		s.width,
		s.height,
		lipgloss.Center,
		lipgloss.Center,
		box,
		style.BackdropWhitespace()...,
	)
	return tea.NewView(content)
}

// SetSize updates the screen dimensions
func (s *HomeScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
}

// handleKeys handles key input for the home screen
func (s *HomeScreen) handleKeys(msg tea.KeyPressMsg) (ScreenModel, tea.Cmd) {
	switch msg.String() {
	case "j":
		return s, func() tea.Msg { return HomeJoinServerMsg{} }
	case "b":
		return s, func() tea.Msg { return HomeBookmarksMsg{} }
	case "t":
		return s, func() tea.Msg { return HomeTrackerMsg{} }
	case "s":
		return s, func() tea.Msg { return HomeSettingsMsg{} }
	case "ctrl+r":
		return s, func() tea.Msg { return HomeRefreshBannerMsg{} }
	case "q":
		return s, func() tea.Msg { return HomeQuitMsg{} }
	}
	return s, nil
}
