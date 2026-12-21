package internal

import (
	"context"
	"fmt"
	"image"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// QuickviewClosedMsg signals the user closed the preview.
type QuickviewClosedMsg struct{}

// QuickviewJoinBookmarkMsg asks to connect to the server a previewed
// bookmark file names.
type QuickviewJoinBookmarkMsg struct {
	Bookmark Bookmark
}

// QuickviewSaveBookmarkMsg asks to add the server a previewed bookmark file
// names to the bookmarks.
type QuickviewSaveBookmarkMsg struct {
	Bookmark Bookmark
}

// quickviewFrameMsg advances an animated preview. seq names the preview the
// tick was scheduled for, so a closed preview's ticks stop.
type quickviewFrameMsg struct {
	seq uint64
}

func quickviewFrameTick(sessionID string, seq uint64, delay time.Duration) tea.Cmd {
	return tea.Tick(delay, func(time.Time) tea.Msg {
		return SessionMsg{SessionID: sessionID, Msg: quickviewFrameMsg{seq: seq}}
	})
}

// The panel's content starts inside its border, which holds the title, and
// its padding.
const (
	quickviewContentX = 2
	quickviewContentY = 2
)

type quickviewKeyMap struct {
	Up       key.Binding
	Down     key.Binding
	PageUp   key.Binding
	PageDown key.Binding
	Source   key.Binding // switches Markdown between formatted and source
	Join     key.Binding // connects to a bookmark's server
	Save     key.Binding // adds a bookmark to the bookmarks
	Close    key.Binding
}

func (k quickviewKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Up, k.Down, k.PageUp, k.PageDown, k.Source, k.Join, k.Save, k.Close}
}

func (k quickviewKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{k.ShortHelp()}
}

// QuickviewScreen previews a file from the server, text or a picture,
// without saving it.
type QuickviewScreen struct {
	model         *Model
	width, height int
	viewport      viewport.Model
	help          help.Model
	keys          quickviewKeyMap

	seq      uint64 // the request this preview shows
	fileName string // the name for display
	fileSize uint32 // the size the file list gave

	loading bool
	err     string
	content quickviewContent
	frame   int // the animation frame on screen

	// cancel stops the download, if one is under way.
	cancel context.CancelFunc

	bodyWidth, bodyHeight int // the area the text or picture fills
	imageCols, imageRows  int // the picture's box, in cells

	// source shows a Markdown file as its plain text rather than formatted.
	source bool
	// markdown is the formatted Markdown, kept until the width it was
	// wrapped to changes; markdownWidth 0 means there is none.
	markdown      string
	markdownWidth int

	// bookmarkSaved says a bookmark file's server is in the bookmarks.
	bookmarkSaved bool
}

// NewQuickviewScreen opens a preview that waits for its download.
func NewQuickviewScreen(m *Model, seq uint64, fileName string, fileSize uint32) *QuickviewScreen {
	s := &QuickviewScreen{
		model:    m,
		width:    m.width,
		height:   m.sessionScreenHeight(),
		viewport: viewport.New(),
		help:     style.NewHelp(),
		keys: quickviewKeyMap{
			Up:       key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
			Down:     key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
			PageUp:   key.NewBinding(key.WithKeys("pgup", "b"), key.WithHelp("pgup", "page up")),
			PageDown: key.NewBinding(key.WithKeys("pgdown", "f"), key.WithHelp("pgdn", "page down")),
			Source:   key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "show source")),
			Join:     key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "join server")),
			Save:     key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "save to bookmarks")),
			Close:    key.NewBinding(key.WithKeys("space", "esc", "q"), key.WithHelp("space/esc", "close")),
		},
		seq:      seq,
		fileName: fileName,
		fileSize: fileSize,
		loading:  true,
	}
	s.viewport.SoftWrap = false
	s.layout()
	return s
}

