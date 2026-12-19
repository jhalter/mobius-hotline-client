package internal

import (
	"context"
	"encoding/binary"
	"fmt"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/jhalter/mobius-hotline-client/internal/style"
	"github.com/jhalter/mobius/hotline"
)

// Messages sent from TrackerScreen to parent
type TrackerServerSelectedMsg struct {
	Server hotline.ServerRecord
}

type TrackerCancelledMsg struct{}

// TrackerScreen is a self-contained BubbleTea model for browsing tracker servers
type TrackerScreen struct {
	list          list.Model
	width, height int
}

// NewTrackerScreen creates a new tracker screen with the given server list
func NewTrackerScreen(servers []hotline.ServerRecord, m *Model) *TrackerScreen {
	items := make([]list.Item, len(servers))
	for i, srv := range servers {
		items[i] = trackerItem{server: srv}
	}

	l := list.New(items, newTrackerDelegate(), max(m.width-8, 1), max(m.height-8, 1))
	l.SetFilteringEnabled(true)
	l.SetShowTitle(false)
	// The column header replaces the status bar, which would otherwise sit
	// between the header and the rows.
	l.SetShowStatusBar(false)
	l.SetShowHelp(true)
	l.DisableQuitKeybindings()

	return &TrackerScreen{
		list:   l,
		width:  m.width,
		height: m.height,
	}
}

// Init implements tea.Model
func (s *TrackerScreen) Init() tea.Cmd {
	return nil
}

// Update implements ScreenModel
func (s *TrackerScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.SetSize(msg.Width, msg.Height)
		return s, nil
	case tea.KeyPressMsg:
		// Handle custom keys when NOT actively filtering
		if s.list.FilterState() != list.Filtering {
			switch msg.String() {
			case "esc":
				return s, func() tea.Msg { return TrackerCancelledMsg{} }

			case "enter":
				if item, ok := s.list.SelectedItem().(trackerItem); ok {
					return s, func() tea.Msg {
						return TrackerServerSelectedMsg{Server: item.server}
					}
				}
				return s, nil
			}
		}
	}

	// Delegate all other messages to the list
	var cmd tea.Cmd
	s.list, cmd = s.list.Update(msg)
	return s, cmd
}

// View implements ScreenModel
func (s *TrackerScreen) View() tea.View {
	content := lipgloss.JoinVertical(lipgloss.Left,
		newTrackerDelegate().Header(s.list.Width()),
		s.list.View(),
	)
	return tea.NewView(style.RenderSubscreen(s.width, s.height, "Tracker Servers", content))
}

// SetSize updates the screen dimensions
// The list sits inside the subscreen's border and padding, below the
// column header.
func (s *TrackerScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	s.list.SetSize(max(width-8, 1), max(height-8, 1))
}

// trackerItem represents a server in the tracker list
type trackerItem struct {
	server hotline.ServerRecord
}

func (i trackerItem) FilterValue() string { return hotlineText(i.server.Name) }

func (i trackerItem) Title() string {
	name := hotlineText(i.server.Name)
	if i.server.TLSPort != [2]byte{0, 0} {
		name = "🔒 " + name
	}

	// Append user count if > 0
	numUsers := binary.BigEndian.Uint16(i.server.NumUsers[:])
	if numUsers > 0 {
		name += fmt.Sprintf(" (%d 🟢)", numUsers)
	}

	return name
}

func (i trackerItem) Description() string { return hotlineText(i.server.Description) }

// Cells renders the server as a table row: name, users, description.
func (i trackerItem) Cells() []string {
	name := hotlineText(i.server.Name)
	if i.server.TLSPort != [2]byte{0, 0} {
		name = "🔒 " + name
	}
	users := "–"
	if numUsers := binary.BigEndian.Uint16(i.server.NumUsers[:]); numUsers > 0 {
		users = lipgloss.NewStyle().Foreground(style.CurrentTheme.Success).Render("●") + fmt.Sprintf(" %d", numUsers)
	}
	return []string{name, users, hotlineText(i.server.Description)}
}

// newTrackerDelegate creates a column delegate for tracker list items
func newTrackerDelegate() columnDelegate {
	return newColumnDelegate(
		[]listColumn{
			{Title: "Server", Width: 30},
			{Title: "Users", Width: 6, Align: lipgloss.Right},
			{Title: "Description"},
		},
		key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "choose")),
		key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "filter")),
	)
}

const (
	trackerDialTimeout       = 5 * time.Second
	trackerConnectionTimeout = 10 * time.Second
)

// fetchTrackerList fetches the server list using the default network effect.
func fetchTrackerList(tracker string) tea.Cmd {
	var effects Model
	return fetchTrackerListWithDial(tracker, effects.dialContext)
}

func fetchTrackerListWithDial(tracker string, dialContext dialContextFunc) tea.Cmd {
	return fetchTrackerListWithContext(context.Background(), tracker, dialContext)
}

func fetchTrackerListWithContext(parent context.Context, tracker string, dialContext dialContextFunc) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, trackerDialTimeout)
		defer cancel()

		conn, err := dialContext(ctx, "tcp", tracker)
		if err != nil {
			return errorMsg{text: fmt.Sprintf("Error connecting to tracker:\n%v", err)}
		}
		defer func() { _ = conn.Close() }()

		// Set read deadline to prevent hanging
		if err := conn.SetDeadline(time.Now().Add(trackerConnectionTimeout)); err != nil {
			return errorMsg{text: fmt.Sprintf("Error setting connection deadline:\n%v", err)}
		}

		listing, err := hotline.GetListing(conn)
		if err != nil {
			return errorMsg{text: fmt.Sprintf("Error fetching tracker results:\n%v", err)}
		}

		return trackerListMsg{servers: listing}
	}
}
