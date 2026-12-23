package internal

import (
	"bytes"
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
	"github.com/jhalter/mobius-hotline-client/internal/style"
	"github.com/jhalter/mobius-hotline-client/internal/usericon"
)

// iconsIn is the user icons among images.
func iconsIn(images []tea.Image) []tea.Image {
	var out []tea.Image
	for _, img := range images {
		if _, ok := img.Image.(*iconPicture); ok {
			out = append(out, img)
		}
	}
	return out
}

func iconSpecOf(img tea.Image) iconSpec { return img.Image.(*iconPicture).spec }

func TestUserListShowsIcons(t *testing.T) {
	m, session := newServerUITestModel(t)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	screen := session.serverScreen
	screen.SetUserList([]hotline.User{
		{ID: 1, Name: "alice", Icon: 414},
		{ID: 2, Name: "boss", Icon: 150, Flags: hotline.UserFlagAdmin},
		{ID: 3, Name: "sleepy", Icon: 9999, Flags: hotline.UserFlagAway},
	})
	lines := rows(m)
	icons := iconsIn(m.View().Images)
	if len(icons) != 3 {
		t.Fatalf("%d icons for 3 users", len(icons))
	}
	for i, name := range []string{"alice", "boss", "sleepy"} {
		img := icons[i]
		// The icon is on its user's row, with a space before the name.
		row := []rune(lines[img.Y])
		if got := string(row[img.X+iconCols+1 : img.X+iconCols+1+len(name)]); got != name || img.Width != iconCols || img.Height != 1 {
			t.Errorf("icon at (%d, %d) is beside %q, want %q", img.X, img.Y, got, name)
		}
	}
	if strings.ContainsAny(strings.Join(lines, "\n"), "●★◐") {
		t.Error("status markers shown in the user list")
	}
	if iconSpecOf(icons[2]).opacity != awayIconOpacity || iconSpecOf(icons[0]).opacity != 1 {
		t.Error("only those who are away should have a dimmed icon")
	}
	// An ID outside the original set shows the default icon.
	if userIcon(9999).ID != usericon.DefaultID {
		t.Errorf("unknown icon shows as %d", userIcon(9999).ID)
	}
	// The same drawing is the same value, so it is sent only once.
	if again := iconsIn(m.View().Images); again[0].Image != icons[0].Image {
		t.Error("an icon changed from one view to the next")
	}
	// A new font size needs new drawings.
	m.imageCells.CellWidth = 12
	if resized := iconsIn(m.View().Images); resized[0].Image.Bounds().Dx() != 12*iconCols {
		t.Errorf("icon is %v in 12-pixel cells", resized[0].Image.Bounds())
	}
	m.imageCells.CellWidth, m.imageCells.CellHeight = 0, 0
	if size := iconsIn(m.View().Images)[0].Image.Bounds().Size(); size != image.Pt(10*iconCols, 20) {
		t.Errorf("icon is %v with no cell size", size)
	}
}

// Icons beside text are drawn at a whole multiple of their size, which keeps
// pixel art sharp, in cells of the usual shapes.
func TestIconsBesideTextStaySharp(t *testing.T) {
	for _, cell := range []image.Point{{X: 7, Y: 16}, {X: 14, Y: 32}, {X: 8, Y: 16}, {X: 10, Y: 20}} {
		m, _ := newServerUITestModel(t)
		m.imageCells.CellWidth, m.imageCells.CellHeight = cell.X, cell.Y
		scale := cell.Y / 16
		for _, id := range []int{401, 414, 2125} { // a folder, a user and a wide icon
			src, _ := usericon.Lookup(id)
			picture := m.iconImage(id, userIconCols(id), 1, 1).Image.(*iconPicture)
			native := image.Pt(16, 16)
			if src.Wide() {
				native.X = 32
			}
			want := src.Draw(native.Mul(scale), usericon.Style{Background: picture.spec.background, Opacity: 1})
			at := picture.Rect.Size().Sub(want.Rect.Size()).Div(2)
			for y := range want.Rect.Dy() {
				for x := range want.Rect.Dx() {
					if got := picture.NRGBAAt(at.X+x, at.Y+y); got != want.NRGBAAt(x, y) {
						t.Fatalf("icon %d in %v cells is not at %d×: pixel (%d, %d) is %v, want %v", id, cell, scale, x, y, got, want.NRGBAAt(x, y))
					}
				}
			}
		}
	}
}