// Update implements ScreenModel.
func (s *QuickviewScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.SetSize(msg.Width, msg.Height)
		return s, nil
	case tea.KeyPressMsg:
		if key.Matches(msg, s.keys.Close) {
			return s, func() tea.Msg { return QuickviewClosedMsg{} }
		}
		if s.showsBookmark() {
			bookmark := s.bookmark()
			switch {
			case key.Matches(msg, s.keys.Join):
				return s, func() tea.Msg { return QuickviewJoinBookmarkMsg{Bookmark: bookmark} }
			case key.Matches(msg, s.keys.Save):
				return s, func() tea.Msg { return QuickviewSaveBookmarkMsg{Bookmark: bookmark} }
			}
			return s, nil
		}
		if !s.showsText() {
			return s, nil
		}
		if key.Matches(msg, s.keys.Source) {
			s.toggleSource()
			return s, nil
		}
	case tea.MouseWheelMsg:
		if !s.showsText() {
			return s, nil
		}
	}
	var cmd tea.Cmd
	s.viewport, cmd = s.viewport.Update(msg)
	return s, cmd
}

// View implements ScreenModel.
func (s *QuickviewScreen) View() tea.View {
	title := "Quickview · " + s.fileName
	if s.showsText() {
		return tea.NewView(style.RenderSubscreen(s.width, s.height, title, scrollingPanel(s.viewport, s.help.View(s.keys))))
	}

	var body string
	muted := lipgloss.NewStyle().Foreground(style.CurrentTheme.TextMuted)
	switch {
	case s.loading:
		body = muted.Render("Loading preview…")
		if s.fileSize > 0 {
			body += "\n" + muted.Render(formatBytes(int64(s.fileSize)))
		}
	case s.err != "":
		// An error from the server can be long; it keeps to the body.
		lines := strings.Split(ansi.Wrap("✗ "+s.err, min(s.bodyWidth, 60), ""), "\n")
		if len(lines) > s.bodyHeight {
			lines = lines[:s.bodyHeight]
			lines[len(lines)-1] = ansi.Truncate(lines[len(lines)-1]+"…", min(s.bodyWidth, 60), "…")
		}
		body = lipgloss.NewStyle().Foreground(style.CurrentTheme.Error).Render(strings.Join(lines, "\n"))
	case s.showsBookmark():
		body = s.bookmarkCard()
	}
	body = lipgloss.Place(s.bodyWidth, s.bodyHeight, lipgloss.Center, lipgloss.Center, body)

	footer := s.help.View(s.keys)
	if info := s.pictureInfo(); info != "" {
		footer += "  " + muted.Render(info)
	}
	content := lipgloss.JoinVertical(lipgloss.Left, body, "", ansi.Truncate(footer, s.bodyWidth, "…"))
	view := tea.NewView(style.RenderSubscreen(s.width, s.height, title, content))
	if img, ok := s.image(); ok {
		view.Images = []tea.Image{img}
	}
	return view
}

// image is the picture as the panel shows it, in the panel's own
// coordinates. ok is false when no picture shows.
func (s *QuickviewScreen) image() (img tea.Image, ok bool) {
	if s.content.kind != quickviewImage || len(s.content.picture.frames) == 0 || s.imageCols == 0 {
		return tea.Image{}, false
	}
	return tea.Image{
		Image:  s.content.picture.frames[s.frame],
		X:      quickviewContentX + (s.bodyWidth-s.imageCols)/2,
		Y:      quickviewContentY + (s.bodyHeight-s.imageRows)/2,
		Width:  s.imageCols,
		Height: s.imageRows,
	}, true
}

// pictureInfo describes the picture shown: its size and format.
func (s *QuickviewScreen) pictureInfo() string {
	if s.content.kind != quickviewImage {
		return ""
	}
	info := fmt.Sprintf("%d×%d %s", s.content.bounds.X, s.content.bounds.Y, strings.ToUpper(s.content.format))
	if s.fileSize > 0 {
		info += " · " + formatBytes(int64(s.fileSize))
	}
	return info
}

// showsBookmark reports whether the preview shows a Hotline bookmark file.
func (s *QuickviewScreen) showsBookmark() bool {
	return !s.loading && s.err == "" && s.content.kind == quickviewBookmark
}

