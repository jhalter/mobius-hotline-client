package internal

import (
	"fmt"
	"image"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/mobius-hotline-client/internal/style"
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
	m.now = time.Time(msg.(clockTickMsg))
	return m, clockTick()
}

// ---------------------------------------------------------------------------
// Toasts

type toastKind int

const (
	toastInfo toastKind = iota
	toastSuccess
	toastError
)

const (
	toastLifetime = 4 * time.Second
	toastFadeTime = 700 * time.Millisecond
	maxToasts     = 3
)

type toast struct {
	id     uint64
	kind   toastKind
	text   string
	fading bool
}

// toastFadeMsg dims a toast shortly before it is removed.
type toastFadeMsg struct{ id uint64 }

// toastExpiredMsg removes a toast.
type toastExpiredMsg struct{ id uint64 }

// pushToast shows a short, non-blocking notification.
func (m *Model) pushToast(kind toastKind, text string) tea.Cmd {
	m.nextToastID++
	id := m.nextToastID
	m.toasts = append(m.toasts, toast{id: id, kind: kind, text: text})
	if len(m.toasts) > maxToasts {
		m.toasts = m.toasts[len(m.toasts)-maxToasts:]
	}
	return tea.Batch(
		tea.Tick(toastLifetime-toastFadeTime, func(time.Time) tea.Msg { return toastFadeMsg{id: id} }),
		tea.Tick(toastLifetime, func(time.Time) tea.Msg { return toastExpiredMsg{id: id} }),
	)
}

func (m *Model) handleToastFade(msg tea.Msg) (tea.Model, tea.Cmd) {
	id := msg.(toastFadeMsg).id
	for i := range m.toasts {
		if m.toasts[i].id == id {
			m.toasts[i].fading = true
		}
	}
	return m, nil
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
		x := max(m.width-w-1, 0)
		layers = append(layers, lipgloss.NewLayer(rendered).X(x).Y(y).Z(10))
		areas = append(areas, image.Rect(x, y, x+w, y+h))
	}
	return layers, areas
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
		name := session.DisplayName
		if name == "" {
			name = session.Address
		}
		title = "Mobius · " + name
	}
	if m.unreadWhileBlurred > 0 {
		title = fmt.Sprintf("(%d) %s", m.unreadWhileBlurred, title)
	}
	return title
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
// screens.
func (m *Model) renderScreen(screen Screen, model ScreenModel) (string, []tea.Image) {
	if model == nil {
		return "", nil
	}
	view := model.View()
	if len(m.sessions) == 0 || !isServerScreen(screen) {
		return view.Content, view.Images
	}
	tabBar := m.RenderTabBar()
	offset := lipgloss.Height(tabBar)
	for i := range view.Images {
		view.Images[i].Y += offset
	}
	return lipgloss.NewCompositor(
		lipgloss.NewLayer(tabBar),
		lipgloss.NewLayer(view.Content).Y(offset),
	).Render(), view.Images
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

// imageScene describes the pictures on screen: where the banner is and the
// part of it a dialog covers. Bubble Tea's renderer can leave stale cells
// behind when the pictures change, so Update repaints the screen when the
// scene changes; a full repaint flashes, so the scene leaves out anything
// that doesn't change the pictures, such as a dialog clear of the banner.
// The banner's frame is left out too: swapping pictures in the same box
// doesn't leave stale cells.
type imageScene struct {
	session int             // which session's banner
	banner  image.Rectangle // where the banner is; empty when none shows
	covered image.Rectangle // the part of the banner a dialog covers
}

func (m *Model) imageScene() imageScene {
	scene := imageScene{session: m.activeSessionIndex}
	base, _ := m.baseScreen()
	session := m.activeSession()
	if base != ScreenServerUI || session == nil || session.serverScreen == nil {
		return scene
	}
	img, ok := session.serverScreen.bannerImage()
	if !ok {
		return scene
	}
	top := m.TabBarHeight() // renderScreen draws server screens below the tab bar
	scene.banner = image.Rect(img.X, img.Y+top, img.X+img.Width, img.Y+top+img.Height)
	if isOverlayScreen(m.visibleScreen()) {
		if dialog := m.currentScreen(); dialog != nil {
			scene.covered = m.dialogArea(dialog.View().Content).Intersect(scene.banner)
		}
	}
	return scene
}

// overlayView composites a dialog over a dimmed copy of the screen beneath.
func (m *Model) overlayView(dialog string) (string, []tea.Image) {
	baseID, baseModel := m.baseScreen()
	base, images := m.renderScreen(baseID, baseModel)
	base = style.Backdrop(padLines(base, m.height), m.width)

	area := m.dialogArea(dialog)
	content := lipgloss.NewCompositor(
		lipgloss.NewLayer(base),
		lipgloss.NewLayer(dialog).X(area.Min.X).Y(area.Min.Y).Z(5),
	).Render()
	return padLines(content, m.height), clipImagesAround(images, area)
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
// Connection stopwatches

// handleStopwatchMsg forwards stopwatch messages to every server screen. Each
// stopwatch ignores messages addressed to another, so a session keeps
// counting while another screen or session is in front.
func (m *Model) handleStopwatchMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	for _, session := range m.sessions {
		if session.serverScreen != nil {
			cmds = append(cmds, session.serverScreen.UpdateStopwatch(msg))
		}
	}
	return m, tea.Batch(cmds...)
}
