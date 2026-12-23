package internal

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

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
	bannerPhase   int    // shifts the banner gradient to animate it
	selected      int    // the menu entry the cursor is on
	latestVersion string // a newer release, once the update check finds one
	rejoinCount   int    // the servers we were on when the app last quit
	model         *Model
}

// homeMenuEntry is one entry of the home menu.
type homeMenuEntry struct {
	hotkey, label string
	msg           tea.Msg
}

var homeMenuEntries = []homeMenuEntry{
	{"j", "Join Server", HomeJoinServerMsg{}},
	{"b", "Bookmarks", HomeBookmarksMsg{}},
	{"t", "Browse Tracker", HomeTrackerMsg{}},
	{"s", "Settings", HomeSettingsMsg{}},
	{"q", "Quit", HomeQuitMsg{}},
}

// entries are the home menu's entries: homeMenuEntries, led by one to
// rejoin the servers we were on when the app last quit, if there were any.
func (s *HomeScreen) entries() []homeMenuEntry {
	if s.rejoinCount == 0 {
		return homeMenuEntries
	}
	label := "Rejoin Server"
	if s.rejoinCount > 1 {
		label = fmt.Sprintf("Rejoin %d Servers", s.rejoinCount)
	}
	return append([]homeMenuEntry{{"r", label, HomeRejoinMsg{}}}, homeMenuEntries...)
}

// menuLabels are the labels of the menu's entries, in order.
func (s *HomeScreen) menuLabels() []string {
	entries := s.entries()
	labels := make([]string, len(entries))
	for i, entry := range entries {
		labels[i] = entry.label
	}
	return labels
}

// homeMenuClickPad is how far beside a label a click still picks it: far
// enough to take in the cursor and keycap to its left.
const homeMenuClickPad = 7

// NewHomeScreen creates a new home screen
func NewHomeScreen(m *Model) *HomeScreen {
	return &HomeScreen{
		width:         m.width,
		height:        m.height,
		welcomeBanner: m.welcomeBanner,
		latestVersion: m.latestVersion,
		rejoinCount:   len(m.prefs.LastServers),
		model:         m,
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

	case tea.MouseClickMsg:
		if msg.Button != tea.MouseLeft {
			return s, nil
		}
		if i, ok := labelAt(s.View().Content, msg.X, msg.Y, homeMenuClickPad, s.menuLabels()...); ok {
			s.selected = i
			return s.choose(i)
		}
		return s, nil

	case tea.KeyPressMsg:
		return s.handleKeys(msg)
	}

	return s, nil
}

// homeMenuItem renders one menu entry with its hotkey drawn as a keycap,
// and the cursor beside it when it is selected.
func homeMenuItem(hotkey, label string, selected bool) string {
	theme := style.CurrentTheme
	// TextOnHighlight is the text color each theme picks to read on its
	// brand color; the panel's dark background did not read on red.
	keycap := lipgloss.NewStyle().
		Foreground(theme.TextOnHighlight).
		Background(theme.HotlineRed).
		Bold(true).
		Padding(0, 1).
		Render(hotkey)
	if !selected {
		return "  " + keycap + "  " + label
	}
	cursor := lipgloss.NewStyle().Foreground(theme.HotlineRed).Bold(true).Render("❯ ")
	return cursor + keycap + "  " + lipgloss.NewStyle().Foreground(theme.HotlineGlint).Bold(true).Render(label)
}

// homeBorderLabel is the text set into the bottom border: the version, and
// a newer release when there is one.
func (s *HomeScreen) homeBorderLabel() string {
	theme := style.CurrentTheme
	label := lipgloss.NewStyle().Foreground(theme.TextMuted).Render(versionLabel(Version))
	if s.latestVersion != "" {
		update := s.latestVersion
		if !strings.HasPrefix(update, "v") {
			update = "v" + update
		}
		label += lipgloss.NewStyle().Foreground(theme.TextMuted).Render(" · ") +
			lipgloss.NewStyle().Foreground(theme.Accent).Bold(true).Render(update+" available")
	}
	return " " + label + " "
}

// homeLabelInset is how many border cells sit between the bottom border's
// label and the corner on its right.
const homeLabelInset = 2

// setBorderLabel writes label over the right end of box's bottom border,
// keeping the border's colors on either side.
func setBorderLabel(box, label string) string {
	lines := strings.Split(box, "\n")
	last := len(lines) - 1
	width := ansi.StringWidth(lines[last])
	labelWidth := ansi.StringWidth(label)
	start := width - 1 - homeLabelInset - labelWidth
	if start < 1 {
		return box
	}
	line := lines[last]
	lines[last] = ansi.Cut(line, 0, start) + label + ansi.Cut(line, start+labelWidth, width)
	return strings.Join(lines, "\n")
}

// compactBanner stands in for the welcome banner in a window too small
// for it.
const compactBanner = "█ █ █▀█ ▀█▀ █   █ █▄ █ █▀▀\n" +
	"█▀█ █▄█  █  █▄▄ █ █ ▀█ ██▄"

