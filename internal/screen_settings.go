package internal

import (
	"encoding/binary"
	"image"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// settingsKeyMap defines the keybindings for the settings screen
type settingsKeyMap struct {
	Tab    key.Binding
	Enter  key.Binding
	Escape key.Binding
}

func (k settingsKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Tab, k.Enter, k.Escape}
}

func (k settingsKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.Tab, k.Enter, k.Escape}}
}

func newSettingsKeyMap() settingsKeyMap {
	return settingsKeyMap{
		Tab:    key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next")),
		Enter:  key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "save")),
		Escape: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
	}
}

type Settings struct {
	Username   string     `yaml:"Username"`
	IconID     int        `yaml:"IconID"`
	Bookmarks  []Bookmark `yaml:"Bookmarks"`
	Trackers   []string   `yaml:"Trackers"`
	EnableBell bool       `yaml:"EnableBell"`
	// EnableSounds plays the classic sound effects. It is on by default,
	// also for a config file that leaves it out; see readConfig.
	EnableSounds bool `yaml:"EnableSounds"`
	// AutoReconnect keeps trying to reconnect to a server after its
	// connection drops.
	AutoReconnect bool   `yaml:"AutoReconnect"`
	DownloadDir   string `yaml:"DownloadDir"`
	DisableMouse  bool   `yaml:"DisableMouse"`
	Theme         string `yaml:"Theme"`
	// DisableUpdateCheck turns off the startup check for a newer release.
	// It is a "disable" setting so that configs written before it existed
	// get the check.
	DisableUpdateCheck bool `yaml:"DisableUpdateCheck"`
	// RefusePrivateChat asks servers not to pass on private chat
	// invitations, and declines any that arrive anyway.
	RefusePrivateChat bool `yaml:"RefusePrivateChat"`
	// LastServers are the servers we were logged in to when the app last
	// quit, in tab order. The home screen offers to rejoin them.
	LastServers []Bookmark `yaml:"LastServers,omitempty"`
}

// defaultUsername is the name of a user who has not picked one.
const defaultUsername = "unnamed"

var DefaultSettings = Settings{
	Username:     defaultUsername,
	IconID:       414,
	Trackers:     defaultTrackers,
	EnableSounds: true,
	Bookmarks: []Bookmark{
		{
			Name:     "The Mobius Strip",
			Addr:     "mobius.trtphotl.com:5500",
			Login:    "guest",
			Password: "",
		},
		{
			Name:     "MacDomain",
			Addr:     "hotline.system7today.com:5500",
			Login:    "guest",
			Password: "",
		},
	},
}

func (cp *Settings) IconBytes() []byte {
	iconBytes := make([]byte, 2)
	binary.BigEndian.PutUint16(iconBytes, uint16(cp.IconID))
	return iconBytes
}

func (cp *Settings) AddBookmark(name, addr, login, pass string, useTLS bool) {
	cp.Bookmarks = append(cp.Bookmarks, Bookmark{Name: name, Addr: addr, Login: login, Password: pass, TLS: useTLS})
}

// saveBookmark adds a bookmark, or, when there is already one of that name for
// the server and login, such as from an earlier try, gives that one the new
// password. Without a name, any for the server and login will do.
func (cp *Settings) saveBookmark(bookmark Bookmark) {
	for i, saved := range cp.Bookmarks {
		if sameBookmarkServer(saved, bookmark) && (bookmark.Name == "" || bookmark.Name == saved.Name) {
			if bookmark.Password != "" {
				cp.Bookmarks[i].Password = bookmark.Password
			}
			return
		}
	}
	cp.Bookmarks = append(cp.Bookmarks, bookmark)
}

// Messages sent from SettingsScreen to parent
type SettingsSavedMsg struct {
	Username     string
	IconID       int
	Trackers     []string
	DownloadDir  string
	EnableBell   bool
	EnableSounds bool
	DisableMouse bool
	// Theme is the chosen theme's name; empty keeps the current theme.
	Theme              string
	DisableUpdateCheck bool
	RefusePrivateChat  bool
	AutoReconnect      bool
}

type SettingsCancelledMsg struct{}

// SettingsScreen is a self-contained BubbleTea model for editing settings
type SettingsScreen struct {
	model         *Model
	form          *huh.Form
	iconField     *iconField
	picker        *iconPicker // shown instead of the form while open
	fit           formFit     // keeps the form inside the screen
	width, height int
	help          help.Model
	keys          settingsKeyMap

	// Form field values (bound to form inputs)
	username     string
	iconID       string
	trackers     string // separated by commas
	downloadDir  string
	enableBell   bool
	enableSounds bool
	enableMouse  bool
	theme        string

	enableUpdateCheck bool
	refusePrivateChat bool
	autoReconnect     bool
}

