package internal

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// Messages sent from FilesScreen to parent

// FilesCancelledMsg signals user wants to close files
type FilesCancelledMsg struct{}

// FilesDownloadMsg signals user wants to download a file or folder
type FilesDownloadMsg struct {
	FileName string
	FilePath []string
	IsFolder bool
}

// FilesGetInfoMsg signals user wants file info
type FilesGetInfoMsg struct {
	FileName string
	FilePath []string
}

// FilesUploadMsg signals user wants to upload a file
type FilesUploadMsg struct{}

// FilesOpenTasksMsg signals user wants to see the transfers
type FilesOpenTasksMsg struct{}

// FilesQuickviewMsg signals user wants to preview a file without saving it
type FilesQuickviewMsg struct {
	FileName string // the server's bytes for the name
	Label    string // the name decoded for display
	FilePath []string
	FileType hotline.FourCC
	FileSize int64
}

// FilesNavigateMsg signals user wants to navigate to a folder
type FilesNavigateMsg struct {
	Path []string
}

// FilesScreen is a self-contained BubbleTea model for browsing files
type FilesScreen struct {
	panelState
	searchEnabled bool
	search        *fileSearchPanel

	model         *Model
	list          list.Model
	width, height int

	// Screen-specific state
	filePath []string // Current folder path for navigation

	// moved says the next list is of another folder than the last one, and
	// cameFrom names the folder the user went up from, which the cursor
	// starts on; the cursor starts at the top of any other folder.
	moved    bool
	cameFrom string
}

// NewFilesScreen creates a new files screen
func NewFilesScreen(m *Model) *FilesScreen {
	s := &FilesScreen{
		model:    m,
		width:    m.width,
		height:   m.sessionScreenHeight(),
		filePath: []string{},
	}
	// Create empty list initially
	listWidth, listHeight := tableListSize(s.width, s.height)
	l := list.New([]list.Item{}, s.delegate(), listWidth, listHeight)
	style.StyleList(&l)
	l.SetFilteringEnabled(true)
	l.SetShowTitle(false)
	// The column header replaces the status bar, which would otherwise sit
	// between the header and the rows.
	l.SetShowStatusBar(false)
	l.SetShowHelp(true)
	l.DisableQuitKeybindings()

	s.list = l
	return s
}

// delegate creates the delegate that draws the files table for the folder on
// screen.
func (s *FilesScreen) delegate() fileDelegate {
	d := newFileDelegate(len(s.filePath) > 0)
	if s.searchEnabled {
		d.bindings = append(searchBindings(), d.bindings...)
	}
	return fileDelegate{
		columnDelegate: d,
		rows:           s.rows(),
		pictures:       s.model.terminalDrawsImages,
	}
}

// minTallFileRows is the height a list needs for tall rows. A shorter one
// would show too few files at a time.
const minTallFileRows = 18

// rows is how the table lays out its items: tall when it has pictures to show
// and the room for them.
func (s *FilesScreen) rows() fileRows {
	_, height := tableListSize(s.width, s.height)
	if !s.model.terminalDrawsImages() || height < minTallFileRows {
		return compactFileRows
	}
	return tallFileRows
}

// layout fits the table to the screen's size and to what the terminal draws.
func (s *FilesScreen) layout() {
	s.list.SetSize(tableListSize(s.width, s.height))
	s.list.SetDelegate(s.delegate())
}

// Init implements tea.Model
func (s *FilesScreen) Init() tea.Cmd {
	return nil
}

// Update implements ScreenModel
func (s *FilesScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	if s.search != nil {
		if _, resize := msg.(tea.WindowSizeMsg); !resize {
			return s, s.updateSearch(msg)
		}
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.SetSize(msg.Width, msg.Height)
		return s, nil

	case tea.KeyPressMsg:
		return s.handleKeys(msg)
	}

	// Delegate to internal components
	var cmd tea.Cmd
	s.list, cmd = s.list.Update(msg)
	return s, cmd
}

// View implements ScreenModel
func (s *FilesScreen) View() tea.View {
	if s.search != nil {
		return s.search.view(s)
	}
	content := lipgloss.JoinVertical(lipgloss.Left,
		newFileDelegate(false).Header(s.list.Width()),
		s.body(s.list.View(), "esc close"),
	)
	panel, images := s.placeFileIcons(style.RenderSubscreen(s.width, s.height, s.loadingTitle(s.title()), content))
	view := tea.NewView(panel)
	view.Images = images
	return view
}