const homeWelcome = "Welcome to..."

// homeLayout is one way of arranging the home screen's box.
type homeLayout struct {
	art     string // the banner art
	welcome bool   // whether "Welcome to..." sits above the art
	padX    int    // columns between the border and the content
}

// homeBoxSize is the size of the home box drawn with layout around a menu
// of the given size, with a label of labelWidth set into its bottom border.
func homeBoxSize(layout homeLayout, menuWidth, menuHeight, labelWidth int) (width, height int) {
	art := strings.Split(layout.art, "\n")
	width = menuWidth
	for _, line := range art {
		width = max(width, lipgloss.Width(line))
	}
	// Border and vertical padding, art, a gap, the menu.
	height = 2 + 2 + len(art) + 1 + menuHeight
	if layout.welcome {
		width = max(width, lipgloss.Width(homeWelcome))
		height += 2
	}
	width += 2*layout.padX + 2
	// The label needs a border cell and the corner on its left too.
	return max(width, labelWidth+homeLabelInset+4), height
}

// layout picks the roomiest arrangement of the home box that fits the
// window: the full banner when it fits, losing padding and the welcome
// line before falling back to the compact banner.
func (s *HomeScreen) layout(menuWidth, menuHeight, labelWidth int) homeLayout {
	art := strings.TrimRight(s.welcomeBanner, "\n")
	if strings.TrimSpace(art) == "" {
		art = compactBanner
	}
	choices := []homeLayout{
		{art: art, welcome: true, padX: 3},
		{art: art, welcome: true, padX: 1},
		{art: art, padX: 1},
		{art: compactBanner, welcome: true, padX: 3},
		{art: compactBanner, padX: 1},
	}
	if s.width <= 0 || s.height <= 0 {
		return choices[0]
	}
	for _, choice := range choices {
		w, h := homeBoxSize(choice, menuWidth, menuHeight, labelWidth)
		if w <= s.width && h <= s.height {
			return choice
		}
	}
	return choices[len(choices)-1]
}

// nameNote says what others will see until the user picks a name.
func (s *HomeScreen) nameNote() string {
	if s.model == nil || s.model.prefs == nil {
		return ""
	}
	if name := strings.TrimSpace(s.model.prefs.Username); name != "" && name != defaultUsername {
		return ""
	}
	return "You'll appear as " + defaultUsername + ": pick a name in Settings"
}

// View implements ScreenModel
func (s *HomeScreen) View() tea.View {
	theme := style.CurrentTheme

	entries := s.entries()
	items := make([]string, len(entries))
	for i, entry := range entries {
		items[i] = homeMenuItem(entry.hotkey, entry.label, i == s.selected)
	}
	if note := s.nameNote(); note != "" {
		items = append(items, "", lipgloss.NewStyle().Foreground(theme.TextMuted).Render(note))
	}
	menu := lipgloss.JoinVertical(lipgloss.Left, items...)
	label := s.homeBorderLabel()

	layout := s.layout(lipgloss.Width(menu), lipgloss.Height(menu), lipgloss.Width(label))
	var parts []string
	if layout.welcome {
		welcome := lipgloss.NewStyle().Foreground(theme.TextMuted).Italic(true).Render(homeWelcome)
		parts = append(parts, welcome, "")
	}
	parts = append(parts, style.HotlineBanner(layout.art, s.bannerPhase), "", menu)

	inner := lipgloss.NewStyle().Padding(1, layout.padX).Render(
		lipgloss.JoinVertical(lipgloss.Left, parts...),
	)
	// Leave room for the border label even when the content is narrow.
	inner = lipgloss.NewStyle().Width(max(lipgloss.Width(inner), lipgloss.Width(label)+homeLabelInset+2)).Render(inner)
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForegroundBlend(style.CometBorder(lipgloss.Width(inner), lipgloss.Height(inner), s.bannerPhase)...).
		Render(inner)
	box = setBorderLabel(box, label)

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

// handleKeys handles key input for the home screen: each entry's hotkey,
// or the arrows and enter.
func (s *HomeScreen) handleKeys(msg tea.KeyPressMsg) (ScreenModel, tea.Cmd) {
	entries := s.entries()
	n := len(entries)
	switch key := msg.String(); key {
	case "up", "shift+tab":
		s.selected = (s.selected - 1 + n) % n
		return s, nil
	case "down", "tab":
		s.selected = (s.selected + 1) % n
		return s, nil
	case "home":
		s.selected = 0
		return s, nil
	case "end":
		s.selected = n - 1
		return s, nil
	case "enter":
		return s.choose(s.selected)
	case "ctrl+r":
		return s, func() tea.Msg { return HomeRefreshBannerMsg{} }
	default:
		for i, entry := range entries {
			if key == entry.hotkey {
				s.selected = i
				return s.choose(i)
			}
		}
	}
	return s, nil
}

// choose acts on menu entry i.
func (s *HomeScreen) choose(i int) (ScreenModel, tea.Cmd) {
	msg := s.entries()[i].msg
	return s, func() tea.Msg { return msg }
}
