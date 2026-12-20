package internal

import (
	"encoding/binary"
	"fmt"
	"image"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/stopwatch"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/mobius-hotline-client/internal/style"
	"github.com/jhalter/mobius/hotline"
)

// Messages sent from ServerScreen to parent

// ServerDisconnectRequestedMsg signals user wants to disconnect
type ServerDisconnectRequestedMsg struct{}

// ServerSendChatMsg signals user wants to send a chat message
type ServerSendChatMsg struct {
	Text string
}

// ServerOpenNewsMsg signals user wants to open news
type ServerOpenNewsMsg struct{}

// ServerOpenMessageBoardMsg signals user wants to open message board
type ServerOpenMessageBoardMsg struct{}

// ServerOpenFilesMsg signals user wants to open files
type ServerOpenFilesMsg struct{}

// ServerOpenAccountsMsg signals user wants to open accounts
type ServerOpenAccountsMsg struct{}

// ServerComposeMessageMsg signals user wants to compose a private message
type ServerComposeMessageMsg struct {
	TargetUserID [2]byte
}

// ServerOpenTasksMsg signals user wants to open tasks screen
type ServerOpenTasksMsg struct{}

// Server screen layout.
const (
	minUserPaneWidth = 25 // user list content width in narrow windows
	maxUserPaneWidth = 36 // user list content width in wide windows
	chatGutterWidth  = 6  // "15:04 " timestamp gutter
	// chatChromeLines is the rows around the chat viewport: the chat pane's
	// borders, the input box, the help line and the status bar.
	chatChromeLines = 7
)

// userPaneWidthFor is the user list's content width in a window width wide:
// a quarter of the window, within bounds.
func userPaneWidthFor(width int) int {
	return min(max(width/4, minUserPaneWidth), maxUserPaneWidth)
}

// sideColumnWidthFor is the columns taken by everything right of the chat
// viewport: the chat pane's border and padding, and the user pane.
func sideColumnWidthFor(width int) int {
	return userPaneWidthFor(width) + 5
}

// userPaneWidth is the user list's content width.
func (s *ServerScreen) userPaneWidth() int {
	return userPaneWidthFor(s.width)
}

// serverScreenKeyMap defines key bindings for the server UI help display
type serverScreenKeyMap struct {
	News         key.Binding
	MessageBoard key.Binding
	Files        key.Binding
	Tasks        key.Binding
	Logs         key.Binding
	Accounts     key.Binding
	Disconnect   key.Binding
	JumpToLatest key.Binding
	Send         key.Binding
	FocusUsers   key.Binding
	FocusChat    key.Binding
	Scroll       key.Binding
	Page         key.Binding
	TopBottom    key.Binding
	Message      key.Binding
	Help         key.Binding
	CloseHelp    key.Binding
	SwitchTab    key.Binding
	QuickMenu    key.Binding
	Quit         key.Binding
}

func (k serverScreenKeyMap) ShortHelp() []key.Binding {
	var bindings []key.Binding
	if k.FocusUsers.Enabled() {
		bindings = append(bindings, k.FocusUsers)
	} else if k.FocusChat.Enabled() {
		bindings = append(bindings, k.FocusChat)
	}
	bindings = append(bindings, k.MessageBoard)
	if k.News.Enabled() {
		bindings = append(bindings, k.News)
	}
	bindings = append(bindings, k.Files, k.Logs)
	if k.Accounts.Enabled() {
		bindings = append(bindings, k.Accounts)
	}
	// Disconnect and JumpToLatest share esc; only one is enabled at a time.
	bindings = append(bindings, k.Disconnect, k.JumpToLatest)
	if k.Help.Enabled() {
		bindings = append(bindings, k.Help)
	}
	return bindings
}

func (k serverScreenKeyMap) FullHelp() [][]key.Binding {
	focus := k.FocusUsers
	if k.FocusChat.Enabled() {
		focus = k.FocusChat
	}
	return [][]key.Binding{
		{k.Send, focus, k.Message, k.Scroll, k.Page, k.TopBottom},
		{k.MessageBoard, k.News, k.Files, k.Tasks, k.Accounts, k.Logs},
		{k.SwitchTab, k.QuickMenu, k.Disconnect, k.JumpToLatest, k.CloseHelp, k.Quit},
	}
}

// chatKind says how a chat entry is drawn.
type chatKind int

const (
	chatPlain     chatKind = iota // text drawn as given
	chatSpeech                    // "name: message" from a user
	chatMention                   // speech that mentions the user
	chatBroadcast                 // a server notice, wrapped in <<< >>>
	chatSystem                    // the client's own notice, such as a join
)

