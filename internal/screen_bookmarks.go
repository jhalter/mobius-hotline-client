package internal

import (
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

type Bookmark struct {
	Name     string `yaml:"Name"`
	Addr     string `yaml:"Addr"`
	Login    string `yaml:"Login"`
	Password string `yaml:"Password"`
	TLS      bool   `yaml:"TLS"`
	UTF8     bool   `yaml:"UTF8,omitempty"` // send text as UTF-8, not Mac Roman
}

// Messages sent from BookmarkScreen to parent
type BookmarkSelectedMsg struct {
	Bookmark Bookmark
}

// BookmarkOpenMsg asks for the join form filled in with a bookmark.
type BookmarkOpenMsg struct {
	Bookmark Bookmark
}

type BookmarkEditMsg struct {
	Bookmark Bookmark
	Index    int
}

type BookmarkCreateMsg struct{}

type BookmarkCancelledMsg struct{}

// BookmarkDeleteRequestedMsg asks to delete a bookmark, once the user has
// confirmed it.
type BookmarkDeleteRequestedMsg BookmarkDeletedMsg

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
	l := list.New(items, newBookmarkDelegate(bookmarks, listWidth), listWidth, listHeight)
	style.StyleList(&l)
	l.SetFilteringEnabled(true)
	l.SetShowStatusBar(false)
	l.SetShowTitle(false)
	l.SetShowHelp(true)
	l.DisableQuitKeybindings()

	screen := &BookmarkScreen{
		list:   l,
		width:  m.width,
		height: m.height,
	}
	screen.fitList()
	return screen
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

			case "o":
				if item, ok := s.list.SelectedItem().(bookmarkItem); ok {
					return s, func() tea.Msg { return BookmarkOpenMsg{Bookmark: item.bookmark} }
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
					request := BookmarkDeleteRequestedMsg{Bookmark: item.bookmark, Index: item.index}
					return s, func() tea.Msg { return request }
				}
				return s, nil
			}
		}
	}

	// Delegate all other messages to the list. Showing all the help takes
	// more rows, so the list is fitted again after.
	var cmd tea.Cmd
	s.list, cmd = s.list.Update(msg)
	s.fitList()
	return s, cmd
}

// View implements ScreenModel
func (s *BookmarkScreen) View() tea.View {
	content := lipgloss.JoinVertical(lipgloss.Left,
		s.delegate().Header(s.list.Width()),
		s.list.View(),
	)
	return tea.NewView(style.RenderSubscreen(s.width, s.height, "Bookmarks", content))
}

// SetSize updates the screen dimensions
func (s *BookmarkScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	s.fitList()
}

// fitList sizes the list to its bookmarks rather than the window, so a few
// bookmarks get a small panel: as wide as the columns and the help line need
// and tall enough for every bookmark on one page, up to what the window has
// room for. The column header takes a row of the space a subscreen list may
// have.
func (s *BookmarkScreen) fitList() {
	maxWidth, maxHeight := subscreenListSize(s.width, s.height)
	maxHeight = max(maxHeight-1, 1)
	delegate := s.delegateFor(maxWidth)
	s.list.SetDelegate(delegate)
	width := min(max(delegate.naturalWidth(), s.shortHelpWidth()), maxWidth)

	// The list takes its title, help and pagination rows from its height,
	// so try heights until a page holds every bookmark.
	want := max(len(s.list.Items()), 1)
	height := maxHeight
	for h := want; h < maxHeight; h++ {
		trial := s.list
		trial.SetSize(width, h)
		if trial.Paginator.PerPage >= want {
			height = h
			break
		}
	}
	s.list.SetSize(width, height)
}

// shortHelpWidth is the width of the list's one-line help when nothing is
// cut from it.
func (s *BookmarkScreen) shortHelpWidth() int {
	h := s.list.Help
	h.SetWidth(0) // no limit
	return lipgloss.Width(h.ShortHelpView(s.list.ShortHelp()))
}

// delegate is the delegate for the list's bookmarks as they are now, at the
// list's width.
func (s *BookmarkScreen) delegate() bookmarkDelegate {
	return s.delegateFor(s.list.Width())
}

