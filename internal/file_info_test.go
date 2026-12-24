package internal

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
)

func longNamedFile() fileInfoMsg {
	date := hotline.NewFileTime(time.Date(2024, time.July, 26, 0, 18, 0, 0, time.Local))
	return fileInfoMsg{
		fileName:          "Apple ''Rhapsody'' (Titan1T7 Developer Release 2) for PowerPC.7z",
		fileType:          "TEXT",
		fileTypeString:    "Text File",
		fileCreatorString: "TTXT",
		createDate:        date,
		modifyDate:        date,
		fileSize:          33603584,
		hasFileSize:       true,
	}
}

func TestFileInfoShowsTheFilesIcon(t *testing.T) {
	m := newTestModel(t)
	_, _ = m.handleFileInfoMsg(fileInfoMsg{
		fileName: "Reading", fileType: "fldr", fileTypeString: "Folder", fileCreatorString: "n/a",
	})

	// Without pictures, the kind's emoji stands in.
	view := m.modalScreen.View()
	text := ansi.Strip(view.Content)
	if len(view.Images) != 0 || !strings.Contains(text, folderKind.emoji+"  Reading") {
		t.Fatalf("want the folder emoji and no pictures, got %d pictures:\n%s", len(view.Images), text)
	}
	if strings.Count(text, "Folder") != 1 || strings.Contains(text, "Creator") || strings.Contains(text, "Created") {
		t.Errorf("shows a repeated kind, or details the server did not give:\n%s", text)
	}

	// The dialog takes the picture on as soon as the terminal can draw it.
	_, _ = m.Update(tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	view = m.modalScreen.View()
	if len(view.Images) != 1 {
		t.Fatalf("%d pictures, want the folder's icon", len(view.Images))
	}
	img := view.Images[0]
	if picture, ok := img.Image.(*iconPicture); !ok || picture.spec.id != folderKind.iconID {
		t.Errorf("picture = %#v, want the folder's icon", img.Image)
	}
	lines := strings.Split(ansi.Strip(view.Content), "\n")
	if line := lines[img.Y]; !strings.Contains(line, "Reading") || strings.TrimSpace(ansi.Cut(line, img.X, img.X+img.Width)) != "" {
		t.Errorf("the icon is not on blank cells beside the name: %q", line)
	}
	for _, mark := range iconPreviewMarks {
		if strings.Contains(view.Content, mark) {
			t.Error("icon marks were left in the dialog")
		}
	}
}

func TestFileInfoKeepsLongNamesInTheirColumn(t *testing.T) {
	for _, width := range []int{100, 60, 40, 30} {
		m := newTestModel(t)
		m.width = width
		m.imageCells = tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20}
		m.imageCellsKnown = true
		_, _ = m.handleFileInfoMsg(longNamedFile())

		view := m.modalScreen.View()
		if got := lipgloss.Width(view.Content); got > width {
			t.Errorf("width %d: the dialog is %d columns wide", width, got)
		}
		lines := strings.Split(ansi.Strip(view.Content), "\n")
		img := view.Images[0]
		var name []string
		nameX := img.X + img.Width + 2
		for _, line := range lines[img.Y:] {
			if gutter := ansi.Cut(line, img.X, nameX); strings.TrimSpace(gutter) != "" {
				t.Fatalf("width %d: name runs under the icon: %q", width, line)
			}
			part := strings.TrimSpace(strings.Trim(ansi.Cut(line, nameX, width), " │"))
			if part == zipKind.name {
				break
			}
			name = append(name, part)
		}
		if got := strings.Join(name, " "); got != longNamedFile().fileName {
			t.Errorf("width %d: name = %q", width, got)
		}
	}
}

func TestFileInfoIconScrollsWithTheText(t *testing.T) {
	m := newTestModel(t)
	m.height = 14
	m.imageCells = tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20}
	m.imageCellsKnown = true
	file := longNamedFile()
	file.comment = strings.Repeat("comment\n", 20)
	_, _ = m.handleFileInfoMsg(file)

	_, _ = m.modalScreen.Update(specialKey(tea.KeyDown))
	images := m.modalScreen.View().Images
	if len(images) != 1 || images[0].Clip == nil || images[0].Clip.Dy() != previewRows-1 {
		t.Fatalf("scrolled a line, pictures = %#v, want the icon's last row", images)
	}
	_, _ = m.modalScreen.Update(specialKey(tea.KeyEnd))
	if images := m.modalScreen.View().Images; len(images) != 0 {
		t.Fatalf("the icon shows after it scrolled away: %#v", images)
	}
}
