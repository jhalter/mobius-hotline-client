package internal

import (
	"bytes"
	"encoding/binary"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/mobius-hotline-client/internal/style"
	"github.com/jhalter/mobius/hotline"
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

// FilesQuickviewMsg signals user wants to preview a file without saving it
type FilesQuickviewMsg struct {
	FileName string // the server's bytes for the name
	Label    string // the name decoded for display
	FilePath []string
	FileType [4]byte
	FileSize uint32
}

// FilesNavigateMsg signals user wants to navigate to a folder
type FilesNavigateMsg struct {
	Path []string
}

// FilesScreen is a self-contained BubbleTea model for browsing files
type FilesScreen struct {
	list          list.Model
	width, height int

	// Screen-specific state
	filePath []string // Current folder path for navigation
}

// NewFilesScreen creates a new files screen
func NewFilesScreen(m *Model) *FilesScreen {
	// Create empty list initially
	delegate := newFileDelegate()
	listWidth, listHeight := subscreenListSize(m.width, m.sessionScreenHeight())
	l := list.New([]list.Item{}, delegate, listWidth, listHeight)
	style.StyleList(&l)
	l.SetFilteringEnabled(true)
	l.SetShowTitle(false)
	l.SetShowStatusBar(true)
	l.SetShowHelp(true)
	l.DisableQuitKeybindings()

	return &FilesScreen{
		list:     l,
		width:    m.width,
		height:   m.sessionScreenHeight(),
		filePath: []string{},
	}
}

// Init implements tea.Model
func (s *FilesScreen) Init() tea.Cmd {
	return nil
}

// Update implements ScreenModel
func (s *FilesScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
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
	return tea.NewView(style.RenderSubscreen(s.width, s.height, "Files", s.list.View()))
}

// SetSize updates dimensions
func (s *FilesScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	s.list.SetSize(subscreenListSize(width, height))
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
	case "esc":
		// Reset file path when closing
		s.filePath = []string{}
		return s, func() tea.Msg { return FilesCancelledMsg{} }

	case "tab":
		// Get selected file for info
		if item, ok := s.list.SelectedItem().(fileItem); ok {
			// Don't allow file info on the "<- Back" option
			if item.name == "<- Back" {
				return s, nil
			}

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
		if item, ok := s.list.SelectedItem().(fileItem); ok && item.name != "<- Back" {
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

	case "enter":
		if item, ok := s.list.SelectedItem().(fileItem); ok {
			// Handle "<- Back" option
			if item.name == "<- Back" {
				if len(s.filePath) > 0 {
					s.filePath = s.filePath[:len(s.filePath)-1]
				}
				path := make([]string, len(s.filePath))
				copy(path, s.filePath)
				return s, func() tea.Msg {
					return FilesNavigateMsg{Path: path}
				}
			}

			// Handle folder navigation
			if item.isFolder {
				s.filePath = append(s.filePath, item.name)
				path := make([]string, len(s.filePath))
				copy(path, s.filePath)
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

// SetFiles updates the file list with new files
func (s *FilesScreen) SetFiles(files []hotline.FileNameWithInfo) {
	var items []list.Item

	// Add "<- Back" option if we're in a subfolder
	if len(s.filePath) > 0 {
		items = append(items, fileItem{
			name:     "<- Back",
			isFolder: true,
			size:     0,
		})
	}

	// Add the files
	for _, f := range files {
		items = append(items, fileItem{
			name:     string(f.Name),
			label:    hotlineText(f.Name),
			isFolder: bytes.Equal(f.Type[:], []byte("fldr")),
			size:     binary.BigEndian.Uint32(f.FileSize[:]),
			fileType: f.Type,
			creator:  f.Creator,
		})
	}

	s.list.SetItems(items)
}

// GetFilePath returns the current file path
func (s *FilesScreen) GetFilePath() []string {
	return s.filePath
}

// SetFilePath sets the current file path
func (s *FilesScreen) SetFilePath(path []string) {
	s.filePath = path
}

// restyle takes on the current theme after it changes.
func (s *FilesScreen) restyle() {
	s.list.SetDelegate(newFileDelegate())
	style.StyleList(&s.list)
}