// buildSettingsForm creates a Huh form for editing settings
// defaultDownloadDir is shown as the download directory's placeholder, since
// leaving the field blank selects it.
func buildSettingsForm(username *string, icon *iconField, trackers, downloadDir *string, defaultDownloadDir string, theme *string, enableBell, enableSounds, enableMouse, autoReconnect, enableUpdateCheck, refusePrivateChat *bool) *huh.Form {
	downloadPlaceholder := "Download Directory"
	if defaultDownloadDir != "" {
		downloadPlaceholder = defaultDownloadDir
	}
	return huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Key("username").
				Title("Your Name").
				Placeholder("Your Name").
				Value(username),

			icon,

			huh.NewInput().
				Key("trackers").
				Title("Trackers").
				Description("Separate them with commas.").
				Placeholder(defaultTracker).
				Value(trackers),

			huh.NewInput().
				Key("downloadDir").
				Title("Download Directory").
				Description("Leave blank for the default.").
				Placeholder(downloadPlaceholder).
				Value(downloadDir),

			huh.NewSelect[string]().
				Key("theme").
				Title("Theme").
				Description("←/→ to choose").
				Options(huh.NewOptions(style.ThemeNames()...)...).
				Inline(true).
				Value(theme),

			newFormConfirm().
				Key("enableBell").
				Title("Terminal Bell").
				Affirmative("On").
				Negative("Off").
				Value(enableBell),

			newFormConfirm().
				Key("enableSounds").
				Title("Sounds").
				Affirmative("On").
				Negative("Off").
				Value(enableSounds),

			newFormConfirm().
				Key("enableMouse").
				Title("Mouse").
				Description("Click tabs and users, scroll with the wheel. Hold shift (option in iTerm2) to select text.").
				Affirmative("On").
				Negative("Off").
				Value(enableMouse),

			newFormConfirm().
				Key("autoReconnect").
				Title("Reconnect Automatically").
				Description("Keep trying when the connection to a server drops.").
				Affirmative("On").
				Negative("Off").
				Value(autoReconnect),

			newFormConfirm().
				Key("refusePrivateChat").
				Title("Private Chat Invitations").
				Description("Refuse them, and servers tell whoever invites you.").
				Affirmative("Refuse").
				Negative("Allow").
				Value(refusePrivateChat),

			newFormConfirm().
				Key("enableUpdateCheck").
				Title("Check for Updates").
				Description("Look for a newer release when the client starts.").
				Affirmative("On").
				Negative("Off").
				Value(enableUpdateCheck),
		),
	).
		WithWidth(50).
		WithShowHelp(false).
		WithShowErrors(true).
		WithKeyMap(enterSubmitsKeyMap()).
		WithTheme(style.FormTheme)
}

// NewSettingsScreen creates a new settings screen with current settings values
func NewSettingsScreen(prefs *Settings, m *Model) (*SettingsScreen, tea.Cmd) {
	screen := &SettingsScreen{
		model:        m,
		width:        m.width,
		height:       m.height,
		help:         style.NewHelp(),
		keys:         newSettingsKeyMap(),
		username:     prefs.Username,
		iconID:       strconv.Itoa(prefs.IconID),
		trackers:     strings.Join(prefs.Trackers, ", "),
		downloadDir:  prefs.DownloadDir,
		enableBell:   prefs.EnableBell,
		enableSounds: prefs.EnableSounds,
		enableMouse:  !prefs.DisableMouse,
		theme:        style.CurrentTheme.Name,

		enableUpdateCheck: !prefs.DisableUpdateCheck,
		refusePrivateChat: prefs.RefusePrivateChat,
		autoReconnect:     prefs.AutoReconnect,
	}

	return screen, screen.buildForm()
}

// buildForm makes the form, showing the screen's current values.
func (s *SettingsScreen) buildForm() tea.Cmd {
	s.iconField = newIconField(&s.iconID, s.model.terminalDrawsImages)
	s.form = buildSettingsForm(&s.username, s.iconField, &s.trackers, &s.downloadDir, s.model.defaultDownloadDir, &s.theme, &s.enableBell, &s.enableSounds, &s.enableMouse, &s.autoReconnect, &s.enableUpdateCheck, &s.refusePrivateChat)
	cmd := s.form.Init()
	s.fit = newFormFit(s.form, 50, 6)
	s.form = s.fit.apply(s.form, s.width, s.height)
	return cmd
}

// submit sends the settings and makes the form anew: the user comes back to
// it if saving fails, and Huh draws nothing for a submitted form.
func (s *SettingsScreen) submit() tea.Cmd {
	cmd := s.handleSubmit()
	_ = s.buildForm() // only starts the cursor blinking
	return cmd
}

// Init implements tea.Model
func (s *SettingsScreen) Init() tea.Cmd {
	cmd := s.form.Init()
	return cmd
}

