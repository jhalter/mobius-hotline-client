package internal

import (
	"fmt"
	"image"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/harmonica"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/mobius-hotline-client/internal/style"
	"github.com/rivo/uniseg"
)

// This file holds the application chrome that sits around the screens:
// toasts, the clock, terminal focus, the window title, the terminal progress
// bar, dialogs drawn over the screen beneath them, and mouse routing.

// ---------------------------------------------------------------------------
// Clock

// clockTickMsg advances the model's clock once a second. The status bar and
// toasts read time from the model rather than calling time.Now in View.
type clockTickMsg time.Time

func clockTick() tea.Cmd {
	return tea.Every(time.Second, func(t time.Time) tea.Msg { return clockTickMsg(t) })
}

func (m *Model) handleClockTick(msg tea.Msg) (tea.Model, tea.Cmd) {
	previous := m.now
	m.now = time.Time(msg.(clockTickMsg))
	// Day dividers say Today and Yesterday, so redraw the chats at midnight.
	if !previous.IsZero() && !chatDay(previous).Equal(chatDay(m.now)) {
		for _, session := range m.sessions {
			if session.serverScreen != nil {
				session.serverScreen.RefreshChat()
			}
		}
	}
	return m, clockTick()
}

// ---------------------------------------------------------------------------
// Toasts

type toastKind int

const (
	toastInfo toastKind = iota
	toastSuccess
	toastError
	toastMention
)

const (
	toastLifetime = 4 * time.Second
	toastFadeTime = 700 * time.Millisecond
	maxToasts     = 3
	toastFPS      = 60
)

// toastSpring moves toasts in from the right edge with a little overshoot,
// and back out as they fade.
var toastSpring = harmonica.NewSpring(harmonica.FPS(toastFPS), 9.0, 0.6)

type toast struct {
	id     uint64
	kind   toastKind
	text   string
	fading bool

	// offset is how far right of its resting place the toast is drawn;
	// the spring moves it toward target.
	offset, velocity, target float64
}

// settled reports whether the toast has come to rest.
func (t toast) settled() bool {
	return math.Abs(t.offset-t.target) < 0.5 && math.Abs(t.velocity) < 0.5
}

// offscreen is the offset that puts the toast just past the right edge.
func (t toast) offscreen() float64 {
	return float64(lipgloss.Width(renderToast(t)) + 1)
}

// toastFrameMsg advances the toasts' slide animation one frame.
type toastFrameMsg struct{}

func toastFrame() tea.Cmd {
	return tea.Tick(time.Second/toastFPS, func(time.Time) tea.Msg { return toastFrameMsg{} })
}

// animateToasts starts the slide animation unless it is already running.
func (m *Model) animateToasts() tea.Cmd {
	if m.toastsAnimating {
		return nil
	}
	m.toastsAnimating = true
	return toastFrame()
}

func (m *Model) handleToastFrame(msg tea.Msg) (tea.Model, tea.Cmd) {
	moving := false
	for i := range m.toasts {
		t := &m.toasts[i]
		if t.settled() {
			t.offset, t.velocity = t.target, 0
			continue
		}
		t.offset, t.velocity = toastSpring.Update(t.offset, t.velocity, t.target)
		moving = true
	}
	if !moving {
		m.toastsAnimating = false
		return m, nil
	}
	return m, toastFrame()
}

// toastFadeMsg dims a toast shortly before it is removed.
type toastFadeMsg struct{ id uint64 }

// toastExpiredMsg removes a toast.
type toastExpiredMsg struct{ id uint64 }

// pushToast shows a short, non-blocking notification.
func (m *Model) pushToast(kind toastKind, text string) tea.Cmd {
	m.nextToastID++
	id := m.nextToastID
	t := toast{id: id, kind: kind, text: text}
	t.offset = t.offscreen() // slide in from past the right edge
	m.toasts = append(m.toasts, t)
	if len(m.toasts) > maxToasts {
		m.toasts = m.toasts[len(m.toasts)-maxToasts:]
	}
	return tea.Batch(
		m.animateToasts(),
		tea.Tick(toastLifetime-toastFadeTime, func(time.Time) tea.Msg { return toastFadeMsg{id: id} }),
		tea.Tick(toastLifetime, func(time.Time) tea.Msg { return toastExpiredMsg{id: id} }),
	)
}

