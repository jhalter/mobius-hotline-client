package internal

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/color/palette"
	"image/gif"
	"image/png"
	"io"
	"net"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
)

func newServerUITestModel(t *testing.T) (*Model, *ServerSession) {
	t.Helper()
	m := newTestModel(t)
	m.width, m.height = 100, 30
	// A terminal that draws real pictures, with the default cell shape.
	m.imageCells = tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20}
	m.imageCellsKnown = true
	session := newTestSession("ui")
	session.DisplayName = "Test Server"
	session.serverScreen = NewServerScreen(m)
	session.serverScreen.SetServerName(session.DisplayName)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	session.serverScreen.SetUserList([]hotline.User{
		{ID: 1, Name: "alice", Flags: 0},
		{ID: 2, Name: "bob", Flags: 0},
	})
	return m, session
}

func TestToastsStackFadeAndExpire(t *testing.T) {
	m := newTestModel(t)
	for _, text := range []string{"one", "two", "three", "four"} {
		if cmd := m.pushToast(toastInfo, text); cmd == nil {
			t.Fatal("pushToast returned no expiry command")
		}
	}
	if len(m.toasts) != maxToasts || m.toasts[0].text != "two" {
		t.Fatalf("toasts = %#v, want the newest %d", m.toasts, maxToasts)
	}

	id := m.toasts[0].id
	_, _ = m.Update(toastFadeMsg{id: id})
	if !m.toasts[0].fading {
		t.Fatal("fade message did not dim the toast")
	}
	_, _ = m.Update(toastExpiredMsg{id: id})
	if len(m.toasts) != maxToasts-1 || m.toasts[0].text != "three" {
		t.Fatalf("toasts after expiry = %#v", m.toasts)
	}

	settleToasts(t, m)
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "three") || !strings.Contains(view, "four") {
		t.Fatalf("view omitted toasts: %q", view)
	}
}

// settleToasts runs the toasts' slide animation until they come to rest.
func settleToasts(t *testing.T, m *Model) {
	t.Helper()
	for range 10 * toastFPS {
		if !m.toastsAnimating {
			return
		}
		_, _ = m.Update(toastFrameMsg{})
	}
	t.Fatal("toasts never came to rest")
}

func TestTransferCompletionShowsToast(t *testing.T) {
	m := newTestModel(t)
	m.taskManager.Add(&Task{ID: "ok", FileName: "photo.jpg", Status: TaskActive})
	m.taskManager.Add(&Task{ID: "bad", FileName: "big.zip", Status: TaskActive})

	_, _ = m.handleTaskStatusMsg(taskStatusMsg{taskID: "ok", status: TaskCompleted})
	_, _ = m.handleTaskStatusMsg(taskStatusMsg{taskID: "bad", status: TaskFailed})
	if len(m.toasts) != 2 ||
		m.toasts[0].kind != toastSuccess || !strings.Contains(m.toasts[0].text, "photo.jpg") ||
		m.toasts[1].kind != toastError || !strings.Contains(m.toasts[1].text, "big.zip") {
		t.Fatalf("toasts = %#v", m.toasts)
	}
}

func TestFocusGatesBellAndCountsUnread(t *testing.T) {
	m, bellCalls := newTestModel(t), 0
	m.bell = func() tea.Cmd { bellCalls++; return nil }
	m.prefs.EnableBell = true
	session := newTestSession("bell")
	session.DisplayName = "Bell Server"
	session.serverScreen = NewServerScreen(m)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0

	// A terminal that never reports focus keeps the old behavior.
	_, _ = m.handleChatMsgfunc(chatMsg{text: "alice: one"})
	if bellCalls != 1 {
		t.Fatalf("bell calls without focus reports = %d, want 1", bellCalls)
	}

	_, _ = m.Update(tea.FocusMsg{})
	_, _ = m.handleChatMsgfunc(chatMsg{text: "alice: two"})
	if bellCalls != 1 || m.unreadWhileBlurred != 0 {
		t.Fatalf("focused chat rang bell (%d) or counted unread (%d)", bellCalls, m.unreadWhileBlurred)
	}

	_, _ = m.Update(tea.BlurMsg{})
	_, _ = m.handleChatMsgfunc(chatMsg{text: "alice: three"})
	_, _ = m.handleChatMsgfunc(chatMsg{text: "alice: four"})
	if bellCalls != 3 || m.unreadWhileBlurred != 2 {
		t.Fatalf("blurred chat: bell=%d unread=%d, want 3 and 2", bellCalls, m.unreadWhileBlurred)
	}
	if got := m.View().WindowTitle; got != "(2) Mobius · Bell Server" {
		t.Fatalf("window title = %q", got)
	}

	_, _ = m.Update(tea.FocusMsg{})
	if m.unreadWhileBlurred != 0 || m.View().WindowTitle != "Mobius · Bell Server" {
		t.Fatalf("focus did not clear unread count: %d", m.unreadWhileBlurred)
	}
}

