package internal

import (
	"fmt"
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
	"github.com/jhalter/mobius-hotline-client/internal/usericon"
)

// The original client's own table, from its HotlineFileTypeToIcon.
func TestFileIconsMatchTheOriginalClient(t *testing.T) {
	for id, codes := range map[int][]hotline.FourCC{
		400: {"????", "", "PDF "},
		402: {"HTft"},
		403: {"SITD", "SIT!", "SIT5"},
		404: {"TEXT"},
		405: {"ttro"},
		406: {"PICT", "JPEG", "GIFf", "8BPS", "BMP "},
		407: {"DEXE", "APPL"},
		408: {"HTbm", "HTtb", "HTss"},
		409: {"Seg1", "Seg2", "Seg3", "SegN"},
		422: {"alis"},
		423: {"dImg", "rohd"},
		424: {"Mp3 ", "MP3 ", "mp3!", "SwaT", "RAE ", "AIFF", "WAVE", "MiDi"},
		425: {"MooV", "MPEG", "AVI ", "VfW "},
		426: {"ZIP "},
		427: {"SWFL"},
	} {
		for _, code := range codes {
			if got := kindOfFile(code, "name").iconID; got != id {
				t.Errorf("icon for type %q = %d, want %d", code, got, id)
			}
		}
	}
	for name, id := range map[string]int{"Games": 401, "Uploads": 421, "My Drop Box": 421} {
		if got := (fileItem{name: name, isFolder: true}).kind().iconID; got != id {
			t.Errorf("icon for folder %q = %d, want %d", name, got, id)
		}
	}
	// A server that calls everything text is overruled by the extension.
	if got := kindOfFile("TEXT", "Song.MP3"); got != soundKind {
		t.Errorf("kind of an MP3 sent as text = %v", got)
	}
}

func TestFileKindIconsFitTheTable(t *testing.T) {
	kinds := []fileKind{documentKind, folderKind, dropBoxKind}
	for _, kind := range typeCodeKinds {
		kinds = append(kinds, kind)
	}
	for _, kind := range extensionKinds {
		kinds = append(kinds, kind)
	}
	for _, kind := range kinds {
		icon, ok := usericon.Lookup(kind.iconID)
		if !ok || icon.Wide() {
			t.Errorf("icon %d: in the set %v, wide %v", kind.iconID, ok, ok && icon.Wide())
		}
		// All the emoji take the same room, so names line up.
		if w := ansi.StringWidth(kind.emoji); w != 2 {
			t.Errorf("emoji %q is %d columns, want 2", kind.emoji, w)
		}
	}
}

func newFilesTestModel(t *testing.T, files ...hotline.FileNameWithInfo) (*Model, *FilesScreen) {
	t.Helper()
	m, session := newServerUITestModel(t)
	session.serverScreen.SetUserList(nil) // leaves only the files' icons
	session.filesScreen = NewFilesScreen(m)
	session.filesScreen.SetFiles(files)
	m.PushScreen(ScreenFiles)
	return m, session.filesScreen
}

func namedFile(name string, code hotline.FourCC) hotline.FileNameWithInfo {
	f := hotline.FileNameWithInfo{Name: []byte(name)}
	f.Type = code
	return f
}

// checkFileIcons checks that the icons on screen are those of the named
// files, each on its file's row with a space before the name.
func checkFileIcons(t *testing.T, m *Model, want ...string) {
	t.Helper()
	view := m.View()
	icons := iconsIn(view.Images)
	layout := m.activeSession().filesScreen.rows()
	if len(icons) != len(want) {
		t.Fatalf("%d icons, want %d", len(icons), len(want))
	}
	lines := rows(m)
	for i, img := range icons {
		name, id, _ := strings.Cut(want[i], "=")
		row := []rune(lines[img.Y])
		if got := string(row[img.X : img.X+layout.iconCols+1+len([]rune(name))]); got != strings.Repeat(" ", layout.iconCols+1)+name {
			t.Errorf("icon %d at (%d, %d) is over %q, want blanks before %q", i, img.X, img.Y, got, name)
		}
		if got := fmt.Sprint(iconSpecOf(img).id); got != id || img.Width != layout.iconCols || img.Height != layout.height {
			t.Errorf("icon %d is %s, %d×%d; want %s, %d×%d", i, got, img.Width, img.Height, id, layout.iconCols, layout.height)
		}
	}
	if strings.Contains(view.Content, fileIconMark) {
		t.Error("placeholder left in the view")
	}
}

func TestFilesShowIcons(t *testing.T) {
	m, screen := newFilesTestModel(t, folderItem("Games"), folderItem("Uploads"), namedFile("notes", "TEXT"), namedFile("song.mp3", "TEXT"))
	want := []string{"Games=401", "Uploads=421", "notes=404", "song.mp3=424"}
	checkFileIcons(t, m, want...)
	if view := strings.Join(rows(m), "\n"); strings.ContainsAny(view, "📁📝🎵") {
		t.Fatalf("emoji shown along with icons:\n%s", view)
	}

	// The selected row keeps its icon, and the list still has its icons
	// after it is given a new delegate.
	screen.list.Select(2)
	checkFileIcons(t, m, want...)
	screen.SetFilePath([]string{"Games"})
	checkFileIcons(t, m, want...)
	screen.restyle()
	checkFileIcons(t, m, want...)

	// Filtering adds rows above the list and leaves some files out.
	for _, r := range "/so" {
		_, cmd := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		for _, msg := range runCommands(t, cmd) {
			_, _ = m.Update(msg)
		}
	}
	checkFileIcons(t, m, "song.mp3=424")
}

