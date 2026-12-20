package internal

import (
	"charm.land/bubbles/v2/filepicker"
	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// Messages sent from FilePickerScreen to parent

// filePickerUploadKey uploads the highlighted entry, whether file or folder.
// Enter keeps its usual meaning: open a folder, or upload a file.
const filePickerUploadKey = "ctrl+u"

// filePickerKeyMap defines key bindings for the file picker help display
type filePickerKeyMap struct {
	Open   key.Binding
	Upload key.Binding
	Back   key.Binding
	Cancel key.Binding
}

func (k filePickerKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Upload, k.Cancel, moreHelpBinding}
}

func (k filePickerKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.Open, k.Back}, {k.Upload, k.Cancel, lessHelpBinding}}
}

// FilePickerFileSelectedMsg signals user selected a file or folder for upload
type FilePickerFileSelectedMsg struct {
	Path string
}

// FilePickerCancelledMsg signals user cancelled the file picker
type FilePickerCancelledMsg struct{}

// FilePickerScreen is a self-contained BubbleTea model for selecting files to upload
type FilePickerScreen struct {
	filePicker    filepicker.Model
	help          help.Model
	keys          filePickerKeyMap
	width, height int

	// Remember last location for next time
	lastLocation string
}

// NewFilePickerScreen creates a new file picker screen
func NewFilePickerScreen(startDir string, m *Model) *FilePickerScreen {
	fp := filepicker.New()
	fp.AllowedTypes = []string{} // Allow all file types
	fp.CurrentDirectory = startDir
	fp.ShowHidden = false
	fp.ShowPermissions = false
	fp.SetHeight(20)
	// The picker only records a selection for keys bound to both Open and
	// Select, so the upload key is added to each.
	fp.KeyMap.Open = key.NewBinding(key.WithKeys("l", "right", "enter", filePickerUploadKey), key.WithHelp("l", "open"))
	fp.KeyMap.Select = key.NewBinding(key.WithKeys("enter", filePickerUploadKey), key.WithHelp("enter", "select"))

	screen := &FilePickerScreen{
		filePicker: fp,
		help:       style.NewHelp(),
		keys: filePickerKeyMap{
			Open:   key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open/upload file")),
			Upload: key.NewBinding(key.WithKeys(filePickerUploadKey), key.WithHelp(filePickerUploadKey, "upload file/folder")),
			Back:   key.NewBinding(key.WithKeys("h", "left"), key.WithHelp("h", "back")),
			Cancel: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		},
		width:        m.width,
		height:       m.height,
		lastLocation: startDir,
	}
	screen.layout()
	return screen
}

// Init implements tea.Model
func (s *FilePickerScreen) Init() tea.Cmd {
	cmd := s.filePicker.Init()
	return cmd
}

// Update implements ScreenModel
func (s *FilePickerScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.SetSize(msg.Width, msg.Height)
		return s, nil

	case tea.KeyPressMsg:
		return s.handleKeys(msg)
	}

	// Delegate to internal component
	var cmd tea.Cmd
	s.filePicker, cmd = s.filePicker.Update(msg)
	return s, cmd
}

// View implements ScreenModel
func (s *FilePickerScreen) View() tea.View {
	content := lipgloss.NewStyle().Width(s.contentWidth()).Render(
		lipgloss.JoinVertical(lipgloss.Left, s.filePicker.View(), "", s.help.View(s.keys)),
	)
	return tea.NewView(style.RenderSubscreen(s.width, s.height, "Select file or folder to upload", content))
}

// contentWidth is the width of the picker and its help.
func (s *FilePickerScreen) contentWidth() int {
	return max(s.width-24, 20)
}

// layout sizes the picker to leave room for the frame, a blank line and the
// help, which takes more rows while it shows every key.
func (s *FilePickerScreen) layout() {
	s.help.SetWidth(s.contentWidth())
	helpRows := lipgloss.Height(s.help.View(s.keys))
	s.filePicker.SetHeight(max(s.height-subscreenChromeRows-1-helpRows, 1))
}

// SetSize updates dimensions
func (s *FilePickerScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	s.layout()
}

// handleKeys handles keyboard input
func (s *FilePickerScreen) handleKeys(msg tea.KeyPressMsg) (ScreenModel, tea.Cmd) {
	switch msg.String() {
	case "?":
		s.help.ShowAll = !s.help.ShowAll
		s.layout()
		return s, nil
	case "esc":
		return s, func() tea.Msg { return FilePickerCancelledMsg{} }
	}

	// Folders are only selectable with the upload key; enter opens them. The
	// picker keeps its last selection, so clear it before every key press.
	s.filePicker.DirAllowed = msg.String() == filePickerUploadKey
	s.filePicker.Path = ""
	// Selecting a folder also opens it, so note where the selection was made.
	selectionDir := s.filePicker.CurrentDirectory

	// Update file picker with key
	var cmd tea.Cmd
	s.filePicker, cmd = s.filePicker.Update(msg)

	// Check if file was selected
	if didSelect, path := s.filePicker.DidSelectFile(msg); didSelect && path != "" {
		// Remember location for next time
		s.lastLocation = selectionDir
		selectedPath := path
		return s, func() tea.Msg {
			return FilePickerFileSelectedMsg{Path: selectedPath}
		}
	}

	// Check for disabled file (means user hit 'q' or similar to quit)
	if didSelect, _ := s.filePicker.DidSelectDisabledFile(msg); didSelect {
		return s, func() tea.Msg { return FilePickerCancelledMsg{} }
	}

	return s, cmd
}

// GetLastLocation returns the last directory location
func (s *FilePickerScreen) GetLastLocation() string {
	return s.lastLocation
}

// restyle takes on the current theme after it changes.
func (s *FilePickerScreen) restyle() {
	s.help.Styles = style.HelpStyles
}