// ServerScreen represents the main server UI after connecting
type ServerScreen struct {
	// Bubble Tea components
	chatViewport viewport.Model
	chatInput    textinput.Model
	userViewport viewport.Model
	help         help.Model
	keys         serverScreenKeyMap
	uptime       stopwatch.Model

	// Screen dimensions
	width, height int

	// Reference to parent model for callbacks
	model *Model

	// Screen-specific state
	chatMessages    []string    // Text of each chat entry, styled when the chat is rebuilt
	chatKinds       []chatKind  // How each entry in chatMessages is drawn
	chatTimes       []time.Time // Arrival time of each entry in chatMessages
	chatContent     string      // Rendered chat content
	chatGutter      []string    // Timestamp gutter for each rendered chat line
	chatError       string      // Last local outbound chat failure
	chatPad         int         // Blank lines above the chat that hold it to the bottom of the pane
	chatUnread      int         // Messages received while scrolled back
	focusOnUserList bool        // true = user list focused, false = chat input focused
	selectedUserIdx int         // index of selected user in userList
	serverName      string      // Connected server name
	userList        []hotline.User
	banner          serverBanner // Server banner shown at the top of the chat, if any
	bannerFrame     int          // Banner frame on screen
	bannerSeq       int          // Identifies the banner the frame ticks belong to
	bannerRows      int          // Rows the banner takes
	bannerFit       tea.Fit      // How the banner fills its rows
}

// NewServerScreen creates a new server screen
func NewServerScreen(m *Model) *ServerScreen {
	chatInput := textinput.New()
	chatInput.Placeholder = "Say something nice…"
	chatInput.Prompt = "❯ "
	chatInput.SetWidth(80)
	styleChatInput(&chatInput)
	// The terminal draws the cursor itself: a blinking bar in the theme's
	// color, rather than a block painted into the text.
	chatInput.SetVirtualCursor(false)
	chatInput.Focus()

	keys := serverScreenKeyMap{
		MessageBoard: key.NewBinding(
			key.WithKeys("ctrl+b"),
			key.WithHelp("ctrl+b", "message board"),
		),
		News: key.NewBinding(
			key.WithKeys("ctrl+n"),
			key.WithHelp("ctrl+n", "news"),
		),
		Files: key.NewBinding(
			key.WithKeys("ctrl+f"),
			key.WithHelp("ctrl+f", "files"),
		),
		Tasks: key.NewBinding(
			key.WithKeys("ctrl+t"),
			key.WithHelp("ctrl+t", "transfers"),
		),
		Logs: key.NewBinding(
			key.WithKeys("ctrl+l"),
			key.WithHelp("ctrl+l", "logs"),
		),
		Accounts: key.NewBinding(
			key.WithKeys("ctrl+a"),
			key.WithHelp("ctrl+a", "accounts"),
		),
		Disconnect: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "disconnect"),
		),
		JumpToLatest: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "latest"),
			key.WithDisabled(),
		),
		Send: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "send message"),
		),
		FocusUsers: key.NewBinding(
			key.WithKeys("tab"),
			key.WithHelp("tab", "focus users"),
		),
		FocusChat: key.NewBinding(
			key.WithKeys("tab"),
			key.WithHelp("tab", "focus chat"),
			key.WithDisabled(),
		),
		Scroll: key.NewBinding(
			key.WithKeys("up", "down"),
			key.WithHelp("↑/↓", "scroll / select"),
		),
		Page: key.NewBinding(
			key.WithKeys("pgup", "pgdown"),
			key.WithHelp("pgup/pgdn", "page"),
		),
		TopBottom: key.NewBinding(
			key.WithKeys("home", "end"),
			key.WithHelp("home/end", "oldest / newest"),
		),
		Message: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "message user (users)"),
		),
		Help: key.NewBinding(
			key.WithKeys("?"),
			key.WithHelp("?", "more"),
			key.WithDisabled(),
		),
		CloseHelp: key.NewBinding(
			key.WithKeys("?"),
			key.WithHelp("?", "less (users)"),
		),
		SwitchTab: key.NewBinding(
			key.WithKeys("f1", "ctrl+tab"),
			key.WithHelp("F1-F10", "switch server"),
		),
		QuickMenu: key.NewBinding(
			key.WithKeys("ctrl+k"),
			key.WithHelp("ctrl+k", "connect"),
		),
		Quit: key.NewBinding(
			key.WithKeys("ctrl+q"),
			key.WithHelp("ctrl+q", "quit"),
		),
	}

	s := &ServerScreen{
		chatViewport: viewport.New(viewport.WithWidth(m.width-sideColumnWidthFor(m.width)), viewport.WithHeight(m.sessionScreenHeight()-chatChromeLines)),
		chatInput:    chatInput,
		userViewport: viewport.New(viewport.WithWidth(userPaneWidthFor(m.width)), viewport.WithHeight(m.sessionScreenHeight()-chatChromeLines)),
		help:         style.NewHelp(),
		keys:         keys,
		uptime:       stopwatch.New(),
		width:        m.width,
		height:       m.sessionScreenHeight(),
		model:        m,
	}
	s.chatViewport.LeftGutterFunc = s.chatGutterLine
	s.refreshUserList()
	return s
}