func (m *Model) handleToastFade(msg tea.Msg) (tea.Model, tea.Cmd) {
	id := msg.(toastFadeMsg).id
	for i := range m.toasts {
		if m.toasts[i].id == id {
			m.toasts[i].fading = true
			m.toasts[i].target = m.toasts[i].offscreen() // slide back out
		}
	}
	return m, m.animateToasts()
}

func (m *Model) handleToastExpired(msg tea.Msg) (tea.Model, tea.Cmd) {
	id := msg.(toastExpiredMsg).id
	for i := range m.toasts {
		if m.toasts[i].id == id {
			m.toasts = append(m.toasts[:i], m.toasts[i+1:]...)
			break
		}
	}
	return m, nil
}

func renderToast(t toast) string {
	theme := style.CurrentTheme
	icon, color := "•", theme.Info
	switch t.kind {
	case toastSuccess:
		icon, color = "✓", theme.Success
	case toastError:
		icon, color = "✗", theme.Error
	case toastMention:
		icon, color = "@", theme.Highlight
	}
	box := style.ToastStyle.BorderForeground(color)
	text := lipgloss.NewStyle().Background(theme.BackgroundRaised)
	iconStyle := lipgloss.NewStyle().Background(theme.BackgroundRaised).Foreground(color).Bold(true)
	if t.fading {
		box = box.BorderForeground(theme.BorderMuted).Foreground(theme.TextMuted)
		text = text.Foreground(theme.TextMuted)
		iconStyle = iconStyle.Foreground(theme.TextMuted)
	}
	body := ansi.Wordwrap(t.text, 40, "")
	return box.Render(iconStyle.Render(icon) + text.Render(" "+body))
}

// toastBottomMargin keeps toasts off the screen's last row, where the server
// screen's status bar sits.
const toastBottomMargin = 1

// toastLayers stacks toasts in the bottom-right corner, newest lowest, away
// from the server banner at the top: a picture under a toast has to be
// redrawn in pieces, which flickers while the banner animates. It also
// returns the cells they cover, so pictures can still be kept out of them
// in a window too small to avoid. screenHeight is the height of the rendered
// screen, which can be shorter than the window.
func (m *Model) toastLayers(screenHeight int) ([]*lipgloss.Layer, []image.Rectangle) {
	var layers []*lipgloss.Layer
	var areas []image.Rectangle
	y := min(screenHeight, m.height) - toastBottomMargin
	for i := len(m.toasts) - 1; i >= 0; i-- {
		rendered := renderToast(m.toasts[i])
		w, h := lipgloss.Width(rendered), lipgloss.Height(rendered)
		y -= h
		if y < 0 {
			break
		}
		x := max(m.width-w-1+int(math.Round(m.toasts[i].offset)), 0)
		if x >= m.width {
			continue // still entirely past the right edge
		}
		// Cut off the part past the right edge, which would otherwise widen
		// the view.
		if visible := m.width - x; visible < w {
			lines := strings.Split(rendered, "\n")
			for j, line := range lines {
				lines[j] = ansi.Truncate(line, visible, "")
			}
			rendered, w = strings.Join(lines, "\n"), visible
		}
		layers = append(layers, lipgloss.NewLayer(rendered).X(x).Y(y).Z(10))
		areas = append(areas, image.Rect(x, y, x+w, y+h))
	}
	return layers, areas
}

// moveImages is the pictures of a view that is drawn dx columns and dy rows
// into another: they move with it, and so do the cells they are clipped to.
func moveImages(images []tea.Image, dx, dy int) []tea.Image {
	moved := make([]tea.Image, len(images))
	for i, img := range images {
		img.X += dx
		img.Y += dy
		if img.Clip != nil {
			clip := img.Clip.Add(image.Pt(dx, dy))
			img.Clip = &clip
		}
		moved[i] = img
	}
	return moved
}

