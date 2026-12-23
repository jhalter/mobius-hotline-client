package internal

import (
	"fmt"
	"io"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	"charm.land/lipgloss/v2"
	"github.com/jhalter/hotline"
)

// Files screen
type fileItem struct {
	name     string // the server's bytes for the name, sent back in requests
	label    string // the name decoded for display; empty means name
	isFolder bool
	size     uint32 // size in bytes, or a folder's item count
	fileType hotline.FourCC
	creator  hotline.FourCC
}

func (i fileItem) FilterValue() string { return i.displayName() }

// kind is what the item is, for the icon beside its name.
func (i fileItem) kind() fileKind {
	if i.isFolder {
		return kindOfFolder(i.displayName())
	}
	return kindOfFile(i.fileType, i.displayName())
}

// displayName is the name as it should be shown.
func (i fileItem) displayName() string {
	if i.label != "" {
		return i.label
	}
	return i.name
}

// sizeLabel is the size column: a file's size, or how many items a folder
// holds, which is what Hotline servers send as a folder's size.
func (i fileItem) sizeLabel() string {
	if !i.isFolder {
		return formatBytes(int64(i.size))
	}
	if i.size == 1 {
		return "1 item"
	}
	return fmt.Sprintf("%d items", i.size)
}

// Cells renders the item as a row of the files table: its name, after an
// emoji for its kind, and its size. Folder names are bold.
func (i fileItem) Cells() []string {
	name := i.displayName()
	if i.isFolder {
		name = lipgloss.NewStyle().Bold(true).Render(name)
	}
	return []string{i.kind().emoji + " " + name, i.sizeLabel()}
}

// fileIconMark fills the cells the files table keeps for an item's icon. The
// list decides which rows are on screen and where, so the files screen finds
// the marks in the rendered table to know where the icons go, and blanks
// them; see placeFileIcons. It is a private-use character.
const fileIconMark = "\U000F1C02"

// picturedFileItem is a fileItem as a row of the files table on terminals
// that draw pictures: marks for its icon take the place of the emoji.
type picturedFileItem struct{ fileItem }

func (i picturedFileItem) Cells() []string {
	cells := i.fileItem.Cells()
	marks := strings.Repeat(fileIconMark, iconCols)
	cells[0] = marks + strings.TrimPrefix(cells[0], i.kind().emoji)
	return cells
}

// fileDelegate draws the files table, with room for pictures of the items'
// icons when the terminal can draw them.
type fileDelegate struct {
	columnDelegate
	pictures func() bool // whether the terminal draws pictures
}

func (d fileDelegate) Render(w io.Writer, m list.Model, index int, item list.Item) {
	if file, ok := item.(fileItem); ok && d.pictures() {
		item = picturedFileItem{file}
	}
	d.columnDelegate.Render(w, m, index, item)
}

// fileColumns are the columns of the files table.
var fileColumns = []listColumn{
	{Title: "Name"},
	{Title: "Size", Width: 10, Align: lipgloss.Right},
}

// newFileDelegate creates the delegate that draws the files table. inFolder
// adds the key that goes up a folder, which does nothing at the top.
func newFileDelegate(inFolder bool) columnDelegate {
	bindings := []key.Binding{
		key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "open/download"),
		),
	}
	if inFolder {
		bindings = append(bindings, key.NewBinding(
			key.WithKeys("backspace"),
			key.WithHelp("backspace", "up a folder"),
		))
	}
	bindings = append(bindings,
		key.NewBinding(
			key.WithKeys("ctrl+d"),
			key.WithHelp("ctrl+d", "download file/folder"),
		),
		key.NewBinding(
			key.WithKeys("space"),
			key.WithHelp("space", "quickview"),
		),
		key.NewBinding(
			key.WithKeys("tab"),
			key.WithHelp("tab", "file info"),
		),
		key.NewBinding(
			key.WithKeys("ctrl+u"),
			key.WithHelp("ctrl+u", "upload"),
		),
		key.NewBinding(
			key.WithKeys("ctrl+t"),
			key.WithHelp("ctrl+t", "transfers"),
		),
	)
	return newColumnDelegate(fileColumns, bindings...)
}