// styleChatInput applies the current theme to the chat input.
func styleChatInput(input *textinput.Model) {
	theme := style.CurrentTheme
	inputStyles := textinput.DefaultStyles(theme.Dark)
	inputStyles.Focused.Prompt = inputStyles.Focused.Prompt.Foreground(theme.Accent)
	inputStyles.Blurred.Prompt = inputStyles.Blurred.Prompt.Foreground(theme.TextMuted)
	inputStyles.Focused.Text = inputStyles.Focused.Text.Foreground(theme.TextColor)
	inputStyles.Blurred.Text = inputStyles.Blurred.Text.Foreground(theme.TextMuted)
	inputStyles.Focused.Placeholder = inputStyles.Focused.Placeholder.Foreground(theme.TextDim)
	inputStyles.Blurred.Placeholder = inputStyles.Blurred.Placeholder.Foreground(theme.TextDim)
	inputStyles.Cursor.Color = theme.Highlight
	inputStyles.Cursor.Shape = tea.CursorBar
	inputStyles.Cursor.Blink = true
	input.SetStyles(inputStyles)
}

// restyle takes on the current theme after it changes.
func (s *ServerScreen) restyle() {
	styleChatInput(&s.chatInput)
	s.help.Styles = style.HelpStyles
	s.refreshUserList()
	s.RefreshChat()
}

// Init returns initial commands
func (s *ServerScreen) Init() tea.Cmd {
	return nil
}

// StartUptime starts the connection timer shown in the status bar.
func (s *ServerScreen) StartUptime() tea.Cmd {
	return s.uptime.Start()
}

// UpdateStopwatch applies a stopwatch message to the connection timer.
func (s *ServerScreen) UpdateStopwatch(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	s.uptime, cmd = s.uptime.Update(msg)
	return cmd
}

// Update handles messages and returns updated screen + commands
func (s *ServerScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.SetSize(msg.Width, msg.Height)
		return s, nil

	case tea.KeyPressMsg:
		return s.handleKeys(msg)

	case tea.MouseWheelMsg:
		return s.handleMouseWheel(msg)

	case tea.MouseClickMsg:
		return s.handleMouseClick(msg)
	}

	// Delegate to internal components
	var cmd tea.Cmd
	s.chatInput, cmd = s.chatInput.Update(msg)
	return s, cmd
}

// chatPaneWidth is the rendered width of the chat pane including its border.
func (s *ServerScreen) chatPaneWidth() int {
	return s.chatViewport.Width() + 3 // border + left padding
}

// userListTop is the row of the first user inside the user pane.
const userListTop = 2 // top border + header

func (s *ServerScreen) handleMouseWheel(msg tea.MouseWheelMsg) (ScreenModel, tea.Cmd) {
	if msg.X < s.chatPaneWidth() {
		s.chatViewport, _ = s.chatViewport.Update(msg)
		s.syncScrollback()
		return s, nil
	}
	s.userViewport, _ = s.userViewport.Update(msg)
	return s, nil
}

func (s *ServerScreen) handleMouseClick(msg tea.MouseClickMsg) (ScreenModel, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return s, nil
	}
	if msg.X >= s.chatPaneWidth() {
		row := msg.Y - userListTop + s.userViewport.YOffset()
		if msg.Y < userListTop || row < 0 || row >= len(s.userList) || msg.Y >= userListTop+s.userViewport.Height() {
			return s, nil
		}
		// A second click on the selected user opens a private message.
		if s.focusOnUserList && row == s.selectedUserIdx {
			targetID := s.userList[row].ID
			return s, func() tea.Msg { return ServerComposeMessageMsg{TargetUserID: targetID} }
		}
		s.selectedUserIdx = row
		s.setFocusOnUserList(true)
		return s, nil
	}
	if s.focusOnUserList {
		s.setFocusOnUserList(false)
	}
	return s, nil
}

// setFocusOnUserList moves keyboard focus between the chat input and the
// user list.
func (s *ServerScreen) setFocusOnUserList(focused bool) {
	s.focusOnUserList = focused
	if focused {
		s.chatInput.Blur()
	} else {
		s.chatInput.Focus()
		s.help.ShowAll = false
	}
	s.keys.FocusUsers.SetEnabled(!focused)
	s.keys.FocusChat.SetEnabled(focused)
	s.keys.Help.SetEnabled(focused && !s.help.ShowAll)
	s.refreshUserList()
	s.layout()
}

// userMarker returns the status glyph and name style for a user.
func userMarker(u hotline.User) (string, lipgloss.Style) {
	theme := style.CurrentTheme
	var flags uint16
	if len(u.Flags) >= 2 {
		flags = binary.BigEndian.Uint16(u.Flags)
	}
	isAdmin := (flags & (1 << hotline.UserFlagAdmin)) != 0
	isAway := (flags & (1 << hotline.UserFlagAway)) != 0

	name := lipgloss.NewStyle().Foreground(style.NickColor(u.Name))
	marker := lipgloss.NewStyle().Foreground(theme.Success).Render("●")
	if isAdmin {
		name = style.AdminUserStyle
		marker = lipgloss.NewStyle().Foreground(theme.Admin).Render("★")
	}
	if isAway {
		name = name.Faint(true)
		marker = lipgloss.NewStyle().Foreground(theme.Warning).Render("◐")
	}
	return marker, name
}