// clipImagesAround keeps pictures out of an area of the view. Bubble Tea
// draws pictures over the text, so a dialog or toast over a picture would
// otherwise be hidden. As Bubble Tea's docs suggest, each picture the area
// overlaps is shown as up to four clipped copies around it; the terminal
// still receives the picture once.
func clipImagesAround(images []tea.Image, area image.Rectangle) []tea.Image {
	var out []tea.Image
	for _, img := range images {
		box := image.Rect(img.X, img.Y, img.X+img.Width, img.Y+img.Height)
		if img.Clip != nil {
			box = box.Intersect(*img.Clip)
		}
		if img.Width == 0 || img.Height == 0 || !box.Overlaps(area) {
			out = append(out, img)
			continue
		}
		hole := box.Intersect(area)
		pieces := []image.Rectangle{
			image.Rect(box.Min.X, box.Min.Y, box.Max.X, hole.Min.Y),   // above
			image.Rect(box.Min.X, hole.Max.Y, box.Max.X, box.Max.Y),   // below
			image.Rect(box.Min.X, hole.Min.Y, hole.Min.X, hole.Max.Y), // left
			image.Rect(hole.Max.X, hole.Min.Y, box.Max.X, hole.Max.Y), // right
		}
		for _, piece := range pieces {
			if piece.Empty() {
				continue
			}
			clipped := img
			clip := piece
			clipped.Clip = &clip
			out = append(out, clipped)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Terminal focus

func (m *Model) handleFocus(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.focusReported = true
	m.blurred = false
	m.unreadWhileBlurred = 0
	return m, nil
}

// handleImageSupport records the terminal's cell size, which sets how many
// rows a picture of a given width takes, and lays out the server screens
// again.
func (m *Model) handleImageSupport(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.imageCells = msg.(tea.ImageSupportMsg)
	m.imageCellsKnown = true
	for _, session := range m.sessions {
		if session.serverScreen != nil {
			session.serverScreen.layout()
		}
		if session.quickviewScreen != nil {
			session.quickviewScreen.layout()
		}
		if session.filesScreen != nil {
			session.filesScreen.layout()
		}
	}
	if m.settingsScreen != nil {
		m.settingsScreen.imageSupportChanged()
	}
	if m.modalScreen != nil {
		m.modalScreen.SetSize(m.width, m.height)
	}
	return m, nil
}

// terminalDrawsImages reports whether the terminal draws real pictures.
// Server banners are wide and short, so the half-block fallback turns them
// into an unreadable smear; they're shown only when the terminal has said it
// supports an image protocol.
func (m *Model) terminalDrawsImages() bool {
	return m.imageCellsKnown && m.imageCells.Protocol != tea.ImageProtocolHalfBlocks
}

func (m *Model) handleBlur(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.focusReported = true
	m.blurred = true
	return m, nil
}

// inBackground reports whether the terminal says it is not focused. Terminals
// that never report focus are treated as focused.
func (m *Model) inBackground() bool {
	return m.focusReported && m.blurred
}

// ---------------------------------------------------------------------------
// Window title and terminal progress bar

func (m *Model) windowTitle() string {
	title := "Mobius"
	if session := m.activeSession(); session != nil {
		title = "Mobius · " + session.tabName()
	}
	if m.unreadWhileBlurred > 0 {
		title = fmt.Sprintf("(%d) %s", m.unreadWhileBlurred, title)
	}
	// The terminal receives the title inside an OSC sequence that bubbletea
	// does not escape, so nothing in it may end that sequence early.
	return singleLineText(title)
}

// transferProgress summarizes active transfers for the terminal's own
// progress indicator.
func (m *Model) transferProgress() *tea.ProgressBar {
	active := m.taskManager.GetActive()
	if len(active) == 0 {
		return nil
	}
	var done, total int64
	for _, task := range active {
		done += task.TransferredBytes
		total += task.TotalBytes
	}
	if total <= 0 {
		return tea.NewProgressBar(tea.ProgressBarIndeterminate, 0)
	}
	return tea.NewProgressBar(tea.ProgressBarDefault, int(done*100/total))
}

// ---------------------------------------------------------------------------
// Dialogs over the screen beneath them

// isOverlayScreen reports whether a screen is a dialog drawn over the screen
// beneath it rather than a full-window screen.
func isOverlayScreen(screen Screen) bool {
	switch screen {
	case ScreenModal, ScreenLoading, ScreenQuickMenu:
		return true
	}
	return false
}

// isPanelScreen reports whether a screen is a panel: drawn, like a dialog,
// over a dimmed copy of the screen beneath it, but filling most of the
// window. Home and the server screen fill the window themselves.
func isPanelScreen(screen Screen) bool {
	switch screen {
	case ScreenHome, ScreenServerUI:
		return false
	}
	return !isOverlayScreen(screen)
}

// underPanel returns the screen a panel is drawn over: the server screen
// for a server's panels, otherwise the nearest screen in history that is
// neither a panel nor a dialog.
func (m *Model) underPanel(panel Screen) (Screen, ScreenModel) {
	session := m.activeSession()
	serverScreen := func() (Screen, ScreenModel) {
		if session.serverScreen == nil {
			return ScreenServerUI, nil
		}
		return ScreenServerUI, session.serverScreen
	}
	if session != nil && isServerScreen(panel) {
		return serverScreen()
	}
	for i := len(m.screenHistory) - 1; i >= 0; i-- {
		screen := m.screenHistory[i]
		if isPanelScreen(screen) || isOverlayScreen(screen) {
			continue
		}
		if session != nil && isServerScreen(screen) {
			return serverScreen()
		}
		return screen, globalScreenModel(m, screen)
	}
	return ScreenHome, globalScreenModel(m, ScreenHome)
}

// drawScreen renders a full-window screen. A panel is centered over a dimmed
// copy of the screen beneath it; a server's panels sit below the tab bar,
// which stays live.
func (m *Model) drawScreen(screen Screen, model ScreenModel) tea.View {
	if model == nil || !isPanelScreen(screen) {
		return m.renderScreen(screen, model)
	}
	view := model.View()
	underID, underModel := m.underPanel(screen)
	// The screen beneath shows as dimmed text and icons only: its other
	// pictures would show through around the panel at full strength.
	under := m.renderScreen(underID, underModel)
	underIcons, _ := m.dimIcons(under.Images)
	layers := []*lipgloss.Layer{lipgloss.NewLayer(style.Backdrop(padLines(under.Content, m.height), m.width))}

	if isServerScreen(screen) && len(m.sessions) > 0 {
		layers = append(layers, lipgloss.NewLayer(m.RenderTabBar()).Z(1))
	}
	panel := view.Content
	x, y := m.panelOrigin(screen, panel)
	layers = append(layers, lipgloss.NewLayer(view.Content).X(x).Y(y).Z(5))

	view.Content = padLines(lipgloss.NewCompositor(layers...).Render(), m.height)
	// The panel's own pictures, such as a preview's, move with it.
	area := image.Rect(x, y, x+lipgloss.Width(panel), y+lipgloss.Height(panel))
	view.Images = append(clipImagesAround(underIcons, area), moveImages(view.Images, x, y)...)
	if view.Cursor != nil {
		view.Cursor.X += x
		view.Cursor.Y += y
	}
	return view
}

// panelOrigin is where drawScreen puts a panel: centered in the window, or
// below the tab bar for a server's panels.
func (m *Model) panelOrigin(screen Screen, panel string) (x, y int) {
	top, height := 0, m.height
	if isServerScreen(screen) && len(m.sessions) > 0 {
		top, height = m.TabBarHeight(), m.sessionScreenHeight()
	}
	w, h := lipgloss.Width(panel), lipgloss.Height(panel)
	return max((m.width-w)/2, 0), top + max((height-h)/2, 0)
}

// baseScreen returns the nearest full-window screen beneath any dialogs.
func (m *Model) baseScreen() (Screen, ScreenModel) {
	for i := len(m.screenHistory) - 1; i >= 0; i-- {
		screen := m.screenHistory[i]
		if isOverlayScreen(screen) {
			continue
		}
		if session := m.activeSession(); session != nil && isServerScreen(screen) {
			return session.CurrentScreen(), session.currentScreenModel()
		}
		return screen, globalScreenModel(m, screen)
	}
	return ScreenHome, globalScreenModel(m, ScreenHome)
}

// renderScreen renders a full-window screen, with the tab bar above server
// screens. The screen's pictures and cursor are moved to match.
func (m *Model) renderScreen(screen Screen, model ScreenModel) tea.View {
	if model == nil {
		return tea.View{}
	}
	view := model.View()
	if len(m.sessions) == 0 || !isServerScreen(screen) {
		return view
	}
	tabBar := m.RenderTabBar()
	offset := lipgloss.Height(tabBar)
	view.Images = moveImages(view.Images, 0, offset)
	if view.Cursor != nil {
		view.Cursor.Y += offset
	}
	view.Content = lipgloss.NewCompositor(
		lipgloss.NewLayer(tabBar),
		lipgloss.NewLayer(view.Content).Y(offset),
	).Render()
	return view
}

// ---------------------------------------------------------------------------
// Mouse

// handleMouse routes mouse input. Clicks on the tab bar switch sessions;
// everything else goes to the visible screen with coordinates relative to it.
func (m *Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd, bool) {
	visible := m.visibleScreen()
	if isOverlayScreen(visible) {
		return m.handleDialogMouse(msg)
	}
	if !isServerScreen(visible) || len(m.sessions) == 0 {
		return m, nil, false
	}
	mouse := msg.Mouse()
	if mouse.Y < m.TabBarHeight() {
		if click, ok := msg.(tea.MouseClickMsg); ok && click.Button == tea.MouseLeft {
			if index, ok := m.tabAt(mouse.X); ok {
				if index == tabNewConnection {
					m.quickMenuScreen = NewQuickMenuScreen(m)
					m.PushScreen(ScreenQuickMenu)
					return m, nil, true
				}
				return m, m.switchToSession(index), true
			}
		}
		return m, nil, true
	}

	// Shift the event into the screen's own coordinates.
	mouse.Y -= m.TabBarHeight()
	var shifted tea.Msg
	switch msg.(type) {
	case tea.MouseClickMsg:
		shifted = tea.MouseClickMsg(mouse)
	case tea.MouseReleaseMsg:
		shifted = tea.MouseReleaseMsg(mouse)
	case tea.MouseWheelMsg:
		shifted = tea.MouseWheelMsg(mouse)
	case tea.MouseMotionMsg:
		shifted = tea.MouseMotionMsg(mouse)
	default:
		return m, nil, false
	}
	screen := m.currentScreen()
	if screen == nil {
		return m, nil, true
	}
	_, cmd := screen.Update(shifted)
	if session := m.activeSession(); session != nil {
		cmd = m.scopeSessionScreenActionCommand(session.ID, cmd)
	}
	return m, cmd, true
}

// handleDialogMouse passes left clicks inside a dialog to its screen, in the
// dialog's own coordinates.
func (m *Model) handleDialogMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd, bool) {
	click, ok := msg.(tea.MouseClickMsg)
	screen := m.currentScreen()
	if !ok || click.Button != tea.MouseLeft || screen == nil {
		return m, nil, true
	}
	area := m.dialogArea(screen.View().Content)
	if !image.Pt(click.X, click.Y).In(area) {
		return m, nil, true
	}
	click.X -= area.Min.X
	click.Y -= area.Min.Y
	_, cmd := screen.Update(click)
	return m, cmd, true
}

// dialogArea is where a dialog is drawn: centered in the window.
func (m *Model) dialogArea(dialog string) image.Rectangle {
	w, h := lipgloss.Width(dialog), lipgloss.Height(dialog)
	x := max((m.width-w)/2, 0)
	y := max((m.height-h)/2, 0)
	return image.Rect(x, y, x+w, y+h)
}

// bannerOnScreen reports whether a session's banner can be seen: its server
// screen is showing, with no dialog over it, in a window that has focus.
// Each banner frame is a new picture sent to the terminal, so the animation
// pauses whenever nobody can see it.
func (m *Model) bannerOnScreen(session *ServerSession) bool {
	return m.activeSession() == session && m.visibleScreen() == ScreenServerUI && !m.inBackground()
}

// imageScene describes the pictures on screen: where the banner, or a
// preview's picture, is and the part of it a dialog covers. Bubble Tea's
// renderer can leave stale cells behind when the pictures change, so Update
// repaints the screen when the scene changes; a full repaint flashes, so the
// scene leaves out anything that doesn't change the pictures, such as a
// dialog clear of the banner.
// The banner's frame is left out too: swapping pictures in the same box
// doesn't leave stale cells.
type imageScene struct {
	session int             // which session's banner
	banner  image.Rectangle // where the banner or preview is; empty when none shows
	covered image.Rectangle // the part of the banner a dialog covers
}

func (m *Model) imageScene() imageScene {
	scene := imageScene{session: m.activeSessionIndex}
	base, _ := m.baseScreen()
	session := m.activeSession()
	if session == nil {
		return scene
	}
	switch {
	case base == ScreenServerUI && session.serverScreen != nil:
		img, ok := session.serverScreen.bannerImage()
		if !ok {
			return scene
		}
		top := m.TabBarHeight() // renderScreen draws server screens below the tab bar
		scene.banner = image.Rect(img.X, img.Y+top, img.X+img.Width, img.Y+top+img.Height)
	case base == ScreenQuickview && session.quickviewScreen != nil:
		img, ok := session.quickviewScreen.image()
		if !ok {
			return scene
		}
		x, y := m.panelOrigin(base, session.quickviewScreen.View().Content)
		scene.banner = image.Rect(img.X+x, img.Y+y, img.X+x+img.Width, img.Y+y+img.Height)
	default:
		return scene
	}
	if isOverlayScreen(m.visibleScreen()) {
		if dialog := m.currentScreen(); dialog != nil {
			scene.covered = m.dialogArea(dialog.View().Content).Intersect(scene.banner)
		}
	}
	return scene
}

// overlayView composites a dialog, with its own pictures, over a dimmed copy
// of the screen beneath, icons included. A few rows can stay as they were, to
// keep the banner still: see litRows.
func (m *Model) overlayView(dialog tea.View) (string, []tea.Image) {
	baseID, baseModel := m.baseScreen()
	// The screen beneath keeps its pictures but not its cursor: typing goes
	// to the dialog.
	baseView := m.drawScreen(baseID, baseModel)
	area := m.dialogArea(dialog.Content)
	lit := litRows(baseView, area)
	base := style.Backdrop(padLines(baseView.Content, m.height), m.width)
	if len(lit) > 0 {
		lines, dimmed := strings.Split(baseView.Content, "\n"), strings.Split(base, "\n")
		for y := range lit {
			dimmed[y] = lines[y]
		}
		base = strings.Join(dimmed, "\n")
	}

	var litImages, images []tea.Image
	for _, img := range baseView.Images {
		if _, isIcon := img.Image.(*iconPicture); isIcon && lit[img.Y] {
			litImages = append(litImages, img)
		} else {
			images = append(images, img)
		}
	}
	icons, others := m.dimIcons(images)
	icons = append(icons, litImages...)
	layers := append([]*lipgloss.Layer{lipgloss.NewLayer(base)}, undimmedLayers(baseView.Content, others)...)
	layers = append(layers, lipgloss.NewLayer(dialog.Content).X(area.Min.X).Y(area.Min.Y).Z(5))
	content := lipgloss.NewCompositor(layers...).Render()
	images = clipImagesAround(append(others, icons...), area)
	return padLines(content, m.height), append(images, moveImages(dialog.Images, area.Min.X, area.Min.Y)...)
}

// litRows returns the rows of a view to leave as they are, rather than dim,
// beneath a dialog that covers area: those beside a picture that isn't an
// icon, such as the banner, that also hold a character more than one cell
// wide, such as an emoji in a user's name. Bubble Tea's renderer rewrites the
// whole of such a row when anything in it changes, and rewriting the cells
// beneath the picture makes it flash; see undimmedLayers. Rows the dialog
// reaches change anyway, so they aren't kept.
func litRows(view tea.View, area image.Rectangle) map[int]bool {
	lines := strings.Split(view.Content, "\n")
	rows := make(map[int]bool)
	for _, img := range view.Images {
		if _, isIcon := img.Image.(*iconPicture); isIcon {
			continue
		}
		for y := max(img.Y, 0); y < min(img.Y+img.Height, len(lines)); y++ {
			if (y < area.Min.Y || y >= area.Max.Y) && rewrittenWhole(lines[y]) {
				rows[y] = true
			}
		}
	}
	return rows
}

// rewrittenWhole reports whether Bubble Tea's renderer rewrites the whole of
// a line when any of it changes, which it does when a character is wider than
// a cell or terminals disagree about its width.
func rewrittenWhole(line string) bool {
	clusters := uniseg.NewGraphemes(ansi.Strip(line))
	for clusters.Next() {
		cluster := clusters.Str()
		if width := ansi.StringWidth(cluster); width > 1 || width != ansi.StringWidthWc(cluster) {
			return true
		}
	}
	return false
}

// undimmedLayers copies the cells beneath pictures that aren't dimmed, such
// as the banner, from the view they're in, to go over its dimmed copy. With
// Kitty graphics those cells hold placeholder characters in the view's
// background. Dimming that would rewrite every one of them, and iTerm2 can
// briefly show the characters themselves in place of the picture.
func undimmedLayers(view string, images []tea.Image) []*lipgloss.Layer {
	lines := strings.Split(view, "\n")
	var layers []*lipgloss.Layer
	for _, img := range images {
		box := image.Rect(img.X, img.Y, img.X+img.Width, img.Y+img.Height)
		if img.Clip != nil {
			box = box.Intersect(*img.Clip)
		}
		box = box.Intersect(image.Rect(0, 0, box.Max.X, len(lines)))
		if box.Empty() {
			continue
		}
		var cells []string
		for _, line := range lines[box.Min.Y:box.Max.Y] {
			cells = append(cells, ansi.Cut(line, box.Min.X, box.Max.X))
		}
		layers = append(layers, lipgloss.NewLayer(strings.Join(cells, "\n")).X(box.Min.X).Y(box.Min.Y).Z(1))
	}
	return layers
}

// labelAt returns the index of the label drawn at cell (x, y) of a rendered
// view, for hit-testing clicks on buttons and menu rows. A click within pad
// cells either side of a label counts, to cover a button's padding; a
// negative pad accepts the whole row.
func labelAt(view string, x, y, pad int, labels ...string) (int, bool) {
	lines := strings.Split(ansi.Strip(view), "\n")
	if y < 0 || y >= len(lines) {
		return 0, false
	}
	line := lines[y]
	for i, label := range labels {
		at := strings.Index(line, label)
		if label == "" || at < 0 {
			continue
		}
		if pad < 0 {
			return i, true
		}
		start := ansi.StringWidth(line[:at])
		if x >= start-pad && x < start+ansi.StringWidth(label)+pad {
			return i, true
		}
	}
	return 0, false
}

// padLines makes sure content fills the window so the backdrop reaches the
// bottom edge.
func padLines(content string, height int) string {
	lines := strings.Count(content, "\n") + 1
	if lines >= height {
		return content
	}
	return content + strings.Repeat("\n", height-lines)
}

// ---------------------------------------------------------------------------
// Home banner animation

const homeBannerFrameInterval = 120 * time.Millisecond

// homeBannerFrameMsg advances the home banner's gradient shimmer.
type homeBannerFrameMsg struct{}

func homeBannerFrame() tea.Cmd {
	return tea.Tick(homeBannerFrameInterval, func(time.Time) tea.Msg { return homeBannerFrameMsg{} })
}

func (m *Model) handleHomeBannerFrame(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.visibleScreen() != ScreenHome || m.homeScreen == nil {
		m.bannerAnimating = false
		return m, nil
	}
	m.homeScreen.AdvanceBanner()
	return m, homeBannerFrame()
}

// ---------------------------------------------------------------------------
// Themes

// restyler is implemented by screens whose components copy theme styles
// when they are built, so they can take on a new theme.
type restyler interface {
	restyle()
}

// applyTheme makes the named theme current and restyles every open screen
// and transfer bar to match.
func (m *Model) applyTheme(name string) tea.Cmd {
	style.SetTheme(name)
	for _, descriptor := range globalScreenRegistry {
		if screen, ok := descriptor.get(m).(restyler); ok {
			screen.restyle()
		}
	}
	for _, session := range m.sessions {
		for _, descriptor := range sessionScreenRegistry {
			if screen, ok := descriptor.get(session).(restyler); ok {
				screen.restyle()
			}
		}
	}
	var cmds []tea.Cmd
	for id, bar := range m.taskProgress {
		fresh := newTaskProgress(bar.Width())
		cmds = append(cmds, fresh.SetPercent(bar.Percent()))
		m.taskProgress[id] = fresh
	}
	return tea.Batch(cmds...)
}