// placeFileIcons finds the cells the files table keeps for icons in the
// rendered panel. It returns the panel with them blanked, and the icons that
// go there.
func (s *FilesScreen) placeFileIcons(panel string) (string, []tea.Image) {
	if !s.model.terminalDrawsImages() {
		return panel, nil
	}
	items := s.list.VisibleItems()
	next, end := s.list.Paginator.GetSliceBounds(len(items))
	layout := s.rows()
	marks := strings.Repeat(fileIconMark, layout.iconCols)
	var images []tea.Image
	lines := strings.Split(panel, "\n")
	for y, line := range lines {
		at := strings.Index(line, marks)
		if at < 0 || next >= end {
			continue
		}
		x := ansi.StringWidth(line[:at])
		if x != fileIconColumn() {
			continue // part of a name, not a mark
		}
		if file, ok := items[next].(fileItem); ok {
			img := s.model.iconImage(file.kind().iconID, layout.iconCols, layout.height, 1)
			img.X, img.Y = x, y
			images = append(images, img)
		}
		next++
		lines[y] = line[:at] + strings.Repeat(" ", layout.iconCols) + line[at+len(marks):]
	}
	return strings.Join(lines, "\n"), images
}

// fileIconColumn is the column of the panel that icons start in: inside its
// border and padding, after the table's cursor gutter.
func fileIconColumn() int {
	frame := style.SubScreenStyle
	return frame.GetBorderLeftSize() + frame.GetPaddingLeft() + columnGutter
}

// tableListSize is the size of a table's list, such as the files or the
// news, on a screen of the given size: a subscreen list, less the row the
// column header takes.
func tableListSize(width, height int) (int, int) {
	w, h := subscreenListSize(width, height)
	return w, max(h-1, 0)
}

// title is the panel's title: where the user is, as a breadcrumb from the
// top of the files. A path too long for the window keeps its end, which
// says where the user is, and loses its middle.
func (s *FilesScreen) title() string {
	title := "Files"
	for _, folder := range s.filePath {
		title += " › " + hotlineText([]byte(folder))
	}
	limit := max(s.width-12, 10)
	width := ansi.StringWidth(title)
	if width <= limit {
		return title
	}
	const head = "Files › …"
	return head + ansi.TruncateLeft(title, width-(limit-ansi.StringWidth(head)), "")
}

// SetSize updates dimensions
func (s *FilesScreen) SetSize(width, height int) {
	if s.search != nil {
		s.search.resize(width, height)
	}
	s.width = width
	s.height = height
	s.layout()
}

// handleKeys handles keyboard input
func (s *FilesScreen) handleKeys(msg tea.KeyPressMsg) (ScreenModel, tea.Cmd) {
	// Check for filtering state - let list handle most keys during filter
	if s.list.FilterState() == list.Filtering {
		if msg.String() == "esc" {
			// Let list handle esc to exit filtering
			var cmd tea.Cmd
			s.list, cmd = s.list.Update(msg)
			return s, cmd
		}
		// Pass all other keys to list during filtering
		var cmd tea.Cmd
		s.list, cmd = s.list.Update(msg)
		return s, cmd
	}

	switch msg.String() {
	case "s":
		if s.searchEnabled && !s.loading {
			s.search = newFileSearchPanel(s.width, s.height)
			return s, s.search.input.Focus()
		}
		return s, nil
	case "esc":
		// Reset file path when closing
		s.filePath = []string{}
		return s, func() tea.Msg { return FilesCancelledMsg{} }

	case "tab":
		// Get selected file for info
		if item, ok := s.list.SelectedItem().(fileItem); ok {
			path := make([]string, len(s.filePath))
			copy(path, s.filePath)
			name := item.name

			return s, func() tea.Msg {
				return FilesGetInfoMsg{
					FileName: name,
					FilePath: path,
				}
			}
		}
		return s, nil

	case "ctrl+t":
		return s, func() tea.Msg { return FilesOpenTasksMsg{} }

	case "ctrl+u":
		return s, func() tea.Msg { return FilesUploadMsg{} }

	case "space":
		// Preview the selected file
		if item, ok := s.list.SelectedItem().(fileItem); ok && !item.isFolder {
			preview := FilesQuickviewMsg{
				FileName: item.name,
				Label:    item.label,
				FilePath: append([]string(nil), s.filePath...),
				FileType: item.fileType,
				FileSize: item.size,
			}
			return s, func() tea.Msg { return preview }
		}
		return s, nil

	case "ctrl+d":
		// Download the selected file or folder
		if item, ok := s.list.SelectedItem().(fileItem); ok {
			path := make([]string, len(s.filePath))
			copy(path, s.filePath)
			name := item.name
			isFolder := item.isFolder

			return s, func() tea.Msg {
				return FilesDownloadMsg{
					FileName: name,
					FilePath: path,
					IsFolder: isFolder,
				}
			}
		}
		return s, nil

	case "backspace":
		// Go up a folder. The screen moves to the folder when the server
		// sends its list (SetFilePath), not before.
		if len(s.filePath) == 0 {
			return s, nil
		}
		path := append([]string(nil), s.filePath[:len(s.filePath)-1]...)
		return s, func() tea.Msg {
			return FilesNavigateMsg{Path: path}
		}

	case "enter":
		if item, ok := s.list.SelectedItem().(fileItem); ok {
			// Handle folder navigation
			if item.isFolder {
				path := append(append([]string(nil), s.filePath...), item.name)
				return s, func() tea.Msg {
					return FilesNavigateMsg{Path: path}
				}
			}

			// Handle file selection - initiate download
			path := make([]string, len(s.filePath))
			copy(path, s.filePath)
			name := item.name

			return s, func() tea.Msg {
				return FilesDownloadMsg{
					FileName: name,
					FilePath: path,
				}
			}
		}
		return s, nil
	}

	// Pass other keys to the list for navigation
	var cmd tea.Cmd
	s.list, cmd = s.list.Update(msg)
	return s, cmd
}