// refreshUserList renders the user list into its viewport.
func (s *ServerScreen) refreshUserList() {
	rows := make([]string, 0, len(s.userList))
	width := s.userPaneWidth()
	for i, u := range s.userList {
		label := ansi.Truncate(u.Name, width-3, "…")
		if s.focusOnUserList && i == s.selectedUserIdx {
			marker, _ := userMarker(u)
			marker = ansi.Strip(marker)
			rows = append(rows, style.SelectedRowStyle.Width(width).Render(" "+marker+" "+label))
			continue
		}
		marker, nameStyle := userMarker(u)
		rows = append(rows, " "+marker+" "+nameStyle.Render(label))
	}
	s.userViewport.SetContent(strings.Join(rows, "\n"))
	if s.focusOnUserList && s.selectedUserIdx < len(s.userList) {
		s.userViewport.EnsureVisible(s.selectedUserIdx, 0, 0)
	}
}

// paneStyle is the border style of the chat and user panes.
func paneStyle() lipgloss.Style {
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(style.CurrentTheme.BorderMuted)
}

// renderPane draws content in a pane, with the focus gradient on its
// border when it has focus.
func renderPane(s lipgloss.Style, focused bool, content string) string {
	if focused {
		return style.RenderGradientBorder(s, content, style.CurrentTheme.FocusGradient...)
	}
	return s.Render(content)
}

// View renders the screen
func (s *ServerScreen) View() tea.View {
	shortcuts := lipgloss.NewStyle().PaddingLeft(1).Render(s.help.View(s.keys))

	// Chat area - gradient border when focused, muted while in scrollback
	chatFocused := !s.focusOnUserList && !s.scrolledBack()
	chatStyle := paneStyle().PaddingLeft(1)
	if !s.focusOnUserList && s.scrolledBack() {
		chatStyle = chatStyle.BorderForeground(style.CurrentTheme.BorderPrimary)
	}
	chatContent := s.chatViewport.View()
	var images []tea.Image
	if s.bannerRows > 0 {
		// The banner sits inside the chat box, above the messages. Rows of
		// spaces leave room for it; Bubble Tea draws the picture over them.
		blank := strings.Repeat(" ", s.chatViewport.Width())
		rows := strings.Repeat(blank+"\n", s.bannerRows)
		chatContent = rows + chatContent
		if img, ok := s.bannerImage(); ok {
			images = append(images, img)
		}
	}
	chatView := renderPane(chatStyle, chatFocused, chatContent)
	chatView = s.overlayScrollbackIndicator(chatView)

	chatInput := style.BoxStyle.BorderForeground(style.CurrentTheme.BorderMuted)
	if !s.focusOnUserList {
		chatInput = chatInput.BorderForeground(style.CurrentTheme.Highlight)
	}
	inputView := chatInput.Render(s.chatInput.View())
	// The input box's border and padding put its text one row down and two
	// columns in.
	cursor := s.chatInput.Cursor()
	if cursor != nil {
		cursor.X += 2
		cursor.Y += lipgloss.Height(chatView) + 1
	}
	left := lipgloss.JoinVertical(lipgloss.Left, chatView, inputView)

	// User list area - header, then the list, sized to share the column
	// with the transfer widget, which shows only while there are transfers.
	paneWidth := s.userPaneWidth()
	header := lipgloss.NewStyle().Width(paneWidth).Render(
		" " + style.GradientTitle("Users") + " " +
			lipgloss.NewStyle().Foreground(style.CurrentTheme.TextMuted).Render(fmt.Sprintf("%d online", len(s.userList))),
	)
	// The transfer widget's height follows the task list, so size a copy of
	// the user viewport here rather than changing the screen's state. The
	// pane's border and header take three rows.
	widget := s.model.renderTaskWidget(paneWidth + 2)
	widgetHeight := 0
	if widget != "" {
		widgetHeight = lipgloss.Height(widget)
	}
	users := s.userViewport
	users.SetHeight(max(lipgloss.Height(left)-widgetHeight-3, 1))
	if s.focusOnUserList && s.selectedUserIdx < len(s.userList) {
		users.EnsureVisible(s.selectedUserIdx, 0, 0)
	}
	userView := renderPane(paneStyle(), s.focusOnUserList,
		lipgloss.JoinVertical(lipgloss.Left, header, users.View()),
	)
	right := userView
	if widget != "" {
		right = lipgloss.JoinVertical(lipgloss.Left, userView, widget)
	}

	parts := []string{lipgloss.JoinHorizontal(lipgloss.Top, left, right)}
	if s.chatError != "" {
		// A failed send is reported under both columns, by the input.
		parts = append(parts, lipgloss.NewStyle().Foreground(style.CurrentTheme.Error).Render(" ✗ "+s.chatError))
	}
	parts = append(parts, shortcuts, s.statusBar())
	content := lipgloss.JoinVertical(lipgloss.Left, parts...)
	view := tea.NewView(content)
	view.Images = images
	view.Cursor = cursor
	return view
}