func TestViewReportsTransferProgressAndMouseMode(t *testing.T) {
	m := newTestModel(t)
	if v := m.View(); v.ProgressBar != nil || v.MouseMode != tea.MouseModeCellMotion || !v.ReportFocus {
		t.Fatalf("idle view = progress %v, mouse %v, focus %v", v.ProgressBar, v.MouseMode, v.ReportFocus)
	}
	m.taskManager.Add(&Task{ID: "a", Status: TaskActive, TotalBytes: 100, TransferredBytes: 25})
	m.taskManager.Add(&Task{ID: "b", Status: TaskActive, TotalBytes: 100, TransferredBytes: 75})
	if bar := m.View().ProgressBar; bar == nil || bar.State != tea.ProgressBarDefault || bar.Value != 50 {
		t.Fatalf("progress bar = %#v, want 50%%", bar)
	}
	m.prefs.DisableMouse = true
	if m.View().MouseMode != tea.MouseModeNone {
		t.Fatal("mouse stayed on after being disabled")
	}
}

func TestMouseClicksSwitchTabsAndSelectUsers(t *testing.T) {
	m, first := newServerUITestModel(t)
	second := newTestSession("second")
	second.DisplayName = "Second"
	second.serverScreen = NewServerScreen(m)
	m.sessions = append(m.sessions, second)

	_, regions := m.tabBar()
	var secondTab tabRegion
	for _, region := range regions {
		if region.sessionIndex == 1 {
			secondTab = region
		}
	}
	_, _ = m.Update(tea.MouseClickMsg{X: secondTab.start + 1, Y: 0, Button: tea.MouseLeft})
	if m.activeSessionIndex != 1 {
		t.Fatalf("tab click selected session %d, want 1", m.activeSessionIndex)
	}
	m.activeSessionIndex = 0

	screen := first.serverScreen
	userX := screen.chatPaneWidth() + 2
	userY := m.TabBarHeight() + userListTop + 1 // bob
	_, cmd := m.Update(tea.MouseClickMsg{X: userX, Y: userY, Button: tea.MouseLeft})
	if cmd != nil || !screen.focusOnUserList || screen.selectedUserIdx != 1 {
		t.Fatalf("first click: focus=%v selected=%d", screen.focusOnUserList, screen.selectedUserIdx)
	}
	_, cmd = m.Update(tea.MouseClickMsg{X: userX, Y: userY, Button: tea.MouseLeft})
	if cmd == nil {
		t.Fatal("second click on the selected user did not open a message")
	}

	_, _ = m.Update(tea.MouseClickMsg{X: 2, Y: 5, Button: tea.MouseLeft})
	if screen.focusOnUserList {
		t.Fatal("clicking the chat did not return focus to the chat input")
	}
}

func TestMouseWheelScrollsChat(t *testing.T) {
	m, session := newServerUITestModel(t)
	screen := session.serverScreen
	for range 80 {
		screen.AddChatMessage("line")
	}
	_, _ = m.Update(tea.MouseWheelMsg{X: 5, Y: 5, Button: tea.MouseWheelUp})
	if !screen.scrolledBack() || !screen.keys.JumpToLatest.Enabled() {
		t.Fatal("wheel up did not scroll the chat back")
	}
}

func TestDialogsDrawOverDimmedScreen(t *testing.T) {
	m, session := newServerUITestModel(t)
	session.serverScreen.AddChatMessage("backdrop text")
	_, _ = m.handleErrorMsg(errorMsg{text: "boom"})

	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"backdrop text", "boom", "Mobius", "F1"} {
		if !strings.Contains(view, want) {
			t.Fatalf("overlay view omitted %q: %q", want, view)
		}
	}
}

// withoutIcons is images without the user list's icons.
func withoutIcons(images []tea.Image) []tea.Image {
	var out []tea.Image
	for _, img := range images {
		if _, ok := img.Image.(*iconPicture); !ok {
			out = append(out, img)
		}
	}
	return out
}

func TestOverlayHidesOnlyCoveredImages(t *testing.T) {
	m, session := newServerUITestModel(t)
	session.serverScreen.SetBanner(session.ID, serverBanner{frames: []image.Image{image.NewRGBA(image.Rect(0, 0, 468, 60))}})
	if images := withoutIcons(m.View().Images); len(images) != 1 || images[0].Y != m.TabBarHeight()+1 || images[0].X != 1 {
		t.Fatalf("server view images = %#v", images)
	}

	// A small dialog in the middle leaves the banner at the top visible.
	m.quickMenuScreen = NewQuickMenuScreen(m)
	m.PushScreen(ScreenQuickMenu)
	if images := withoutIcons(m.View().Images); len(images) != 1 {
		t.Fatalf("quick menu hid a banner it does not cover: %#v", images)
	}
	_, images := m.overlayView(tea.NewView(strings.Repeat(strings.Repeat("x", m.width)+"\n", m.height)))
	if len(images) != 0 {
		t.Fatal("full-window dialog left the banner drawn over it")
	}
}

func TestChatFormattingColorsNamesLinksAndTimestamps(t *testing.T) {
	m, session := newServerUITestModel(t)
	m.now = time.Date(2026, 1, 2, 13, 45, 0, 0, time.UTC)
	m.addChatMessage(session, "alice: see https://example.com/page.")
	m.addSystemMessage(session, "→", "bob joined")

	screen := session.serverScreen
	if !strings.Contains(screen.chatContent, "\x1b]8;;https://example.com/page") {
		t.Fatalf("chat link is not a hyperlink: %q", screen.chatContent)
	}
	if !strings.Contains(ansi.Strip(screen.chatContent), "→ bob joined") {
		t.Fatalf("system message missing: %q", screen.chatContent)
	}
	if len(screen.chatGutter) == 0 || !strings.Contains(ansi.Strip(screen.chatGutter[0]), "13:45") {
		t.Fatalf("gutter = %q", screen.chatGutter)
	}
	if !strings.Contains(ansi.Strip(screen.View().Content), "13:45 alice:") {
		t.Fatal("timestamp gutter not shown beside the message")
	}
}

