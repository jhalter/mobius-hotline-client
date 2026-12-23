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
type QuickMenuSettingsMsg struct{}
type QuickMenuTransfersMsg struct{}
type QuickMenuLogsMsg struct{}
type QuickMenuCancelledMsg struct{}

// quickMenuItems are the menu's entries, in order.
var quickMenuItems = []struct {
	hotkey, label string
	msg           tea.Msg
}{
	{"j", "Join Server", QuickMenuJoinServerMsg{}},
	{"b", "Bookmarks", QuickMenuBookmarksMsg{}},
	{"t", "Browse Tracker", QuickMenuTrackerMsg{}},
	{"f", "File Transfers", QuickMenuTransfersMsg{}},
	{"l", "Logs", QuickMenuLogsMsg{}},
	{"s", "Settings", QuickMenuSettingsMsg{}},
}

// QuickMenuScreen is a compact menu for reaching another server or the
// settings from any screen.
type QuickMenuScreen struct {
	width, height int
	selectedIndex int // index in quickMenuItems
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
		labels := make([]string, len(quickMenuItems))
		for i, item := range quickMenuItems {
			labels[i] = item.label
		}
		if i, ok := labelAt(s.View().Content, msg.X, msg.Y, -1, labels...); ok {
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
	var items []string
	for i, item := range quickMenuItems {
		items = append(items, s.renderItem(i, item.hotkey, item.label))
	}
	hint := lipgloss.NewStyle().Foreground(style.CurrentTheme.TextMuted).Render("↑/↓ move · enter open · esc close")
	menu := lipgloss.JoinVertical(lipgloss.Left, append(items, "", hint)...)
	return tea.NewView(style.RenderDialog("Quick Menu", menu))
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
	case "up", "shift+tab":
		s.selectedIndex = (s.selectedIndex - 1 + len(quickMenuItems)) % len(quickMenuItems)
		return s, nil
	case "down", "tab":
		s.selectedIndex = (s.selectedIndex + 1) % len(quickMenuItems)
		return s, nil
	case "enter":
		return s.selectCurrent()
	}
	for i, item := range quickMenuItems {
		if msg.String() == item.hotkey {
			s.selectedIndex = i
			return s.selectCurrent()
		}
	}
	return s, nil
}

// selectCurrent triggers the action for the currently selected item
func (s *QuickMenuScreen) selectCurrent() (ScreenModel, tea.Cmd) {
	if s.selectedIndex < 0 || s.selectedIndex >= len(quickMenuItems) {
		return s, nil
	}
	msg := quickMenuItems[s.selectedIndex].msg
	return s, func() tea.Msg { return msg }
}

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