// The settings' preview and the icon picker show icons as large as their box
// allows at a whole multiple of their size.
func TestLargeIconsStaySharp(t *testing.T) {
	sizes := map[int]image.Point{414: {X: 16, Y: 16}, 2125: {X: 32, Y: 16}, 201: {X: 32, Y: 32}}
	for _, cell := range []image.Point{{X: 7, Y: 16}, {X: 14, Y: 32}, {X: 8, Y: 16}, {X: 8, Y: 17}, {X: 9, Y: 18}, {X: 10, Y: 20}} {
		m, _ := newServerUITestModel(t)
		m.imageCells.CellWidth, m.imageCells.CellHeight = cell.X, cell.Y
		for id, native := range sizes {
			src, _ := usericon.Lookup(id)
			picture := m.iconImage(id, previewCols, previewRows, 1).Image.(*iconPicture)
			box := picture.Rect.Size()
			scale := min(box.X/native.X, box.Y/native.Y)
			want := src.Draw(native.Mul(scale), usericon.Style{Background: picture.spec.background, Opacity: 1})
			if scale < 1 {
				t.Fatalf("icon %d does not fit in %v cells", id, cell)
			}
			at := box.Sub(want.Rect.Size()).Div(2)
			for y := range want.Rect.Dy() {
				for x := range want.Rect.Dx() {
					if got := picture.NRGBAAt(at.X+x, at.Y+y); got != want.NRGBAAt(x, y) {
						t.Fatalf("icon %d in %v cells is not at %d×: pixel (%d, %d) is %v, want %v", id, cell, scale, x, y, got, want.NRGBAAt(x, y))
					}
				}
			}
		}
	}
}

func TestUserListWidensForWideIcons(t *testing.T) {
	m, session := newServerUITestModel(t)
	session.serverScreen.SetUserList([]hotline.User{{ID: 1, Name: "alice", Icon: 414}, {ID: 2, Name: "moof", Icon: 2125}})
	icons := iconsIn(m.View().Images)
	if icons[0].Width != iconCols || icons[1].Width != wideIconCols || icons[0].X != icons[1].X+1 {
		t.Fatalf("icons at %+v; want the narrow one centered over the wide one", icons)
	}
	lines := rows(m)
	if strings.Index(lines[icons[0].Y], "alice") != strings.Index(lines[icons[1].Y], "moof") {
		t.Fatal("names do not line up")
	}
}

func TestUserListIconsScrollWithTheList(t *testing.T) {
	m, session := newServerUITestModel(t)
	var users []hotline.User
	for i := range 60 {
		users = append(users, hotline.User{ID: hotline.ClientID(i + 1), Name: "user", Icon: uint16(128 + i)})
	}
	screen := session.serverScreen
	screen.SetUserList(users)
	screen.selectedUserIdx = 59
	screen.setFocusOnUserList(true)
	icons := iconsIn(m.View().Images)
	last := icons[len(icons)-1]
	if iconSpecOf(last).id != 128+59 || len(icons) >= 60 {
		t.Fatalf("%d icons, the last %d", len(icons), iconSpecOf(last).id)
	}
	if row := rows(m)[last.Y]; !strings.Contains(row, "user") {
		t.Fatalf("last icon is on row %q", row)
	}
}

