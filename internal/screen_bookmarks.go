package internal

import (
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

type Bookmark struct {
	Name     string `yaml:"Name"`
	Addr     string `yaml:"Addr"`
	Login    string `yaml:"Login"`
	Password string `yaml:"Password"`
	TLS      bool   `yaml:"TLS"`
}

// Messages sent from BookmarkScreen to parent
type BookmarkSelectedMsg struct {
	Bookmark Bookmark
}

type BookmarkEditMsg struct {
	Bookmark Bookmark
	Index    int
}

type BookmarkCreateMsg struct{}

type BookmarkCancelledMsg struct{}

type BookmarkDeletedMsg struct {
	Bookmark Bookmark
	// Index is the bookmark's position in the saved bookmarks.
	Index int
}

// BookmarkScreen is a self-contained BubbleTea model for browsing bookmarks
type BookmarkScreen struct {
	list          list.Model
	width, height int
}

// NewBookmarkScreen creates a new bookmark screen with the given bookmarks
func NewBookmarkScreen(bookmarks []Bookmark, m *Model) *BookmarkScreen {
	items := make([]list.Item, len(bookmarks))
	for i, bm := range bookmarks {
		items[i] = bookmarkItem{bookmark: bm, index: i}
	}

	listWidth, listHeight := subscreenListSize(m.width, m.height)
	l := list.New(items, newBookmarkDelegate(), listWidth, listHeight)
	style.StyleList(&l)
	l.SetFilteringEnabled(true)
	l.SetShowStatusBar(false)
	l.SetShowTitle(false)
	l.SetShowHelp(true)
	l.DisableQuitKeybindings()

	return &BookmarkScreen{
		list:   l,
		width:  m.width,
		height: m.height,
	}
}

// Init implements tea.Model
func (s *BookmarkScreen) Init() tea.Cmd {
	return nil
}

// Update implements ScreenModel
func (s *BookmarkScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.SetSize(msg.Width, msg.Height)
		return s, nil

	case tea.KeyPressMsg:
		// Handle custom keys when NOT actively filtering
		if s.list.FilterState() != list.Filtering {
			switch msg.String() {
			case "esc":
				return s, func() tea.Msg { return BookmarkCancelledMsg{} }

			case "enter":
				if item, ok := s.list.SelectedItem().(bookmarkItem); ok {
					return s, func() tea.Msg {
						return BookmarkSelectedMsg{Bookmark: item.bookmark}
					}
				}
				return s, nil

			case "e":
				if item, ok := s.list.SelectedItem().(bookmarkItem); ok {
					bm := item.bookmark
					idx := item.index
					return s, func() tea.Msg {
						return BookmarkEditMsg{Bookmark: bm, Index: idx}
					}
				}
				return s, nil

			case "n":
				return s, func() tea.Msg { return BookmarkCreateMsg{} }

			case "x":
				if item, ok := s.list.SelectedItem().(bookmarkItem); ok {
					bm := item.bookmark
					idx := item.index
					// Remove from list UI. GlobalIndex is the item's position
					// in the unfiltered list; Index is its position among the
					// filtered items.
					filterCmd := s.removeBookmark(s.list.GlobalIndex())
					// Emit message for parent to handle persistence
					var statusCmd tea.Cmd
					if len(s.list.Items()) == 0 {
						statusCmd = s.list.NewStatusMessage("All bookmarks deleted")
					} else {
						statusCmd = s.list.NewStatusMessage("Deleted bookmark")
					}
					return s, tea.Batch(
						filterCmd,
						statusCmd,
						func() tea.Msg { return BookmarkDeletedMsg{Bookmark: bm, Index: idx} },
					)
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
func (s *BookmarkScreen) View() tea.View {
	return tea.NewView(style.RenderSubscreen(s.width, s.height, "Bookmarks", s.list.View()))
}

// SetSize updates the screen dimensions
func (s *BookmarkScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	s.list.SetSize(subscreenListSize(width, height))
}

// bookmarkItem represents a bookmark in the list
type bookmarkItem struct {
	bookmark Bookmark
	index    int
}

func (i bookmarkItem) FilterValue() string {
	// Include both name and address for filtering
	return i.bookmark.Name + " " + i.bookmark.Addr
}
func (i bookmarkItem) Title() string       { return i.bookmark.Name }
func (i bookmarkItem) Description() string { return i.bookmark.Addr }

// newBookmarkDelegate creates a custom delegate for bookmark list items
func newBookmarkDelegate() list.DefaultDelegate {
	d := list.NewDefaultDelegate()
	d.Styles = style.ListItemStyles

	// Add custom help text for bookmark-specific keys
	d.ShortHelpFunc = func() []key.Binding {
		return []key.Binding{
			key.NewBinding(
				key.WithKeys("enter"),
				key.WithHelp("enter", "choose"),
			),
			key.NewBinding(
				key.WithKeys("e"),
				key.WithHelp("e", "edit"),
			),
			key.NewBinding(
				key.WithKeys("n"),
				key.WithHelp("n", "new"),
			),
			key.NewBinding(
				key.WithKeys("x"),
				key.WithHelp("x", "delete"),
			),
		}
	}

	d.FullHelpFunc = func() [][]key.Binding {
		return [][]key.Binding{
			{
				key.NewBinding(
					key.WithKeys("enter"),
					key.WithHelp("enter", "choose"),
				),
				key.NewBinding(
					key.WithKeys("e"),
					key.WithHelp("e", "edit"),
				),
				key.NewBinding(
					key.WithKeys("n"),
					key.WithHelp("n", "new"),
				),
				key.NewBinding(
					key.WithKeys("/"),
					key.WithHelp("/", "filter"),
				),
			},
		}
	}

	return d
}

// removeBookmark removes the item at position globalIndex of the unfiltered
// list and renumbers the items after it, so each item's index keeps matching
// its bookmark's position in the saved bookmarks. While a filter is applied
// it returns the command that refilters the remaining items.
func (s *BookmarkScreen) removeBookmark(globalIndex int) tea.Cmd {
	items := s.list.Items()
	if globalIndex < 0 || globalIndex >= len(items) {
		return nil
	}
	remaining := make([]list.Item, 0, len(items)-1)
	for i, it := range items {
		if i == globalIndex {
			continue
		}
		if bm, ok := it.(bookmarkItem); ok {
			bm.index = len(remaining)
			it = bm
		}
		remaining = append(remaining, it)
	}
	return s.list.SetItems(remaining)
}

// restyle takes on the current theme after it changes.
func (s *BookmarkScreen) restyle() {
	s.list.SetDelegate(newBookmarkDelegate())
	style.StyleList(&s.list)
}