// Files get tall rows, with bigger icons and their kind under the name, where
// there is room for them, and one row each otherwise.
func TestFileRowsFitTheScreen(t *testing.T) {
	m, screen := newFilesTestModel(t, folderItem("Games"), namedFile("notes", "TEXT"))
	want := []string{"Games=401", "notes=404"}
	check := func(when string, layout fileRows) {
		t.Helper()
		if got := screen.rows(); got != layout {
			t.Fatalf("%s: rows are %+v, want %+v", when, got, layout)
		}
		checkFileIcons(t, m, want...)
		icons, lines := iconsIn(m.View().Images), rows(m)
		if gap := icons[1].Y - icons[0].Y; gap != layout.height+layout.spacing {
			t.Fatalf("%s: files are %d rows apart", when, gap)
		}
		below := lines[icons[0].Y+1]
		if shown := strings.Contains(below, " Folder "); shown != (layout == tallFileRows) {
			t.Fatalf("%s: under the folder's name is %q", when, below)
		}
	}
	_, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	check("large window", tallFileRows)
	if size := iconsIn(m.View().Images)[0].Image.Bounds().Size(); size != image.Pt(50, 40) {
		t.Fatalf("tall icon is %v", size)
	}
	_, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	check("small window", compactFileRows)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	check("large window again", tallFileRows)

	_, _ = m.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolHalfBlocks, CellWidth: 10, CellHeight: 20})
	if screen.rows() != compactFileRows || screen.list.Paginator.PerPage < 20 {
		t.Fatalf("without pictures: rows %+v, %d on a page", screen.rows(), screen.list.Paginator.PerPage)
	}
}

func TestFileIconsFollowThePage(t *testing.T) {
	var files []hotline.FileNameWithInfo
	for i := range 40 {
		code := hotline.FourCC("TEXT")
		if i%2 == 1 {
			code = "APPL"
		}
		files = append(files, namedFile(fmt.Sprintf("file %02d", i), code))
	}
	m, screen := newFilesTestModel(t, files...)
	for page := range 2 {
		screen.list.Select(page * screen.list.Paginator.PerPage)
		start, end := screen.list.Paginator.GetSliceBounds(len(files))
		if start != page*screen.list.Paginator.PerPage {
			t.Fatalf("page %d starts at %d", page, start)
		}
		var want []string
		for i := start; i < end; i++ {
			want = append(want, fmt.Sprintf("file %02d=%d", i, map[int]int{0: 404, 1: 407}[i%2]))
		}
		checkFileIcons(t, m, want...)
	}
}

func TestFileNamesCannotMoveIcons(t *testing.T) {
	m, screen := newFilesTestModel(t, folderItem("Games"), namedFile("notes", "TEXT"))
	marks := strings.Repeat(fileIconMark, screen.rows().iconCols)
	screen.SetFilePath([]string{marks})
	icons := iconsIn(m.View().Images)
	if len(icons) != 2 || iconSpecOf(icons[0]).id != 401 || !strings.Contains(rows(m)[icons[0].Y], "Games") {
		t.Fatalf("icons with a folder named after the placeholder: %+v", icons)
	}
}

func TestFilesWithoutPicturesShowEmoji(t *testing.T) {
	m, _ := newFilesTestModel(t, folderItem("Games"), namedFile("notes", "TEXT"))
	check := func(when string) {
		t.Helper()
		view := strings.Join(rows(m), "\n")
		if len(iconsIn(m.View().Images)) != 0 || !strings.Contains(view, "📁 Games") || !strings.Contains(view, "📝 notes") || strings.Contains(view, fileIconMark) {
			t.Fatalf("%s: want emoji and no pictures:\n%s", when, view)
		}
	}
	_, _ = m.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolHalfBlocks, CellWidth: 10, CellHeight: 20})
	check("half blocks")
	m.imageCellsKnown = false
	check("before the terminal answers")
	// An open files screen changes over when the terminal answers.
	_, _ = m.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	checkFileIcons(t, m, "Games=401", "notes=404")
}

func TestFileIconsDimBeneathDialogs(t *testing.T) {
	m, _ := newFilesTestModel(t, folderItem("Games"))
	_, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m.quickMenuScreen = NewQuickMenuScreen(m)
	m.PushScreen(ScreenQuickMenu)
	icons := iconsIn(m.View().Images)
	if len(icons) != 1 || iconSpecOf(icons[0]).opacity != backdropIconOpacity {
		t.Fatalf("icons beneath a dialog: %+v", icons)
	}
}