// bannerImage is the banner as the screen shows it, at the top of the chat
// box, in the screen's own coordinates. ok is false when no banner shows.
func (s *ServerScreen) bannerImage() (img tea.Image, ok bool) {
	if s.bannerRows == 0 || len(s.banner.frames) == 0 {
		return tea.Image{}, false
	}
	return tea.Image{
		Image:  s.banner.frames[s.bannerFrame],
		X:      1, // inside the border, covering the left padding
		Y:      1,
		Width:  s.chatViewport.Width() + 1,
		Height: s.bannerRows,
		Fit:    s.bannerFit,
	}, true
}

// SetBanner shows the server's banner at the top of the chat and, for an
// animated banner, starts its frame ticks.
func (s *ServerScreen) SetBanner(sessionID string, banner serverBanner) tea.Cmd {
	s.banner = banner
	s.bannerFrame = 0
	s.bannerSeq++
	s.layout()
	if len(banner.frames) < 2 {
		return nil
	}
	return bannerFrameTick(sessionID, s.bannerSeq, banner.delays[0])
}

// AdvanceBanner shows the next frame of an animated banner. While the
// banner can't be seen (onScreen is false) it holds its frame and checks
// back now and then, so no pictures are sent for nobody to see.
func (s *ServerScreen) AdvanceBanner(sessionID string, seq int, onScreen bool) tea.Cmd {
	if seq != s.bannerSeq || len(s.banner.frames) < 2 {
		return nil
	}
	if s.model.imageCellsKnown && !s.model.terminalDrawsImages() {
		return nil // never shown here, so stop ticking
	}
	if !onScreen {
		return bannerFrameTick(sessionID, seq, hiddenBannerCheck)
	}
	next := s.bannerFrame + 1
	if next == len(s.banner.frames) {
		if !s.banner.loop {
			return nil
		}
		next = 0
	}
	s.bannerFrame = next
	return bannerFrameTick(sessionID, seq, s.banner.delays[next])
}

// bannerBox returns the rows a banner takes when it is cols cells wide and
// how it fills them. A banner shown at full width that would take more than
// maxRows is shrunk to fit them instead.
func bannerBox(img image.Image, cells tea.ImageSupportMsg, cols, maxRows int) (int, tea.Fit) {
	if img == nil || cols <= 0 || maxRows <= 0 {
		return 0, tea.FitContain
	}
	_, rows := cells.ImageSize(img, cols, 0)
	if rows > maxRows {
		return maxRows, tea.FitContain
	}
	// Rows are whole cells, so the picture is a fraction of a row off;
	// covering trims those few pixels rather than leaving a gap.
	return rows, tea.FitCover
}

// statusBar renders the bottom status line: server, users, uptime,
// transfers and the clock.
func (s *ServerScreen) statusBar() string {
	theme := style.CurrentTheme
	name := s.serverName
	if name == "" {
		name = "Hotline"
	}
	segment := style.StatusBarSegmentStyle
	muted := segment.Foreground(theme.TextMuted)
	dot := lipgloss.NewStyle().Background(theme.BackgroundRaised)

	left := []string{
		style.StatusBarAccentStyle.Render(ansi.Truncate(name, 24, "…")),
		segment.Render(dot.Foreground(theme.Success).Render("●") + dot.Render(fmt.Sprintf(" %d online", len(s.userList)))),
		muted.Render("up " + formatDuration(s.uptime.Elapsed())),
	}

	active := s.model.taskManager.GetActive()
	if len(active) > 0 {
		var speed float64
		for _, task := range active {
			speed += task.Speed
		}
		label := fmt.Sprintf("⇅ %d transfer", len(active))
		if len(active) != 1 {
			label += "s"
		}
		if speed > 0 {
			label += " · " + formatSpeed(speed)
		}
		left = append(left, segment.Foreground(theme.Accent).Render(label))
	}

	clock := ""
	if !s.model.now.IsZero() {
		clock = style.StatusBarAccentStyle.Background(theme.Accent).Foreground(theme.BackgroundPanel).Render(s.model.now.Format("3:04 PM"))
	}

	leftView := lipgloss.JoinHorizontal(lipgloss.Top, left...)
	gap := max(s.width-lipgloss.Width(leftView)-lipgloss.Width(clock), 0)
	return ansi.Truncate(leftView+style.StatusBarStyle.Render(strings.Repeat(" ", gap))+clock, s.width, "")
}

// SetSize updates dimensions
func (s *ServerScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	s.layout()
}