func TestUserListWithoutPictures(t *testing.T) {
	m, _ := newServerUITestModel(t)
	_, _ = m.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolHalfBlocks, CellWidth: 10, CellHeight: 20})
	if got := iconsIn(m.View().Images); len(got) != 0 {
		t.Fatalf("%d icons drawn with half blocks", len(got))
	}
	if view := strings.Join(rows(m), "\n"); !strings.Contains(view, "│ alice") || strings.ContainsAny(view, "●★◐") {
		t.Fatalf("want names alone, with no icon column or status markers:\n%s", view)
	}
	_, _ = m.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	if len(iconsIn(m.View().Images)) != 2 {
		t.Fatal("icons not shown once the terminal can draw them")
	}
}

func TestIconsDimBeneathDialogsAndPanels(t *testing.T) {
	m, session := newServerUITestModel(t)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	session.serverScreen.SetBanner(session.ID, serverBanner{frames: []image.Image{image.NewRGBA(image.Rect(0, 0, 468, 60))}})
	m.quickMenuScreen = NewQuickMenuScreen(m)
	m.PushScreen(ScreenQuickMenu)
	icons := iconsIn(m.View().Images)
	if len(icons) != 2 || iconSpecOf(icons[0]).opacity != backdropIconOpacity {
		t.Fatalf("icons beneath a dialog: %+v", icons)
	}
	m.PopScreen()

	// Settings leaves the user list clear in a wide window.
	_ = m.handleHomeSettingsMsg()
	m.settingsScreen.form.Update(huh.NextField())
	images := m.View().Images
	bright := 0
	for _, img := range iconsIn(images) {
		if iconSpecOf(img).opacity == 1 {
			bright++
		}
	}
	if len(images) != 3 || bright != 1 {
		t.Fatalf("%d pictures, %d bright, around the settings panel; want two dimmed icons and the preview", len(images), bright)
	}
}

// openSettings opens Settings with an icon chosen and its field focused.
func openSettings(t *testing.T, m *Model, icon int) *SettingsScreen {
	t.Helper()
	m.prefs.IconID = icon
	_ = m.handleHomeSettingsMsg()
	s := m.settingsScreen
	_, _ = s.Update(huh.NextField())
	if !s.iconField.focused {
		t.Fatal("icon field is not focused")
	}
	return s
}

func TestSettingsPreviewsTheIcon(t *testing.T) {
	m := newTestModel(t)
	_, _ = m.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	s := openSettings(t, m, 2125)

	view := s.View()
	if len(view.Images) != 1 || iconSpecOf(view.Images[0]).id != 2125 || view.Images[0].Clip != nil {
		t.Fatalf("preview = %+v", view.Images)
	}
	lines := strings.Split(ansi.Strip(view.Content), "\n")
	img := view.Images[0]
	if !strings.Contains(lines[img.Y], "Moof") || !strings.Contains(lines[img.Y+1], "Icon ID 2125") {
		t.Fatalf("preview is beside %q and %q", lines[img.Y], lines[img.Y+1])
	}
	for _, mark := range iconPreviewMarks {
		if strings.Contains(view.Content, mark) {
			t.Fatal("placeholder left in the view")
		}
	}

	// The preview goes when the form scrolls past it, and there is none for
	// an empty ID.
	s.iconID = ""
	s.redrawForm()
	if view := s.View(); len(view.Images) != 0 || !strings.Contains(ansi.Strip(view.Content), "None") {
		t.Fatal("preview shown without an icon")
	}
	s.iconID = "60000"
	s.redrawForm()
	if !strings.Contains(ansi.Strip(s.View().Content), "Not an original icon") {
		t.Fatal("unknown icon not pointed out")
	}
	s.SetSize(100, 16)
	for range 9 {
		_, _ = s.Update(huh.NextField())
	}
	if view := s.View(); len(view.Images) != 0 {
		t.Fatalf("preview shown while scrolled out of view: %+v", view.Images)
	}
}