func TestLinkifyLeavesPlainTextAlone(t *testing.T) {
	if got := linkify("no links here"); got != "no links here" {
		t.Fatalf("linkify changed plain text: %q", got)
	}
	got := linkify("go to www.example.org, then")
	if !strings.Contains(got, "\x1b]8;;https://www.example.org") || !strings.Contains(ansi.Strip(got), "www.example.org, then") {
		t.Fatalf("linkify www = %q", got)
	}
}

func TestServerScreenHelpToggleOnlyFromUserList(t *testing.T) {
	_, session := newServerUITestModel(t)
	screen := session.serverScreen
	_, _ = screen.handleKeys(keyPress("?"))
	if screen.help.ShowAll || screen.chatInput.Value() != "?" {
		t.Fatalf("? in chat input toggled help (%v) or was lost (%q)", screen.help.ShowAll, screen.chatInput.Value())
	}
	before := screen.chatViewport.Height()
	_, _ = screen.handleKeys(keyPress("tab"))
	_, _ = screen.handleKeys(keyPress("?"))
	if !screen.help.ShowAll || screen.chatViewport.Height() >= before {
		t.Fatalf("full help: shown=%v chat height %d -> %d", screen.help.ShowAll, before, screen.chatViewport.Height())
	}
}

func TestNewsThreadConnectors(t *testing.T) {
	m := newTestModel(t)
	screen := NewNewsScreen(m)
	screen.expandedArticles = map[uint32]bool{1: true, 2: true}
	screen.SetArticles([]newsArticleItem{
		{id: 1, title: "Root"},
		{id: 2, parentID: 1, title: "Reply"},
		{id: 3, parentID: 2, title: "Nested"},
		{id: 4, parentID: 1, title: "Later"},
	})
	var titles []string
	for _, item := range screen.list.Items() {
		titles = append(titles, item.(newsArticleItem).subject())
	}
	if len(titles) != 4 {
		t.Fatalf("thread titles = %q", titles)
	}
	want := []string{"▾ Root", "├──   Later", "╰── ▾ Reply", "   ╰──   Nested"}
	for i, title := range titles {
		if !strings.HasSuffix(title, strings.TrimLeft(want[i], " ")) || !strings.HasPrefix(title, want[i][:3]) {
			t.Fatalf("thread titles = %q, want %q", titles, want)
		}
	}
}

func TestColumnDelegateRendersAlignedRows(t *testing.T) {
	delegate := newAccountDelegate()
	items := []list.Item{
		accountItem{login: "admin", name: "Administrator", hasPass: true},
		accountItem{login: "guest", name: "Guest"},
	}
	l := list.New(items, delegate, 60, 10)
	var selected, other bytes.Buffer
	delegate.Render(&selected, l, 0, items[0])
	delegate.Render(&other, l, 1, items[1])

	if got := ansi.Strip(selected.String()); !strings.HasPrefix(got, "❯ admin") || !strings.Contains(got, "••••") || ansi.StringWidth(got) != 60 {
		t.Fatalf("selected row = %q", got)
	}
	header := ansi.Strip(delegate.Header(60))
	row := ansi.Strip(other.String())
	if strings.Index(header, "Name") != strings.Index(row, "Guest") {
		t.Fatalf("columns misaligned:\n%q\n%q", header, row)
	}
}

func TestServerBannerDownload(t *testing.T) {
	var picture bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 4, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	if err := png.Encode(&picture, img); err != nil {
		t.Fatal(err)
	}

	server, client := net.Pipe()
	go func() {
		defer func() { _ = server.Close() }()
		// Type 2 says the connection is for a banner.
		handshake := make([]byte, 16)
		if _, err := io.ReadFull(server, handshake); err != nil || string(handshake) != "HTXFREF1\x00\x00\x00\x00\x00\x02\x00\x00" {
			t.Errorf("banner handshake = %q, %v", handshake, err)
			return
		}
		_, _ = server.Write(picture.Bytes())
	}()
	dial := func(context.Context, string, string) (net.Conn, error) { return client, nil }

	reply := bannerReplyMsg{refNum: [4]byte{'R', 'E', 'F', '1'}, transferSize: uint32(picture.Len())}
	got, err := fetchServerBanner("example.com:5500", reply, dial)
	if err != nil || len(got.frames) != 1 || got.frames[0].Bounds().Dx() != 4 {
		t.Fatalf("fetchServerBanner = %v, %v", got, err)
	}
}