// delegateFor is the delegate for the list's bookmarks as they are now, in
// a list maxWidth wide.
func (s *BookmarkScreen) delegateFor(maxWidth int) bookmarkDelegate {
	bookmarks := make([]Bookmark, 0, len(s.list.Items()))
	for _, it := range s.list.Items() {
		if bm, ok := it.(bookmarkItem); ok {
			bookmarks = append(bookmarks, bm.bookmark)
		}
	}
	return newBookmarkDelegate(bookmarks, maxWidth)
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

// Cells renders the bookmark as a row: its name, with a lock after it when
// it connects over TLS, its address and its login.
func (i bookmarkItem) Cells() []string {
	name := i.bookmark.Name
	if i.bookmark.TLS {
		name += " 🔒"
	}
	login := i.bookmark.Login
	if login == "" {
		login = "guest"
	}
	return []string{name, i.bookmark.Addr, login}
}

// Widest a bookmark column gets: longer names and addresses are cut short.
const (
	bookmarkNameMaxWidth = 30
	bookmarkAddrMaxWidth = 30
)

// bookmarkLoginMinWidth is the narrowest the login column gets, which is
// the narrowest columnDelegate makes the column that takes the rest.
const bookmarkLoginMinWidth = 8

// bookmarkDelegate draws bookmarks as a table whose columns fit them.
type bookmarkDelegate struct {
	columnDelegate
	loginWidth int // the longest login, which the last column may show
}

// newBookmarkDelegate creates the delegate for a list of bookmarks, with
// the name and address columns as wide as the bookmarks need, or narrower to
// fit a list maxWidth wide. The login column takes the rest of the row.
func newBookmarkDelegate(bookmarks []Bookmark, maxWidth int) bookmarkDelegate {
	nameWidth, addrWidth, loginWidth := len("Name"), len("Address"), len("Login")
	for _, bm := range bookmarks {
		cells := bookmarkItem{bookmark: bm}.Cells()
		nameWidth = max(nameWidth, ansi.StringWidth(cells[0]))
		addrWidth = max(addrWidth, ansi.StringWidth(cells[1]))
		loginWidth = max(loginWidth, ansi.StringWidth(cells[2]))
	}
	nameWidth, addrWidth = min(nameWidth, bookmarkNameMaxWidth), min(addrWidth, bookmarkAddrMaxWidth)
	// The row's cursor gutter, a space after each column and the login
	// column, which is never narrower than bookmarkLoginMinWidth, take the
	// rest; a narrow list shares what is left between name and address.
	if room := maxWidth - 2 - 3 - bookmarkLoginMinWidth; nameWidth+addrWidth > room {
		name := max(room*nameWidth/(nameWidth+addrWidth), 4)
		nameWidth, addrWidth = name, max(room-name, 4)
	}
	columns := []listColumn{
		{Title: "Name", Width: nameWidth},
		{Title: "Address", Width: addrWidth},
		{Title: "Login"},
	}
	bindings := []key.Binding{
		key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "connect")),
		key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "options")),
		key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit")),
		key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "new")),
		key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "delete")),
	}
	return bookmarkDelegate{columnDelegate: newColumnDelegate(columns, bindings...), loginWidth: loginWidth}
}

// naturalWidth is the width of a list that shows every column in full, with
// room in the login column for the longest login.
func (d bookmarkDelegate) naturalWidth() int {
	// The row's cursor gutter, and the fixed columns with the space after
	// each, are what widths leaves for the login column, less one.
	width := 2 + 1
	for _, column := range d.columns {
		if column.Width > 0 {
			width += column.Width + 1
		}
	}
	return width + d.loginWidth
}

// deleteBookmark removes the row of the bookmark at index in the unfiltered
// list, and says so.
func (s *BookmarkScreen) deleteBookmark(index int) tea.Cmd {
	filterCmd := s.removeBookmark(index)
	s.fitList()
	status := "Deleted bookmark"
	if len(s.list.Items()) == 0 {
		status = "All bookmarks deleted"
	}
	return tea.Batch(filterCmd, s.list.NewStatusMessage(status))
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
	s.list.SetDelegate(s.delegate())
	style.StyleList(&s.list)
}