// layout sizes the panes to the window and the help view.
func (s *ServerScreen) layout() {
	// Capture before resizing: a smaller viewport would otherwise leave a
	// chat that was following the conversation stranded in scrollback.
	wasAtBottom := s.chatViewport.AtBottom()

	chatWidth := s.width - sideColumnWidthFor(s.width)
	s.bannerRows, s.bannerFit = 0, tea.FitContain
	if len(s.banner.frames) > 0 && s.model.terminalDrawsImages() {
		// The banner takes at most a third of the chat pane.
		maxRows := (s.height - chatChromeLines) / 3
		s.bannerRows, s.bannerFit = bannerBox(s.banner.frames[0], s.model.imageCells, chatWidth+1, maxRows)
	}
	chatHeight := s.height - chatChromeLines - s.bannerRows
	if s.chatError != "" {
		chatHeight-- // the error line under the input
	}
	// The short help is cut to the window's width rather than running off
	// its edge.
	s.help.SetWidth(s.width - 1)
	if s.help.ShowAll {
		chatHeight -= lipgloss.Height(s.help.View(s.keys)) - 1
	}
	chatHeight = max(chatHeight, 1)

	s.chatViewport.SetWidth(chatWidth)
	s.chatViewport.SetHeight(chatHeight)

	// Update chat input width to match chat viewport
	// Subtract additional padding for the input box border
	s.chatInput.SetWidth(chatWidth - 4)

	s.userViewport.SetWidth(s.userPaneWidth())
	s.refreshUserList()

	// Rebuild chat content with new width, staying pinned to the latest
	// message unless the user had deliberately scrolled back.
	s.rebuildChatContent()
	if wasAtBottom {
		s.chatViewport.GotoBottom()
	}
	s.syncScrollback()
}

// scrolledBack reports whether the chat is showing history rather than the
// latest message.
func (s *ServerScreen) scrolledBack() bool {
	return !s.chatViewport.AtBottom()
}

// syncScrollback updates state derived from the chat scroll position. It must
// be called after anything that can move the chat viewport.
func (s *ServerScreen) syncScrollback() {
	scrolledBack := s.scrolledBack()
	if !scrolledBack {
		s.chatUnread = 0
	}
	s.keys.JumpToLatest.SetEnabled(scrolledBack)
	s.keys.Disconnect.SetEnabled(!scrolledBack)
}

// scrollbackIndicator returns the label shown over the chat while scrolled back.
func (s *ServerScreen) scrollbackIndicator() string {
	label := "Jump to latest"
	switch {
	case s.chatUnread == 1:
		label = "1 new message"
	case s.chatUnread > 1:
		label = fmt.Sprintf("%d new messages", s.chatUnread)
	}
	return fmt.Sprintf("↓ %s (%s)", label, s.keys.JumpToLatest.Help().Key)
}

// overlayScrollbackIndicator composites the scrollback indicator over the
// bottom row of the rendered chat pane when the chat is scrolled back.
func (s *ServerScreen) overlayScrollbackIndicator(chatView string) string {
	if !s.scrolledBack() {
		return chatView
	}

	indicator := style.ScrollbackIndicatorStyle.Render(s.scrollbackIndicator())
	x := (lipgloss.Width(chatView) - lipgloss.Width(indicator)) / 2
	y := lipgloss.Height(chatView) - 2 // last row inside the bottom border
	if x < 1 || y < 1 {
		return chatView // pane too small to hold the indicator
	}

	return lipgloss.NewCompositor(
		lipgloss.NewLayer(chatView),
		lipgloss.NewLayer(indicator).X(x).Y(y).Z(1),
	).Render()
}