func TestIconPreviewClipsWithTheForm(t *testing.T) {
	marks := func(row int) string { return "ab" + strings.Repeat(iconPreviewMarks[row], previewCols) + "c" }
	for _, c := range []struct {
		name, view string
		y          int
		clip       [2]int
	}{
		{"whole", "x\n" + marks(0) + "\n" + marks(1), 1, [2]int{1, 3}},
		{"top cut off", marks(1) + "\nx", -1, [2]int{0, 1}},
		{"bottom cut off", "x\n" + marks(0), 1, [2]int{1, 2}},
		{"hidden", "x\ny", 0, [2]int{}},
	} {
		blanked, x, y, clip := placeIconPreview(c.view)
		if y != c.y || clip != c.clip || (clip[0] < clip[1] && x != 2) {
			t.Errorf("%s: at (%d, %d), rows %v", c.name, x, y, clip)
		}
		if ansi.StringWidth(blanked) != ansi.StringWidth(c.view) {
			t.Errorf("%s: blanking changed the width", c.name)
		}
	}
}

func TestIconFieldKeys(t *testing.T) {
	value := "414"
	f := newIconField(&value, func() bool { return false })
	_ = f.WithKeyMap(enterSubmitsKeyMap())
	_ = f.Focus()
	press := func(msg tea.Msg, want string) {
		t.Helper()
		if _, _ = f.Update(msg); value != want {
			t.Fatalf("after %v the icon is %q, want %q", msg, value, want)
		}
	}
	press(specialKey(tea.KeyRight), "415")
	press(specialKey(tea.KeyLeft), "414")
	// The first digit starts a new number; more add to it.
	press(keyPress("2"), "2")
	press(keyPress("1"), "21")
	press(keyPress("x"), "21")
	press(specialKey(tea.KeyBackspace), "2")
	press(tea.PasteMsg{Content: " 2125 "}, "2125")
	press(tea.PasteMsg{Content: "70000"}, "2125")
	// Stepping from a number between two icons goes to its neighbors, and
	// goes round at the ends.
	value = "300"
	press(specialKey(tea.KeyRight), "400")
	value = "300"
	press(specialKey(tea.KeyLeft), "278")
	value = "31337"
	press(specialKey(tea.KeyRight), "128")
	press(specialKey(tea.KeyLeft), "31337")
	value = "65535"
	press(specialKey(tea.KeyRight), "128")

	if _, cmd := f.Update(specialKey(tea.KeyTab)); cmd == nil {
		t.Fatal("tab does not leave the field")
	}
	if _, cmd := f.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}); cmd == nil {
		t.Fatal("shift+tab does not leave the field")
	}
	if f.GetValue() != "128" || f.GetKey() != "iconID" || f.Error() != nil || f.Skip() || f.Zoom() || len(f.KeyBinds()) != 2 || f.Init() != nil {
		t.Fatal("field does not behave as a plain huh field")
	}
	if err := f.RunAccessible(nil, nil); err != nil {
		t.Fatal(err)
	}
	if view := ansi.Strip(f.WithWidth(50).WithHeight(0).View()); !strings.Contains(view, "Storm trooper") {
		t.Fatalf("unthemed view = %q", view)
	}
}

