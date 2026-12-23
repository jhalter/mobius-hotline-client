package internal

import (
	"fmt"
	"image/color"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// tabNewConnection marks the "+" tab in tab bar hit regions.
const tabNewConnection = -1

// tabRegion is the horizontal span of one tab in the rendered tab bar, used
// to map mouse clicks back to a session.
type tabRegion struct {
	start, end   int // [start, end) columns
	sessionIndex int // session index, or tabNewConnection
}

// Rounded tab ends: the Powerline half circles, drawn in the tab's color on
// the bar.
const (
	tabCapLeft  = "\ue0b6"
	tabCapRight = "\ue0b4"
)

// capTab draws body, already rendered on bg, between rounded ends when the
// terminal can draw them, and leaves it square otherwise.
func (m *Model) capTab(body string, bg color.Color) string {
	if !m.roundedTabs {
		return body
	}
	edge := lipgloss.NewStyle().Foreground(bg).Background(style.CurrentTheme.BackgroundPanel)
	return edge.Render(tabCapLeft) + body + edge.Render(tabCapRight)
}

func tabStyles() (active, inactive, activity, bar lipgloss.Style) {
	t := style.CurrentTheme
	active = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.TextOnHighlight).
		Background(t.Highlight).
		Padding(0, 1)
	inactive = lipgloss.NewStyle().
		Foreground(t.TextMuted).
		Background(t.BackgroundRaised).
		Padding(0, 1)
	activity = lipgloss.NewStyle().
		Foreground(t.Accent).
		Background(t.BackgroundRaised).
		Bold(true)
	bar = lipgloss.NewStyle().Background(t.BackgroundPanel)
	return active, inactive, activity, bar
}

// tabLabel returns the display label for a session's tab.
func tabLabel(session *ServerSession, isActive bool) string {
	label := session.tabName()
	// Active tabs get more space; truncate by display width so multi-byte
	// characters are never split.
	maxWidth := 15
	if isActive {
		maxWidth = 25
	}
	return ansi.Truncate(label, maxWidth, "…")
}

// tabBar renders the tab bar and the column span of each tab.
func (m *Model) tabBar() (string, []tabRegion) {
	if len(m.sessions) == 0 {
		return "", nil
	}
	activeStyle, inactiveStyle, activityStyle, barStyle := tabStyles()
	theme := style.CurrentTheme

	var tabs []string
	var regions []tabRegion
	x := 0
	// add appends a rendered piece of the bar; clickable pieces also record
	// the span they cover.
	add := func(rendered string, clickable bool, sessionIndex int) {
		width := lipgloss.Width(rendered)
		if clickable {
			regions = append(regions, tabRegion{start: x, end: x + width, sessionIndex: sessionIndex})
		}
		tabs = append(tabs, rendered)
		x += width
	}

	// Each gradient letter ends in a reset, so the letters carry the bar's
	// background themselves; otherwise they'd sit on the terminal's own.
	onBar := lipgloss.NewStyle().Background(theme.BackgroundPanel)
	appName := onBar.PaddingRight(1).Render(" " +
		style.Gradient(onBar.Bold(true), "Mobius", theme.GradientStart, theme.GradientEnd))
	add(appName, false, 0)

	gap := barStyle.Render(" ")
	for i, session := range m.sessions {
		isActive := i == m.activeSessionIndex
		shortcut := fmt.Sprintf("F%d", i+1)
		label := tabLabel(session, isActive)

		var tab string
		if session.offline {
			label += " ✕"
		}
		if isActive {
			tab = m.capTab(activeStyle.Render(shortcut+" "+label), theme.Highlight)
		} else {
			content := shortcut + " " + label
			if session.hasUnreadActivity && !session.offline {
				// "F2 name ●", with the mark in the accent color: @ when
				// someone wants us.
				mark := "●"
				if session.calledFor {
					mark = "@"
				}
				content = inactiveStyle.PaddingRight(0).Render(content+" ") +
					activityStyle.Render(mark) +
					inactiveStyle.PaddingLeft(0).Render("")
			} else {
				content = inactiveStyle.Render(content)
			}
			tab = m.capTab(content, theme.BackgroundRaised)
		}
		add(tab, true, i)
		add(gap, false, 0)
	}

	add(m.capTab(inactiveStyle.Render("+ ctrl+k"), theme.BackgroundRaised), true, tabNewConnection)

	tabLine := lipgloss.JoinHorizontal(lipgloss.Top, tabs...)
	return barStyle.Width(m.width).Render(tabLine), regions
}

// RenderTabBar renders the horizontal tab bar showing all connected servers
func (m *Model) RenderTabBar() string {
	bar, _ := m.tabBar()
	return bar
}

// tabAt returns the tab under column x of the tab bar.
func (m *Model) tabAt(x int) (int, bool) {
	_, regions := m.tabBar()
	for _, region := range regions {
		if x >= region.start && x < region.end {
			return region.sessionIndex, true
		}
	}
	return 0, false
}

// tabBarRows is the height of the tab bar drawn above server screens.
const tabBarRows = 1

// TabBarHeight returns the height of the tab bar (1 line when visible, 0 otherwise)
func (m *Model) TabBarHeight() int {
	if len(m.sessions) > 0 {
		return tabBarRows
	}
	return 0
}

// sessionScreenHeight is the height a server screen gets: the window, less
// the tab bar drawn above it.
func (m *Model) sessionScreenHeight() int {
	return max(m.height-tabBarRows, 0)
}