func TestDownloadBannerReplyIgnoresErrorsAndForwardsRefNum(t *testing.T) {
	m, collector := newProtocolTestModel(t)
	ctx := context.WithValue(context.Background(), sessionIDKey, "s")

	_, _ = m.HandleDownloadBanner(ctx, nil, &hotline.Transaction{ErrorCode: 1})
	if len(collector.all()) != 0 {
		t.Fatal("banner error produced a message")
	}

	size := make([]byte, 4)
	binary.BigEndian.PutUint32(size, 1234)
	_, _ = m.HandleDownloadBanner(ctx, nil, &hotline.Transaction{Fields: []hotline.Field{
		hotline.NewField(hotline.FieldRefNum, []byte{1, 2, 3, 4}),
		hotline.NewField(hotline.FieldTransferSize, size),
	}})
	messages := collector.all()
	if len(messages) != 1 {
		t.Fatalf("messages = %#v", messages)
	}
	reply, ok := messages[0].(SessionMsg).Msg.(bannerReplyMsg)
	if !ok || reply.refNum != [4]byte{1, 2, 3, 4} || reply.transferSize != 1234 {
		t.Fatalf("banner reply = %#v", messages[0])
	}

	session := newTestSession("s")
	if cmd := m.reduceBannerReply(session, bannerReplyMsg{transferSize: maxBannerBytes + 1}); cmd != nil {
		t.Fatal("oversized banner was requested")
	}
}

func TestHomeBannerAnimatesOnlyOnHome(t *testing.T) {
	m := newTestModel(t)
	m.homeScreen = NewHomeScreen(m)
	_, cmd := m.Update(homeBannerFrameMsg{})
	if cmd == nil || m.homeScreen.bannerPhase != 1 {
		t.Fatalf("home frame: cmd=%v phase=%d", cmd != nil, m.homeScreen.bannerPhase)
	}

	m.PushScreen(ScreenSettings)
	if _, cmd = m.handleHomeBannerFrame(homeBannerFrameMsg{}); cmd != nil || m.bannerAnimating {
		t.Fatal("banner kept animating off the home screen")
	}
	m.NavigateTo(ScreenHome)
	if _, cmd = m.Update(struct{}{}); cmd == nil || !m.bannerAnimating {
		t.Fatal("returning home did not restart the banner animation")
	}
}

func TestBannerSizedFromCellShapeInsideChatBox(t *testing.T) {
	m, session := newServerUITestModel(t)
	screen := session.serverScreen
	banner := image.NewRGBA(image.Rect(0, 0, 468, 60))
	_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: bannerLoadedMsg{banner: serverBanner{frames: []image.Image{banner}}}})

	// 71 cells of 10x20 pixels: 710 pixels wide, so 91 high, about 5 rows.
	if screen.bannerRows != 5 || screen.bannerFit != tea.FitCover {
		t.Fatalf("banner box = %d rows, fit %v", screen.bannerRows, screen.bannerFit)
	}
	_, _ = m.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 10})
	if screen.bannerRows != 7 || screen.bannerFit != tea.FitContain {
		t.Fatalf("square cells: %d rows, fit %v, want the 7-row cap", screen.bannerRows, screen.bannerFit)
	}

	img := m.View().Images[0]
	lines := strings.Split(ansi.Strip(m.View().Content), "\n")
	border := lines[img.Y-1]
	row := []rune(lines[img.Y])
	if !strings.HasPrefix(border, "╭") || row[img.X-1] != '│' || row[img.X+img.Width] != '│' ||
		!strings.HasPrefix(lines[img.Y+img.Height], "│") {
		t.Fatalf("banner box %+v not inside the chat border:\n%s", img, strings.Join(lines[:img.Y+img.Height+1], "\n"))
	}
}

func TestAnimatedBannerCyclesFrames(t *testing.T) {
	var buf bytes.Buffer
	frame := func(c uint8) *image.Paletted {
		p := image.NewPaletted(image.Rect(0, 0, 2, 2), palette.Plan9)
		p.Set(0, 0, color.RGBA{R: c, A: 255})
		return p
	}
	if err := gif.EncodeAll(&buf, &gif.GIF{
		Image: []*image.Paletted{frame(255), frame(0), frame(128)},
		Delay: []int{10, 0, 20}, // 0 means the browser default of 100ms
	}); err != nil {
		t.Fatal(err)
	}
	banner, err := decodeBanner(buf.Bytes())
	if err != nil || len(banner.frames) != 3 || !banner.loop {
		t.Fatalf("decodeBanner = %d frames, loop %v, %v", len(banner.frames), banner.loop, err)
	}
	if banner.delays[0] != 100*time.Millisecond || banner.delays[1] != 100*time.Millisecond || banner.delays[2] != 200*time.Millisecond {
		t.Fatalf("delays = %v", banner.delays)
	}

	m, session := newServerUITestModel(t)
	screen := session.serverScreen
	cmd := screen.SetBanner(session.ID, banner)
	if cmd == nil {
		t.Fatal("animated banner did not schedule a frame")
	}
	seen := map[image.Image]bool{m.View().Images[0].Image: true}
	for range 3 {
		_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: bannerFrameMsg{seq: screen.bannerSeq}})
		seen[m.View().Images[0].Image] = true
	}
	if len(seen) != 3 || screen.bannerFrame != 0 {
		t.Fatalf("saw %d frames, now on frame %d", len(seen), screen.bannerFrame)
	}

	// Ticks for a replaced banner stop.
	old := screen.bannerSeq
	screen.SetBanner(session.ID, banner)
	if cmd := screen.AdvanceBanner(session.ID, old, true); cmd != nil {
		t.Fatal("stale banner tick kept animating")
	}
	banner.loop = false
	screen.SetBanner(session.ID, banner)
	screen.bannerFrame = 2
	if cmd := screen.AdvanceBanner(session.ID, screen.bannerSeq, true); cmd != nil {
		t.Fatal("banner that plays once kept going after its last frame")
	}
}