func TestIconPickerChoosesAnIcon(t *testing.T) {
	m := newTestModel(t)
	_, _ = m.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	s := openSettings(t, m, 414)
	_, _ = m.Update(specialKey(tea.KeySpace))
	p := s.picker
	if p == nil {
		t.Fatal("space did not open the icon picker")
	}
	if icon, _ := p.selectedIcon(); icon.ID != 414 {
		t.Fatalf("picker starts at %d", icon.ID)
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "Choose an Icon") || !strings.Contains(view, "User  ID 414") || !strings.Contains(view, "of 649") {
		t.Fatalf("picker view:\n%s", view)
	}
	if got := len(iconsIn(m.View().Images)); got != p.cols*p.rows {
		t.Fatalf("%d icons on a %d×%d grid", got, p.cols, p.rows)
	}

	for _, r := range "moof" {
		_, _ = m.Update(keyPress(string(r)))
	}
	if icon, ok := p.selectedIcon(); !ok || icon.ID != 2125 || len(p.icons) != 1 {
		t.Fatalf("search found %d icons, first %+v", len(p.icons), icon)
	}
	_, _ = m.Update(specialKey(tea.KeyEnter))
	if s.picker != nil || s.iconID != "2125" || !strings.Contains(ansi.Strip(s.View().Content), "Moof") {
		t.Fatalf("after choosing, picker open %v and icon %q", s.picker != nil, s.iconID)
	}
	if saved := runCommandAs[SettingsSavedMsg](t, s.handleSubmit()); saved.IconID != 2125 {
		t.Fatalf("saved icon %d", saved.IconID)
	}
}

func TestIconPickerNavigation(t *testing.T) {
	m := newTestModel(t)
	_, _ = m.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	s := openSettings(t, m, 128)
	s.openPicker()
	p := s.picker
	last := len(p.icons) - 1
	for _, step := range []struct {
		key  tea.KeyPressMsg
		want int
	}{
		{specialKey(tea.KeyLeft), 0},
		{specialKey(tea.KeyUp), 0},
		{specialKey(tea.KeyRight), 1},
		{specialKey(tea.KeyDown), 1 + p.cols},
		{specialKey(tea.KeyUp), 1},
		{specialKey(tea.KeyPgDown), 1 + p.cols*p.rows},
		{specialKey(tea.KeyPgUp), 1},
		{specialKey(tea.KeyEnd), last},
		{specialKey(tea.KeyDown), last},
		{specialKey(tea.KeyRight), last},
		{specialKey(tea.KeyHome), 0},
	} {
		_, _ = s.Update(step.key)
		if p.selected != step.want {
			t.Fatalf("%s selected %d, want %d", step.key, p.selected, step.want)
		}
		if row := p.selected / p.cols; row < p.top || row >= p.top+p.rows {
			t.Fatalf("%s left the selection off screen", step.key)
		}
	}

	_, _ = s.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if p.selected != p.cols {
		t.Fatalf("wheel down selected %d", p.selected)
	}
	_, _ = s.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	_, _ = s.Update(tea.MouseWheelMsg{Button: tea.MouseWheelLeft})
	if p.selected != 0 {
		t.Fatalf("wheel up selected %d", p.selected)
	}

	// A search with no results says so, and can't be chosen from.
	_, _ = s.Update(tea.PasteMsg{Content: "zzz"})
	if view := ansi.Strip(s.View().Content); !strings.Contains(view, "No icons match “zzz”") {
		t.Fatalf("empty search:\n%s", view)
	}
	_, _ = s.Update(specialKey(tea.KeyEnter))
	if s.picker == nil {
		t.Fatal("enter chose an icon that is not there")
	}
	// Esc clears the search, then leaves.
	_, _ = s.Update(specialKey(tea.KeyEscape))
	if s.picker == nil || len(p.icons) != last+1 {
		t.Fatal("esc did not clear the search")
	}
	_, _ = s.Update(specialKey(tea.KeyEscape))
	if s.picker != nil || s.iconID != "128" {
		t.Fatal("esc did not leave the picker with the icon as it was")
	}
}