// SetFiles updates the file list with new files. A new list of the same
// folder keeps the cursor on the file it is on.
func (s *FilesScreen) SetFiles(files []hotline.FileNameWithInfo) {
	s.setFiles(files, nil)
}

func (s *FilesScreen) setFiles(files []hotline.FileNameWithInfo, sizes map[int]int64) {
	var items []list.Item
	cursor := -1
	selected := ""
	if s.moved {
		cursor = 0
		s.list.ResetFilter() // it was for the other folder's names
	} else if item, ok := s.list.SelectedItem().(fileItem); ok && s.list.FilterState() == list.Unfiltered {
		selected = item.name
	}
	for index, f := range files {
		size, ok := sizes[index]
		if !ok {
			size = int64(f.Size)
		}
		item := fileItem{
			name:     string(f.Name),
			label:    hotlineText(f.Name),
			isFolder: f.Type == "fldr",
			size:     size,
			fileType: f.Type,
			creator:  f.Creator,
		}
		if s.cameFrom != "" && item.isFolder && item.name == s.cameFrom {
			cursor = len(items)
		}
		if selected != "" && item.name == selected {
			cursor = len(items)
		}
		items = append(items, item)
	}

	setListItems(&s.list, items)
	if cursor >= 0 {
		s.list.Select(cursor)
	}
	s.moved, s.cameFrom = false, ""
	s.fill()
}

// unfinishedUpload returns the entry for an upload with this name that was cut
// off, if the folder shown has one.
func (s *FilesScreen) unfinishedUpload(name string) (fileItem, bool) {
	if s == nil || s.loading {
		return fileItem{}, false
	}
	for _, listed := range s.list.Items() {
		if item, ok := listed.(fileItem); ok && item.fileType == "HTft" && item.isNamed(name) {
			return item, true
		}
	}
	return fileItem{}, false
}

// GetFilePath returns the current file path
func (s *FilesScreen) GetFilePath() []string {
	return s.filePath
}

// SetFilePath sets the current file path, and shows the key that goes up a
// folder while there is one to go up to.
func (s *FilesScreen) SetFilePath(path []string) {
	s.moved = !slices.Equal(path, s.filePath)
	if s.moved {
		s.closeSearch()
	}
	s.cameFrom = ""
	if up := len(path); up == len(s.filePath)-1 && slices.Equal(path, s.filePath[:up]) {
		s.cameFrom = s.filePath[up]
	}
	s.filePath = path
	s.list.SetDelegate(s.delegate())
}

// restyle takes on the current theme after it changes.
func (s *FilesScreen) restyle() {
	if s.search != nil {
		style.StyleList(&s.search.list)
		styleChatInput(&s.search.input)
	}
	s.list.SetDelegate(s.delegate())
	style.StyleList(&s.list)
}