// bookmark is the server the bookmark file names, as a bookmark of the
// client's own, named for the file.
func (s *QuickviewScreen) bookmark() Bookmark {
	return Bookmark{
		Name:     bookmarkFileServerName(s.fileName),
		Addr:     bookmarkAddress(s.content.bookmark.Addr),
		Login:    s.content.bookmark.Login,
		Password: s.content.bookmark.Password,
	}
}

// SetBookmarkSaved notes that the bookmark file's server is in the
// bookmarks.
func (s *QuickviewScreen) SetBookmarkSaved() {
	s.bookmarkSaved = true
	s.layout()
}

// bookmarkCard shows the server a bookmark file names. A password is shown
// only as there being one.
func (s *QuickviewScreen) bookmarkCard() string {
	theme := style.CurrentTheme
	muted := lipgloss.NewStyle().Foreground(theme.TextMuted)
	labels := lipgloss.NewStyle().Foreground(theme.TextMuted).Width(10)
	values := lipgloss.NewStyle().Foreground(theme.TextColor)
	width := max(min(s.bodyWidth, 60), 20)
	valueWidth := width - 10

	bookmark := s.bookmark()
	login, password := bookmark.Login, "none"
	if login == "" {
		login = "guest"
	}
	if bookmark.Password != "" {
		password = "••••••••"
	}
	row := func(label, value string) string {
		return labels.Render(label) + values.Render(ansi.Truncate(value, valueWidth, "…"))
	}
	lines := []string{
		lipgloss.NewStyle().Foreground(theme.Highlight).Bold(true).Render(ansi.Truncate(bookmark.Name, width, "…")),
		muted.Render("Hotline bookmark"),
		"",
		row("Address", bookmark.Addr),
		row("Login", login),
		row("Password", password),
	}
	if s.bookmarkSaved {
		lines = append(lines, "", lipgloss.NewStyle().Foreground(theme.Success).Render("✓ In your bookmarks"))
	}
	// One width for every line, so the panel centers the card, not each line.
	card := strings.Join(lines, "\n")
	return lipgloss.NewStyle().Width(lipgloss.Width(card)).Render(card)
}

func (s *QuickviewScreen) showsText() bool {
	return !s.loading && s.err == "" && s.content.kind == quickviewText
}

// showsMarkdown reports whether the preview is of a Markdown file, which it
// can show formatted or as its source.
func (s *QuickviewScreen) showsMarkdown() bool {
	return s.showsText() && isMarkdownName(s.fileName) && strings.TrimSpace(s.content.text) != ""
}

// toggleSource switches a Markdown preview between formatted text and its
// source, starting again from the top: the two don't line up.
func (s *QuickviewScreen) toggleSource() {
	s.source = !s.source
	s.layout()
	s.viewport.GotoTop()
}

// SetSize implements ScreenModel.
func (s *QuickviewScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	s.layout()
}

// layout fits the text or the picture to the panel.
func (s *QuickviewScreen) layout() {
	// Only text scrolls; the help leaves the scrolling keys out otherwise.
	for _, binding := range []*key.Binding{&s.keys.Up, &s.keys.Down, &s.keys.PageUp, &s.keys.PageDown} {
		binding.SetEnabled(s.showsText())
	}
	s.keys.Source.SetEnabled(s.showsMarkdown())
	s.keys.Join.SetEnabled(s.showsBookmark())
	s.keys.Save.SetEnabled(s.showsBookmark() && !s.bookmarkSaved)
	if s.source {
		s.keys.Source.SetHelp("r", "show formatted")
	} else {
		s.keys.Source.SetHelp("r", "show source")
	}
	layoutScrollingPanel(&s.viewport, &s.help, s.keys, s.width, s.height)
	s.bodyWidth, s.bodyHeight = s.viewport.Width(), s.viewport.Height()
	s.setText()
	s.imageCols, s.imageRows = 0, 0
	if s.content.kind == quickviewImage && len(s.content.picture.frames) > 0 {
		s.imageCols, s.imageRows = quickviewImageBox(s.content.picture.frames[0], s.model.imageCells, s.bodyWidth, s.bodyHeight)
	}
}