func TestIconPickerMouse(t *testing.T) {
	m := newTestModel(t)
	_, _ = m.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	s := openSettings(t, m, 128)
	s.openPicker()
	img := iconsIn(m.View().Images)[s.picker.cols+1] // second row, second column
	click := tea.MouseClickMsg{X: img.X + 1, Y: img.Y + 1, Button: tea.MouseLeft}
	_, _ = m.Update(tea.MouseClickMsg{X: click.X, Y: click.Y, Button: tea.MouseRight})
	_, _ = m.Update(tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft})
	if s.picker.selected != 0 {
		t.Fatal("a right click or one outside the grid selected an icon")
	}
	_, _ = m.Update(click)
	if s.picker == nil || s.picker.selected != s.picker.cols+1 {
		t.Fatal("click did not select the icon under it")
	}
	want := s.picker.icons[s.picker.selected].ID
	_, _ = m.Update(click)
	if s.picker != nil || s.iconField.id() != want {
		t.Fatalf("second click chose %q, want %d", s.iconID, want)
	}
}

func TestIconPickerFollowsThemeAndTerminal(t *testing.T) {
	t.Cleanup(func() { style.SetTheme("Hotline") })
	m := newTestModel(t)
	s := openSettings(t, m, 414)
	s.openPicker()
	// Half blocks need far bigger tiles to show an icon.
	if s.picker.tile != image.Pt(16, 8) {
		t.Fatalf("half-block tile is %v", s.picker.tile)
	}
	_, _ = m.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	if s.picker.tile != image.Pt(previewCols, previewRows) {
		t.Fatalf("picture tile is %v", s.picker.tile)
	}
	_ = m.applyTheme("Platinum")
	if s.picker.help.Styles.ShortKey.GetForeground() != style.HelpStyles.ShortKey.GetForeground() {
		t.Fatal("picker kept the old theme")
	}
}

func TestQuickMenuSettingsChangeUsOnTheServer(t *testing.T) {
	m, session, conn := newPrivateChatTestModel(t)
	recordPreferenceWrites(m)
	m.prefs.Username, m.prefs.IconID = "me", 128
	want := []byte{0x08, 0x4d} // 2125

	// save opens Settings from the server screen, saves a name and icon, and
	// returns what the server was told.
	seen := 0
	save := func(name, icon string) []hotline.Transaction {
		t.Helper()
		_, _ = m.Update(ctrlKey('k'))
		_, cmd := m.Update(keyPress("s"))
		_, _ = m.Update(cmd())
		if m.CurrentScreen() != ScreenSettings {
			t.Fatalf("quick menu led to %v", m.CurrentScreen())
		}
		m.settingsScreen.username, m.settingsScreen.iconID = name, icon
		_, cmd = m.Update(m.settingsScreen.handleSubmit()())
		_, cmd = m.Update(cmd().(preferencesSavedMsg))
		runSends(t, m, session, cmd)
		if m.CurrentScreen() != ScreenServerUI {
			t.Fatalf("saving led to %v, not back to the server", m.CurrentScreen())
		}
		all := sentOfType(t, conn, hotline.TranSetClientUserInfo)
		sent := all[seen:]
		seen = len(all)
		return sent
	}
	check := func(sent []hotline.Transaction, name string) {
		t.Helper()
		if len(sent) != 1 {
			t.Fatalf("sent %d user info updates, want 1", len(sent))
		}
		if got := string(sent[0].Field(hotline.FieldUserName).Data); got != name || session.loginName != name {
			t.Fatalf("server told name %q, session keeps %q, want %q", got, session.loginName, name)
		}
		if got := sent[0].Field(hotline.FieldUserIconID).Data; !bytes.Equal(got, want) || !bytes.Equal(session.loginIcon, want) {
			t.Fatalf("server told icon % x, session keeps % x", got, session.loginIcon)
		}
	}

	if sent := save("me", "128"); len(sent) != 0 {
		t.Fatalf("saving without a change sent %#v", sent)
	}
	check(save("me", "2125"), "me")
	check(save("Halcyon", "2125"), "Halcyon")
	if !m.isOwnSpeaker(session, "Halcyon") {
		t.Fatal("our chat under the new name is not taken as ours")
	}
	if sent := save(" ", "2125"); len(sent) != 0 || session.loginName != "Halcyon" {
		t.Fatalf("a blank name was sent: %#v", sent)
	}
}