// handleKeys handles keyboard input
func (s *ServerScreen) handleKeys(msg tea.KeyPressMsg) (ScreenModel, tea.Cmd) {
	switch msg.String() {
	case "esc":
		// Esc leaves scrollback first; only an esc at the latest message disconnects.
		if s.scrolledBack() {
			s.chatViewport.GotoBottom()
			s.syncScrollback()
			return s, nil
		}
		return s, func() tea.Msg { return ServerDisconnectRequestedMsg{} }

	case "tab":
		// Toggle focus between chat input and user list
		s.setFocusOnUserList(!s.focusOnUserList)
		return s, nil

	case "?":
		// Typing "?" in the chat input is just text; the help toggle only
		// applies while the user list has focus.
		if s.focusOnUserList {
			s.help.ShowAll = !s.help.ShowAll
			s.keys.Help.SetEnabled(!s.help.ShowAll)
			s.layout()
			return s, nil
		}

	case "ctrl+n":
		if s.keys.News.Enabled() {
			return s, func() tea.Msg { return ServerOpenNewsMsg{} }
		}
		return s, nil

	case "ctrl+b":
		return s, func() tea.Msg { return ServerOpenMessageBoardMsg{} }

	case "ctrl+f":
		return s, func() tea.Msg { return ServerOpenFilesMsg{} }

	case "ctrl+a":
		if s.keys.Accounts.Enabled() {
			return s, func() tea.Msg { return ServerOpenAccountsMsg{} }
		}
		return s, nil

	case "ctrl+t":
		return s, func() tea.Msg { return ServerOpenTasksMsg{} }

	case "up":
		if s.focusOnUserList && s.selectedUserIdx > 0 {
			s.selectedUserIdx--
			s.refreshUserList()
		} else if !s.focusOnUserList {
			// Scroll chat viewport up when chat input is focused
			s.chatViewport.ScrollUp(1)
			s.syncScrollback()
		}
		return s, nil

	case "down":
		if s.focusOnUserList && s.selectedUserIdx < len(s.userList)-1 {
			s.selectedUserIdx++
			s.refreshUserList()
		} else if !s.focusOnUserList {
			// Scroll chat viewport down when chat input is focused
			s.chatViewport.ScrollDown(1)
			s.syncScrollback()
		}
		return s, nil

	case "pgup":
		if !s.focusOnUserList {
			// Page up in chat viewport
			s.chatViewport.PageUp()
			s.syncScrollback()
		}
		return s, nil

	case "pgdown":
		if !s.focusOnUserList {
			// Page down in chat viewport
			s.chatViewport.PageDown()
			s.syncScrollback()
		}
		return s, nil

	case "home":
		if !s.focusOnUserList {
			// Jump to top of chat
			s.chatViewport.GotoTop()
			s.syncScrollback()
		}
		return s, nil

	case "end":
		if !s.focusOnUserList {
			// Jump to bottom of chat
			s.chatViewport.GotoBottom()
			s.syncScrollback()
		}
		return s, nil

	case "enter":
		if s.focusOnUserList {
			// Open compose message modal for selected user
			if s.selectedUserIdx >= 0 && s.selectedUserIdx < len(s.userList) {
				targetID := s.userList[s.selectedUserIdx].ID
				return s, func() tea.Msg {
					return ServerComposeMessageMsg{TargetUserID: targetID}
				}
			}
		} else {
			// Send chat message
			text := s.chatInput.Value()
			if text != "" {
				if s.chatError != "" {
					s.chatError = ""
					s.layout() // the error line is gone, so the chat grows
				}
				s.chatInput.SetValue("")
				return s, func() tea.Msg {
					return ServerSendChatMsg{Text: text}
				}
			}
		}
		return s, nil
	}

	// Pass all other keys to the chat input if it's focused
	if !s.focusOnUserList {
		var cmd tea.Cmd
		s.chatInput, cmd = s.chatInput.Update(msg)
		return s, cmd
	}

	return s, nil
}

// SetServerName sets the connected server name
func (s *ServerScreen) SetServerName(name string) {
	s.serverName = name
}

// SetUserList updates the user list
func (s *ServerScreen) SetUserList(users []hotline.User) {
	s.userList = users
	// Ensure selected index is still valid
	if s.selectedUserIdx >= len(s.userList) {
		s.selectedUserIdx = len(s.userList) - 1
	}
	if s.selectedUserIdx < 0 {
		s.selectedUserIdx = 0
	}
	s.refreshUserList()
}

// AddChatMessage adds text to the chat, drawn as given.
func (s *ServerScreen) AddChatMessage(text string) {
	s.AddChatEntry(text, chatPlain)
}

// AddChatEntry adds a chat entry of the given kind and updates the viewport.
func (s *ServerScreen) AddChatEntry(text string, kind chatKind) {
	// Track if viewport was at bottom before adding
	wasAtBottom := s.chatViewport.AtBottom()

	s.chatMessages = append(s.chatMessages, text)
	s.chatKinds = append(s.chatKinds, kind)
	s.chatTimes = append(s.chatTimes, s.model.now)
	s.rebuildChatContent()

	// Follow the conversation if the user was already at the bottom;
	// otherwise leave their place alone and count the message as unread.
	if wasAtBottom {
		s.chatViewport.GotoBottom()
	} else {
		s.chatUnread++
	}
	s.syncScrollback()
}

// FocusChatInput sets focus to the chat input
func (s *ServerScreen) FocusChatInput() {
	s.setFocusOnUserList(false)
}

func (s *ServerScreen) restoreFailedChat(text, errorText string) {
	if current := s.chatInput.Value(); current == "" {
		s.chatInput.SetValue(text)
	} else if current != text {
		s.chatInput.SetValue(text + " " + current)
	}
	s.chatError = errorText
	s.FocusChatInput()
}

// chatWrapWidth is the width chat text is wrapped to, after the gutter.
func (s *ServerScreen) chatWrapWidth() int {
	return max(s.width-sideColumnWidthFor(s.width)-chatGutterWidth-1, 5)
}

// wrapChatMessage wraps a chat message to fit within the chat viewport width
func (s *ServerScreen) wrapChatMessage(formattedMsg string) string {
	// ansi.Wrap understands styles and hyperlinks, and breaks words that are
	// too long for a line, such as URLs.
	return ansi.Wrap(linkify(formattedMsg), s.chatWrapWidth(), "")
}

// chatGutterLine renders the timestamp gutter beside a chat line.
func (s *ServerScreen) chatGutterLine(ctx viewport.GutterContext) string {
	index := ctx.Index - s.chatPad
	if ctx.Soft || index < 0 || index >= len(s.chatGutter) {
		return strings.Repeat(" ", chatGutterWidth)
	}
	return s.chatGutter[index]
}