func TestToastsSitBottomRightClearOfTheBanner(t *testing.T) {
	m, session := newServerUITestModel(t)
	session.serverScreen.SetBanner(session.ID, serverBanner{frames: []image.Image{image.NewRGBA(image.Rect(0, 0, 468, 60))}})
	banner := m.View().Images[0]

	_ = m.pushToast(toastInfo, "older")
	_ = m.pushToast(toastSuccess, "Transfer complete: katamari.zip")
	settleToasts(t, m)
	screenHeight := lipgloss.Height(m.View().Content)
	_, areas := m.toastLayers(screenHeight)
	newest, older := areas[0], areas[1]
	if newest.Max.Y != screenHeight-toastBottomMargin || newest.Max.X != m.width-1 || older.Max.Y != newest.Min.Y {
		t.Fatalf("toasts at %v and %v, want stacked up from the bottom-right corner", newest, older)
	}
	if images := withoutIcons(m.View().Images); len(images) != 1 || images[0].Clip != nil || images[0] != banner {
		t.Fatalf("toasts changed the banner: %+v", images)
	}
}

func TestClipImagesAroundSplitsPicturesAroundAnArea(t *testing.T) {
	img := tea.Image{Image: image.NewRGBA(image.Rect(0, 0, 10, 10)), X: 0, Y: 0, Width: 20, Height: 10}
	hole := image.Rect(15, 0, 30, 3) // the top-right corner
	pieces := clipImagesAround([]tea.Image{img}, hole)
	if len(pieces) != 2 {
		t.Fatalf("pieces = %+v, want below and left of the hole", pieces)
	}
	for _, piece := range pieces {
		if piece.Clip == nil || piece.Clip.Overlaps(hole) || piece.Image != img.Image {
			t.Fatalf("piece %+v draws over %v", piece, hole)
		}
	}
	if kept := clipImagesAround([]tea.Image{img}, image.Rect(30, 30, 40, 40)); len(kept) != 1 || kept[0].Clip != nil {
		t.Fatalf("picture away from the area was changed: %+v", kept)
	}
}

func TestClickingDialogButtonsAndMenuRows(t *testing.T) {
	m := newTestModel(t)
	m.width, m.height = 100, 30
	_, _ = m.handleErrorMsg(errorMsg{text: "boom"})

	// Find the Close button on screen.
	lines := strings.Split(ansi.Strip(m.View().Content), "\n")
	var x, y int
	for row, line := range lines {
		if at := strings.Index(line, "Close"); at >= 0 {
			x, y = ansi.StringWidth(line[:at])+1, row
		}
	}
	if y == 0 {
		t.Fatal("Close button not found")
	}
	_, cmd := m.Update(tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft})
	if cmd != nil {
		t.Fatal("click outside the dialog did something")
	}
	_, cmd = m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if cmd == nil {
		t.Fatal("clicking Close did nothing")
	}
	if clicked, ok := cmd().(ModalButtonClickedMsg); !ok || clicked.ButtonClicked != "Close" {
		t.Fatalf("click produced %#v", cmd())
	}

	m = newTestModel(t)
	m.width, m.height = 100, 30
	m.quickMenuScreen = NewQuickMenuScreen(m)
	m.PushScreen(ScreenQuickMenu)
	lines = strings.Split(ansi.Strip(m.View().Content), "\n")
	for row, line := range lines {
		if strings.Contains(line, "Browse Tracker") {
			y = row
			break // the quick menu's row, not the home screen's below it
		}
	}
	_, cmd = m.Update(tea.MouseClickMsg{X: m.width / 2, Y: y, Button: tea.MouseLeft})
	if cmd == nil {
		t.Fatal("clicking a menu row did nothing")
	}
	if _, ok := cmd().(QuickMenuTrackerMsg); !ok {
		t.Fatalf("menu click produced %#v", cmd())
	}
}

func TestBannerHiddenWithoutRealImageSupport(t *testing.T) {
	m, session := newServerUITestModel(t)
	screen := session.serverScreen
	m.imageCellsKnown = false
	frames := []image.Image{image.NewRGBA(image.Rect(0, 0, 468, 60)), image.NewRGBA(image.Rect(0, 0, 468, 60))}
	_, cmd := m.Update(SessionMsg{SessionID: session.ID, Msg: bannerLoadedMsg{banner: serverBanner{frames: frames, delays: []time.Duration{time.Second, time.Second}, loop: true}}})
	if cmd == nil || screen.bannerRows != 0 || len(m.View().Images) != 0 {
		t.Fatal("banner shown before the terminal said how it draws images")
	}

	_, _ = m.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolHalfBlocks, CellWidth: 10, CellHeight: 20})
	if screen.bannerRows != 0 || len(m.View().Images) != 0 {
		t.Fatal("banner shown with half blocks")
	}
	if cmd := screen.AdvanceBanner(session.ID, screen.bannerSeq, true); cmd != nil {
		t.Fatal("hidden banner kept animating")
	}

	_, _ = m.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolITerm2, CellWidth: 10, CellHeight: 20})
	if screen.bannerRows == 0 || len(withoutIcons(m.View().Images)) != 1 {
		t.Fatal("banner not shown once the terminal can draw it")
	}
}