// quickviewImageBox returns the box, in cells, that shows img as large as
// fits in cols × rows, but no more than twice its natural size: a small icon
// stretched across the window is all blur.
func quickviewImageBox(img image.Image, cells tea.ImageSupportMsg, cols, rows int) (int, int) {
	if img == nil || cols <= 0 || rows <= 0 {
		return 0, 0
	}
	naturalCols, _ := cells.ImageSize(img, 0, 0)
	w, h := cells.ImageSize(img, min(cols, max(naturalCols*2, 1)), 0)
	if h > rows {
		w, h = cells.ImageSize(img, 0, rows)
	}
	return max(min(w, cols), 1), max(min(h, rows), 1)
}

// setText wraps the text to the panel.
func (s *QuickviewScreen) setText() {
	if s.content.kind != quickviewText {
		return
	}
	width := max(s.viewport.Width()-1, 1)
	muted := lipgloss.NewStyle().Foreground(style.CurrentTheme.TextMuted)
	if strings.TrimSpace(s.content.text) == "" {
		s.viewport.SetContent(muted.Render("This file is empty."))
		return
	}
	text := ansi.Wrap(s.content.text, width, "")
	if s.showsMarkdown() && !s.source {
		if formatted, ok := s.formattedMarkdown(width); ok {
			text = formatted
		}
	}
	if s.content.truncated {
		notice := fmt.Sprintf("— The preview shows the first %s of this file —", formatBytes(maxQuickviewTextBytes))
		text += "\n\n" + muted.Render(ansi.Wrap(notice, width, ""))
	}
	s.viewport.SetContent(text)
}

// formattedMarkdown is the Markdown file formatted for width columns. A file
// Glamour can't format is shown as plain text instead (ok is false).
func (s *QuickviewScreen) formattedMarkdown(width int) (string, bool) {
	if s.markdownWidth != width {
		formatted, err := renderMarkdown(s.content.text, width)
		if err != nil {
			s.markdown, s.markdownWidth = "", 0
			return "", false
		}
		s.markdown, s.markdownWidth = formatted, width
	}
	return s.markdown, true
}

// SetContent shows a finished preview and, for an animated picture, starts
// its frame ticks.
func (s *QuickviewScreen) SetContent(sessionID string, content quickviewContent) tea.Cmd {
	s.loading = false
	s.cancel = nil
	s.content = content
	s.markdownWidth = 0
	s.frame = 0
	s.layout()
	s.viewport.GotoTop()
	if content.kind != quickviewImage || len(content.picture.frames) < 2 {
		return nil
	}
	return quickviewFrameTick(sessionID, s.seq, content.picture.delays[0])
}

// SetError shows why the preview failed.
func (s *QuickviewScreen) SetError(err string) {
	s.loading = false
	s.cancel = nil
	s.err = err
	s.layout()
}

// Advance shows the next frame of an animated picture. While the preview
// can't be seen (onScreen is false) it holds its frame and checks back now
// and then, so no pictures are sent for nobody to see.
func (s *QuickviewScreen) Advance(sessionID string, seq uint64, onScreen bool) tea.Cmd {
	frames := s.content.picture.frames
	if seq != s.seq || len(frames) < 2 {
		return nil
	}
	if !onScreen {
		return quickviewFrameTick(sessionID, seq, hiddenBannerCheck)
	}
	next := s.frame + 1
	if next == len(frames) {
		if !s.content.picture.loop {
			return nil
		}
		next = 0
	}
	s.frame = next
	return quickviewFrameTick(sessionID, seq, s.content.picture.delays[next])
}

// Close stops the download, if one is under way.
func (s *QuickviewScreen) Close() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
}

// restyle takes on the current theme after it changes.
func (s *QuickviewScreen) restyle() {
	s.help.Styles = style.HelpStyles
	s.markdownWidth = 0 // formatted in the old theme's colors
	s.setText()
}