// RefreshChat redraws the chat, for instance when the day turns over or the
// theme changes, staying pinned to the latest message if it was there.
func (s *ServerScreen) RefreshChat() {
	wasAtBottom := s.chatViewport.AtBottom()
	s.rebuildChatContent()
	if wasAtBottom {
		s.chatViewport.GotoBottom()
	}
	s.syncScrollback()
}

// renderChatEntry styles one chat entry, before it is wrapped.
func renderChatEntry(text string, kind chatKind) string {
	switch kind {
	case chatSpeech, chatMention:
		// Color the speaker so each person keeps the same color.
		match := chatSpeakerPattern.FindString(text)
		if match == "" {
			return text
		}
		speaker := strings.TrimSuffix(strings.TrimSpace(match), ":")
		return style.UsernameStyle.Foreground(style.NickColor(speaker)).Render(match) + strings.TrimPrefix(text, match)
	case chatBroadcast:
		body := strings.TrimSpace(strings.NewReplacer("<<<", "", ">>>", "").Replace(text))
		return style.BroadcastLabelStyle.Render(" ✦ SERVER ") + " " + style.BroadcastTextStyle.Render(body)
	case chatSystem:
		return style.SystemMessageStyle.Render(text)
	}
	return text
}

// chatDay is midnight on the day of t, in t's location.
func chatDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// dayLabel names the day of t relative to now: Today, Yesterday or a date.
func dayLabel(t, now time.Time) string {
	day := chatDay(t)
	if !now.IsZero() {
		today := chatDay(now.In(t.Location()))
		switch {
		case day.Equal(today):
			return "Today"
		case day.Equal(today.AddDate(0, 0, -1)):
			return "Yesterday"
		case day.Year() == today.Year():
			return day.Format("Monday, January 2")
		}
	}
	return day.Format("Monday, January 2, 2006")
}

// dayDivider renders the centered rule that separates one day's chat from
// the next.
func dayDivider(label string, width int) string {
	return lipgloss.PlaceHorizontal(width, lipgloss.Center,
		style.DayDividerStyle.Bold(true).Render(" "+label+" "),
		lipgloss.WithWhitespaceChars("─"),
		lipgloss.WithWhitespaceStyle(style.DayDividerStyle),
	)
}

// rebuildChatContent rebuilds entire chat content from stored messages,
// applying word-wrapping based on current viewport width
func (s *ServerScreen) rebuildChatContent() {
	var content strings.Builder
	width := s.chatWrapWidth()
	blankStamp := strings.Repeat(" ", chatGutterWidth-1)
	s.chatGutter = s.chatGutter[:0]
	var day time.Time
	for i, msg := range s.chatMessages {
		var at time.Time
		if i < len(s.chatTimes) {
			at = s.chatTimes[i]
		}
		kind := chatPlain
		if i < len(s.chatKinds) {
			kind = s.chatKinds[i]
		}

		// A rule marks where a new day's chat begins.
		if !at.IsZero() {
			if !day.IsZero() && !chatDay(at).Equal(day) {
				content.WriteString(dayDivider(dayLabel(at, s.model.now), width))
				content.WriteString("\n")
				s.chatGutter = append(s.chatGutter, blankStamp+" ")
			}
			day = chatDay(at)
		}

		lines := strings.Split(s.wrapChatMessage(renderChatEntry(msg, kind)), "\n")
		// Mentions and server notices get a bar in the gutter and a tinted
		// background, so they stand out while scrolling.
		marker := " "
		switch kind {
		case chatMention:
			marker = style.MentionMarkerStyle.Render("▌")
			for j, line := range lines {
				lines[j] = style.Tint(line, style.MentionBackground, width)
			}
		case chatBroadcast:
			marker = style.BroadcastMarkerStyle.Render("▌")
			for j, line := range lines {
				lines[j] = style.Tint(line, style.CurrentTheme.BackgroundRaised, width)
			}
		}
		content.WriteString(strings.Join(lines, "\n"))
		content.WriteString("\n")

		stamp := blankStamp
		if !at.IsZero() {
			stamp = style.TimestampStyle.Render(at.Format("15:04"))
		}
		s.chatGutter = append(s.chatGutter, stamp+marker)
		for range len(lines) - 1 {
			s.chatGutter = append(s.chatGutter, blankStamp+marker)
		}
	}

	s.chatContent = content.String()
	// Until the chat fills the pane, blank lines above it keep the latest
	// message just over the input, where chat apps put it.
	s.chatPad = max(s.chatViewport.Height()-strings.Count(s.chatContent, "\n")-1, 0)
	if s.chatContent == "" {
		s.chatPad = 0
	}
	s.chatViewport.SetContent(strings.Repeat("\n", s.chatPad) + s.chatContent)
}

// SetUserAccess updates keybindings based on user access permissions
func (s *ServerScreen) SetUserAccess(access hotline.AccessBitmap) {
	s.keys.News.SetEnabled(access.IsSet(hotline.AccessNewsReadArt))
	s.keys.Accounts.SetEnabled(access.IsSet(hotline.AccessOpenUser))
}