func TestHotlineTextDecodesMacRoman(t *testing.T) {
	if got := hotlineText([]byte("caf\xc3\xa9 ☃")); got != "café ☃" {
		t.Fatalf("UTF-8 text changed: %q", got)
	}
	// "It’s" with a Mac Roman curly apostrophe (0xD5).
	if got := hotlineText([]byte("It\xd5s")); got != "It’s" {
		t.Fatalf("Mac Roman text = %q", got)
	}
}

func TestMacRomanFileNamesShowDecodedButRequestRawBytes(t *testing.T) {
	m := newTestModel(t)
	screen := NewFilesScreen(m)
	var fn hotline.FileNameWithInfo
	fn.Name = []byte("R\x8esum\x8e")
	fn.Type = "TEXT"
	screen.SetFiles([]hotline.FileNameWithInfo{fn})
	item := screen.list.Items()[0].(fileItem)
	if item.name != "R\x8esum\x8e" || !strings.Contains(item.Cells()[0], "Résumé") {
		t.Fatalf("item name %q, cells %q", item.name, item.Cells())
	}
	task := &Task{FileName: item.name}
	if task.DisplayName() != "Résumé" {
		t.Fatalf("task display name = %q", task.DisplayName())
	}
}

// cmdMsgs runs a command and any batch it returns, collecting the messages.
func cmdMsgs(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		var msgs []tea.Msg
		for _, c := range batch {
			msgs = append(msgs, cmdMsgs(c)...)
		}
		return msgs
	}
	return []tea.Msg{msg}
}

func repaints(cmd tea.Cmd) bool {
	want := reflect.TypeOf(tea.ClearScreen())
	for _, msg := range cmdMsgs(cmd) {
		if reflect.TypeOf(msg) == want {
			return true
		}
	}
	return false
}

func TestScreenChangesRepaintWhenABannerIsInvolved(t *testing.T) {
	m, session := newServerUITestModel(t)
	if _, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: 'l', Mod: tea.ModCtrl})); repaints(cmd) {
		t.Fatal("repainted although no picture was on screen")
	}
	_, _ = m.Update(LogsCancelledMsg{})

	session.serverScreen.SetBanner(session.ID, serverBanner{frames: []image.Image{image.NewRGBA(image.Rect(0, 0, 468, 60))}})
	if _, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: 'l', Mod: tea.ModCtrl})); !repaints(cmd) {
		t.Fatal("leaving a screen with a banner did not repaint")
	}
	if _, cmd := m.Update(LogsCancelledMsg{}); !repaints(cmd) {
		t.Fatal("returning to the banner did not repaint")
	}
	if _, cmd := m.Update(clockTickMsg{}); repaints(cmd) {
		t.Fatal("repainted although the pictures did not change")
	}

	// The menu opens mid-screen, clear of the banner, so the banner's
	// picture doesn't change and a repaint would only flash.
	if _, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: 'k', Mod: tea.ModCtrl})); repaints(cmd) {
		t.Fatal("a dialog clear of the banner repainted")
	}
	if _, cmd := m.Update(QuickMenuCancelledMsg{}); repaints(cmd) || m.visibleScreen() != ScreenServerUI {
		t.Fatal("closing a dialog clear of the banner repainted")
	}

	// In a short window the menu covers part of the banner.
	_, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 14})
	if _, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: 'k', Mod: tea.ModCtrl})); m.imageScene().covered.Empty() || !repaints(cmd) {
		t.Fatalf("opening a dialog over the banner did not repaint (scene %+v)", m.imageScene())
	}
	if _, cmd := m.Update(QuickMenuCancelledMsg{}); !repaints(cmd) {
		t.Fatal("closing a dialog over the banner did not repaint")
	}

	// A new frame swaps the picture in the same box, which leaves nothing
	// stale, so it doesn't repaint.
	frames := []image.Image{image.NewRGBA(image.Rect(0, 0, 468, 60)), image.NewRGBA(image.Rect(0, 0, 468, 60))}
	session.serverScreen.SetBanner(session.ID, serverBanner{frames: frames, delays: []time.Duration{time.Second, time.Second}, loop: true})
	if _, cmd := m.Update(SessionMsg{SessionID: session.ID, Msg: bannerFrameMsg{seq: session.serverScreen.bannerSeq}}); repaints(cmd) || session.serverScreen.bannerFrame != 1 {
		t.Fatal("a new banner frame repainted the screen")
	}
}

// Rewriting the cells beneath the banner makes iTerm2 flash the placeholder
// characters in them, so opening a dialog must leave them as they were.
func TestDialogsLeaveTheCellsBeneathTheBanner(t *testing.T) {
	m, session := newServerUITestModel(t)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	session.serverScreen.SetBanner(session.ID, serverBanner{frames: []image.Image{image.NewRGBA(image.Rect(0, 0, 468, 60))}})
	draw := func() *lipgloss.Canvas {
		return lipgloss.NewCanvas(120, 40).Compose(lipgloss.NewLayer(m.View().Content))
	}
	box := m.imageScene().banner
	if box.Empty() {
		t.Fatal("no banner on screen")
	}
	before := draw()
	for name, key := range map[string]tea.Key{"the menu": {Code: 'k', Mod: tea.ModCtrl}, "the disconnect dialog": {Code: tea.KeyEscape}} {
		_, cmd := m.Update(tea.KeyPressMsg(key))
		for _, msg := range cmdMsgs(cmd) {
			_, _ = m.Update(msg)
		}
		if !isOverlayScreen(m.visibleScreen()) || !m.imageScene().covered.Empty() {
			t.Fatalf("%s is not open clear of the banner", name)
		}
		after := draw()
		for y := box.Min.Y; y < box.Max.Y; y++ {
			for x := box.Min.X; x < box.Max.X; x++ {
				if was, is := before.CellAt(x, y), after.CellAt(x, y); !is.Equal(was) {
					t.Fatalf("%s changed cell (%d, %d) beneath the banner from %+v to %+v", name, x, y, was, is)
				}
			}
		}
		if border := after.CellAt(box.Min.X-1, box.Min.Y); border.Equal(before.CellAt(box.Min.X-1, box.Min.Y)) {
			t.Fatalf("%s did not dim the screen around the banner", name)
		}
		m.NavigateTo(ScreenServerUI)
	}
}