// openPicker shows the grid of icons, starting at the chosen one.
func (s *SettingsScreen) openPicker() {
	id, _ := strconv.Atoi(s.iconID)
	s.picker = newIconPicker(s.model, id, s.width, s.height)
}

// updatePicker passes a message to the icon picker and, once an icon is
// chosen, puts it in the form.
func (s *SettingsScreen) updatePicker(msg tea.Msg) tea.Cmd {
	result, cmd := s.picker.update(msg)
	switch result {
	case iconPickerChosen:
		if icon, ok := s.picker.selectedIcon(); ok {
			s.iconField.set(icon.ID)
		}
		s.picker = nil
		s.redrawForm()
	case iconPickerClosed:
		s.picker = nil
	}
	return cmd
}

// redrawForm draws the form again after a field changed other than through
// the form's Update, since Huh keeps what it drew last.
func (s *SettingsScreen) redrawForm() {
	if form, _ := s.form.Update(nil); form != nil {
		s.form = form.(*huh.Form)
	}
}

// imageSupportChanged lays the screen out again once the terminal says how it
// draws pictures.
func (s *SettingsScreen) imageSupportChanged() {
	if s.picker != nil {
		s.picker.setSize(s.width, s.height)
	}
	s.redrawForm()
}

// Update implements ScreenModel
func (s *SettingsScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		s.SetSize(size.Width, size.Height)
		return s, nil
	}
	if s.picker != nil {
		return s, s.updatePicker(msg)
	}
	switch msg := msg.(type) {

	case tea.KeyPressMsg:
		switch msg.String() {
		case "esc":
			return s, func() tea.Msg { return SettingsCancelledMsg{} }
		case "space":
			if s.iconField.focused {
				s.openPicker()
				return s, nil
			}
		case "enter":
			// First update the form to commit the current field's value
			form, _ := s.form.Update(msg)
			if f, ok := form.(*huh.Form); ok {
				s.form = f
			}
			// Then submit the form immediately
			s.form.NextGroup()
			if s.form.State == huh.StateCompleted {
				return s, s.submit()
			}
			return s, nil
		}
	}

	// Update the form
	form, cmd := s.form.Update(msg)
	if f, ok := form.(*huh.Form); ok {
		s.form = f
	}

	// Check if form is complete
	if s.form.State == huh.StateCompleted {
		return s, s.submit()
	}

	return s, cmd
}

// handleSubmit processes the form submission
func (s *SettingsScreen) handleSubmit() tea.Cmd {
	// Read values from struct fields (bound to form inputs)
	username := s.username
	trackers := parseTrackers(s.trackers)
	downloadDir := s.downloadDir
	enableBell := s.enableBell
	enableSounds := s.enableSounds
	disableMouse := !s.enableMouse
	disableUpdateCheck := !s.enableUpdateCheck
	refusePrivateChat := s.refusePrivateChat
	autoReconnect := s.autoReconnect
	theme := s.theme

	iconID := 0
	if id, err := strconv.Atoi(s.iconID); err == nil {
		iconID = id
	}

	return func() tea.Msg {
		return SettingsSavedMsg{
			Username:     username,
			IconID:       iconID,
			Trackers:     trackers,
			DownloadDir:  downloadDir,
			EnableBell:   enableBell,
			EnableSounds: enableSounds,
			DisableMouse: disableMouse,
			Theme:        theme,

			DisableUpdateCheck: disableUpdateCheck,
			RefusePrivateChat:  refusePrivateChat,
			AutoReconnect:      autoReconnect,
		}
	}
}

// View implements ScreenModel
func (s *SettingsScreen) View() tea.View {
	if s.picker != nil {
		return s.picker.view()
	}
	content := lipgloss.JoinVertical(
		lipgloss.Left,
		s.form.View(),
		"",
		s.help.View(s.keys),
	)
	panel, x, y, rows := placeIconPreview(style.RenderSubscreen(s.width, s.height, "Settings", content))
	view := tea.NewView(panel)
	if id := s.iconField.id(); id >= 0 && rows[0] < rows[1] {
		img := s.model.iconImage(id, previewCols, previewRows, 1)
		img.X, img.Y = x, y
		if rows[1]-rows[0] < previewRows {
			clip := image.Rect(x, rows[0], x+previewCols, rows[1])
			img.Clip = &clip
		}
		view.Images = []tea.Image{img}
	}
	return view
}

// SetSize updates the screen dimensions
func (s *SettingsScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	if s.form != nil {
		s.form = s.fit.apply(s.form, width, height)
	}
	if s.picker != nil {
		s.picker.setSize(width, height)
	}
}

// restyle takes on the current theme after it changes.
func (s *SettingsScreen) restyle() {
	if s.form != nil {
		s.form = s.form.WithTheme(style.FormTheme)
	}
	s.help.Styles = style.HelpStyles
	if s.picker != nil {
		s.picker.restyle()
	}
}
