package internal

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// Messages sent from QuickMenuScreen to parent
type QuickMenuJoinServerMsg struct{}
type QuickMenuBookmarksMsg struct{}
type QuickMenuTrackerMsg struct{}
type QuickMenuCancelledMsg struct{}

// QuickMenuScreen is a compact menu for quick access to connection options
type QuickMenuScreen struct {
	width, height int
	selectedIndex int // For arrow key navigation (0=Join, 1=Bookmarks, 2=Tracker)
}

// NewQuickMenuScreen creates a new quick menu screen
func NewQuickMenuScreen(m *Model) *QuickMenuScreen {
	return &QuickMenuScreen{
		width:         m.width,
		height:        m.height,
		selectedIndex: 0,
	}
}

// Init implements tea.Model
func (s *QuickMenuScreen) Init() tea.Cmd {
	return nil
}

// Update implements ScreenModel
func (s *QuickMenuScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.SetSize(msg.Width, msg.Height)
		return s, nil

	case tea.MouseClickMsg:
		// The root model sends clicks in the dialog's own coordinates.
		if i, ok := labelAt(s.View().Content, msg.X, msg.Y, -1, quickMenuLabels...); ok {
			s.selectedIndex = i
			return s.selectCurrent()
		}
		return s, nil

	case tea.KeyPressMsg:
		return s.handleKeys(msg)
	}

	return s, nil
}

// View renders the quick menu dialog. The root model draws it centered over
// a dimmed copy of the screen beneath.
func (s *QuickMenuScreen) View() tea.View {
	items := []string{
		s.renderItem(0, "j", quickMenuLabels[0]),
		s.renderItem(1, "b", quickMenuLabels[1]),
		s.renderItem(2, "t", quickMenuLabels[2]),
	}
	hint := lipgloss.NewStyle().Foreground(style.CurrentTheme.TextMuted).Render("↑/↓ move · enter open · esc close")
	menu := lipgloss.JoinVertical(lipgloss.Left, append(items, "", hint)...)
	return tea.NewView(style.RenderDialog("Connect", menu))
}

// SetSize updates the screen dimensions
func (s *QuickMenuScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
}

// handleKeys handles key input for the quick menu
func (s *QuickMenuScreen) handleKeys(msg tea.KeyPressMsg) (ScreenModel, tea.Cmd) {
	switch msg.String() {
	case "esc":
		return s, func() tea.Msg { return QuickMenuCancelledMsg{} }
	case "j":
		return s, func() tea.Msg { return QuickMenuJoinServerMsg{} }
	case "b":
		return s, func() tea.Msg { return QuickMenuBookmarksMsg{} }
	case "t":
		return s, func() tea.Msg { return QuickMenuTrackerMsg{} }
	case "up", "shift+tab":
		s.selectedIndex = (s.selectedIndex - 1 + 3) % 3
		return s, nil
	case "down", "tab":
		s.selectedIndex = (s.selectedIndex + 1) % 3
		return s, nil
	case "enter":
		return s.selectCurrent()
	}
	return s, nil
}

// selectCurrent triggers the action for the currently selected item
func (s *QuickMenuScreen) selectCurrent() (ScreenModel, tea.Cmd) {
	switch s.selectedIndex {
	case 0:
		return s, func() tea.Msg { return QuickMenuJoinServerMsg{} }
	case 1:
		return s, func() tea.Msg { return QuickMenuBookmarksMsg{} }
	case 2:
		return s, func() tea.Msg { return QuickMenuTrackerMsg{} }
	}
	return s, nil
}

// quickMenuLabels are the menu's entries, in order.
var quickMenuLabels = []string{"Join Server", "Bookmarks", "Browse Tracker"}

// quickMenuWidth is the width of each menu row.
const quickMenuWidth = 30

// renderItem renders a menu item with hotkey, optionally highlighted
func (s *QuickMenuScreen) renderItem(index int, hotkey, label string) string {
	text := fmt.Sprintf("(%s) %s", hotkey, label)
	if index == s.selectedIndex {
		return style.SelectedRowStyle.Width(quickMenuWidth).Render("❯ " + text)
	}
	hotkeyPart := style.HotkeyStyle.Render("(" + hotkey + ")")
	return lipgloss.NewStyle().Width(quickMenuWidth).Render("  " + hotkeyPart + " " + label)
}