func TestFastBannerFramesAreThrottled(t *testing.T) {
	ms := time.Millisecond
	var frames []image.Image
	for range 6 {
		frames = append(frames, image.NewRGBA(image.Rect(0, 0, 1, 1)))
	}
	// 30ms frames, then a long one: the fast ones merge into 100ms+ steps.
	kept, delays := throttleFrames(frames, []time.Duration{30 * ms, 30 * ms, 30 * ms, 30 * ms, 30 * ms, 500 * ms})
	if len(kept) != 2 || kept[0] != frames[0] || kept[1] != frames[4] {
		t.Fatalf("kept %d frames", len(kept))
	}
	if delays[0] != 120*ms || delays[1] != 530*ms {
		t.Fatalf("delays = %v, want the dropped frames' time kept", delays)
	}
	var total time.Duration
	for _, d := range delays {
		total += d
		if d < minBannerFrameDelay {
			t.Fatalf("frame shown for %v, under the cap", d)
		}
	}
	if total != 650*ms {
		t.Fatalf("animation length %v, want 650ms", total)
	}
}

func TestBannerPausesWhenNobodyCanSeeIt(t *testing.T) {
	m, session := newServerUITestModel(t)
	screen := session.serverScreen
	frames := []image.Image{image.NewRGBA(image.Rect(0, 0, 468, 60)), image.NewRGBA(image.Rect(0, 0, 468, 60))}
	screen.SetBanner(session.ID, serverBanner{frames: frames, delays: []time.Duration{time.Second, time.Second}, loop: true})
	tick := func() tea.Cmd {
		_, cmd := m.Update(SessionMsg{SessionID: session.ID, Msg: bannerFrameMsg{seq: screen.bannerSeq}})
		return cmd
	}

	if tick(); screen.bannerFrame != 1 {
		t.Fatal("visible banner did not advance")
	}
	for name, hide := range map[string]func(){
		"another screen": func() { m.PushScreen(ScreenLogs) },
		"a dialog":       func() { m.quickMenuScreen = NewQuickMenuScreen(m); m.PushScreen(ScreenQuickMenu) },
		"the background": func() { _, _ = m.Update(tea.BlurMsg{}) },
	} {
		hide()
		frame := screen.bannerFrame
		if cmd := tick(); cmd == nil || screen.bannerFrame != frame {
			t.Fatalf("behind %s: frame %d -> %d, still ticking %v", name, frame, screen.bannerFrame, cmd != nil)
		}
		_, _ = m.Update(tea.FocusMsg{})
		m.NavigateTo(ScreenServerUI)
		if tick(); screen.bannerFrame == frame {
			t.Fatalf("banner did not resume after %s", name)
		}
	}
}

func TestITerm2UsesKittyGraphics(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"iTerm2 3.7.9", map[string]string{"TERM_PROGRAM": "iTerm.app", "TERM_PROGRAM_VERSION": "3.7.9"}, true},
		{"iTerm2 4.0", map[string]string{"TERM_PROGRAM": "iTerm.app", "TERM_PROGRAM_VERSION": "4.0.1"}, true},
		{"iTerm2 beta", map[string]string{"TERM_PROGRAM": "iTerm.app", "TERM_PROGRAM_VERSION": "3.7beta2"}, true},
		{"iTerm2 over SSH", map[string]string{"LC_TERMINAL": "iTerm2", "LC_TERMINAL_VERSION": "3.7.0"}, true},
		{"older iTerm2", map[string]string{"TERM_PROGRAM": "iTerm.app", "TERM_PROGRAM_VERSION": "3.6.9"}, false},
		{"unknown version", map[string]string{"TERM_PROGRAM": "iTerm.app"}, false},
		{"iTerm2 in tmux", map[string]string{"TERM_PROGRAM": "iTerm.app", "TERM_PROGRAM_VERSION": "3.7.9", "TMUX": "/tmp/tmux-501/default,1,0"}, false},
		{"Ghostty", map[string]string{"TERM_PROGRAM": "ghostty", "TERM_PROGRAM_VERSION": "1.2.0"}, false},
		{"Terminal.app", map[string]string{"TERM_PROGRAM": "Apple_Terminal", "TERM_PROGRAM_VERSION": "455"}, false},
	}
	for _, tt := range tests {
		protocol, ok := preferredImageProtocol(func(k string) string { return tt.env[k] })
		if ok != tt.want || ok && protocol != tea.ImageProtocolKitty {
			t.Errorf("%s: preferredImageProtocol = %v, %v; want Kitty %v", tt.name, protocol, ok, tt.want)
		}
	}
}

func TestBellIsReturnedAsARawCommand(t *testing.T) {
	m := newTestModel(t)
	m.bell = ringTerminalBell
	m.prefs.EnableBell = true
	session := newTestSession("bell-command")
	session.serverScreen = NewServerScreen(m)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0

	// No focus reports, so the bell rings; it must come back as a command
	// the program writes, not a direct write to the terminal.
	_, cmd := m.handleChatMsgfunc(chatMsg{text: "alice: ping"})
	if cmd == nil {
		t.Fatal("chat message did not return the bell command")
	}
	raw, ok := cmd().(tea.RawMsg)
	if !ok || raw.Msg != "\a" {
		t.Fatalf("bell command returned %#v, want tea.RawMsg with BEL", raw)
	}
}

func TestDrawsPowerlineGlyphs(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"Ghostty", map[string]string{"TERM_PROGRAM": "ghostty", "TERM": "xterm-ghostty"}, true},
		{"Ghostty over SSH", map[string]string{"TERM": "xterm-ghostty"}, true},
		{"kitty", map[string]string{"TERM": "xterm-kitty"}, true},
		{"WezTerm", map[string]string{"TERM_PROGRAM": "WezTerm", "TERM": "xterm-256color"}, true},
		{"iTerm2", map[string]string{"TERM_PROGRAM": "iTerm.app", "TERM": "xterm-256color"}, false},
		{"Terminal.app", map[string]string{"TERM_PROGRAM": "Apple_Terminal", "TERM": "xterm-256color"}, false},
		{"tmux", map[string]string{"TERM_PROGRAM": "tmux", "TERM": "tmux-256color"}, false},
		{"nothing", map[string]string{}, false},
	}
	for _, tt := range tests {
		if got := drawsPowerlineGlyphs(func(k string) string { return tt.env[k] }); got != tt.want {
			t.Errorf("%s: drawsPowerlineGlyphs = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// Rounded tabs are wider by their ends, which must stay inside the window
// and count as part of the tab they end, for clicks.
func TestRoundedTabsKeepClicksAndWidth(t *testing.T) {
	m := newTestModel(t)
	m.sessions = []*ServerSession{
		{DisplayName: "First"},
		{DisplayName: "Second", hasUnreadActivity: true},
	}
	m.activeSessionIndex = 0
	m.width = 80

	square := ansi.Strip(m.RenderTabBar())
	if strings.Contains(square, tabCapLeft) || strings.Contains(square, tabCapRight) {
		t.Fatalf("tabs are rounded in a terminal that can't draw it: %q", square)
	}

	m.roundedTabs = true
	bar, regions := m.tabBar()
	plain := ansi.Strip(bar)
	if n := strings.Count(plain, tabCapLeft); n != 3 {
		t.Fatalf("found %d rounded left ends, want 3 (two tabs and +): %q", n, plain)
	}
	if strings.Count(plain, tabCapRight) != 3 {
		t.Fatalf("rounded right ends don't match the left: %q", plain)
	}
	if w := lipgloss.Width(bar); w != m.width {
		t.Fatalf("tab bar is %d wide, want %d", w, m.width)
	}
	for _, region := range regions {
		for _, x := range []int{region.start, region.end - 1} {
			if got, ok := m.tabAt(x); !ok || got != region.sessionIndex {
				t.Fatalf("click at %d chose %d, %v; want %d", x, got, ok, region.sessionIndex)
			}
		}
		end := ansi.Cut(plain, region.end-1, region.end)
		if ansi.Cut(plain, region.start, region.start+1) != tabCapLeft || end != tabCapRight {
			t.Fatalf("tab %d's region [%d,%d) doesn't run from end to end: %q", region.sessionIndex, region.start, region.end, plain)
		}
	}
}

// sgrOrText splits a rendered line into SGR sequences and runs of text.
var sgrOrText = regexp.MustCompile(`\x1b\[([0-9;]*)m|[^\x1b]+`)

func TestTabBarCellsAllHaveABackground(t *testing.T) {
	m := newTestModel(t)
	m.sessions = []*ServerSession{
		{DisplayName: "First"},
		{DisplayName: "Second", hasUnreadActivity: true},
	}
	m.activeSessionIndex = 0
	m.width = 80

	for _, rounded := range []bool{false, true} {
		m.roundedTabs = rounded
		bar := m.RenderTabBar()
		hasBG := false
		col := 0
		for _, match := range sgrOrText.FindAllStringSubmatch(bar, -1) {
			if !strings.HasPrefix(match[0], "\x1b") {
				if !hasBG {
					t.Fatalf("rounded=%v: %q at column %d is on the terminal's background: %q", rounded, match[0], col, bar)
				}
				col += ansi.StringWidth(match[0])
				continue
			}
			params := strings.Split(match[1], ";")
			for i := 0; i < len(params); i++ {
				switch p := params[i]; {
				case p == "" || p == "0" || p == "49":
					hasBG = false
				case p == "48":
					hasBG = true
					i = len(params) // the rest are the color's
				case p == "38" || p == "58":
					// Skip the color's parameters.
					if i+1 < len(params) && params[i+1] == "2" {
						i += 4
					} else {
						i += 2
					}
				case len(p) == 2 && p[0] == '4' || len(p) == 3 && p[:2] == "10":
					hasBG = true
				}
			}
		}
	}
}
