package internal

import (
	"fmt"
	"path"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"
	"github.com/jhalter/go-hotline"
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

// fileTypeEmoji returns the emoji for a file, by its name's extension when
// that is one it knows, otherwise by its type code. Servers that keep files
// on a modern file system make up type codes from a short list of extensions
// and call everything else text, so the extension is the better guide.
func fileTypeEmoji(typeCode hotline.FourCC, name string) string {
	if emoji, ok := extensionEmoji[strings.ToLower(path.Ext(name))]; ok {
		return emoji
	}
	switch typeCode {
	case "JPEG", "GIFf", "PNGf", "TIFF", "BMPf", "PICT":
		return "🎨" // Image files (no variation selector: terminals disagree on its width)
	case "PDF ":
		return "📄" // PDF documents
	case "MooV", "MPEG":
		return "🎬" // Video files
	case "MP3 ", "MPG3", "Mp3 ", "AIFF", "AIFC", "WAVE", "sfil":
		return "🎵" // Sound files
	case "SIT!", "SITD", "SIT5", "ZIP ", "Gzip":
		return "📦" // Archive files
	case "TEXT":
		return "📝" // Text files
	case "HTft":
		return "⏳" // Incomplete file uploads
	case "rohd":
		return "💾" // Disk images
	default:
		return "📄" // Default document emoji
	}
}

// extensionEmoji maps file name extensions to the emoji fileTypeEmoji shows.
var extensionEmoji = map[string]string{
	".png": "🎨", ".jpg": "🎨", ".jpeg": "🎨", ".gif": "🎨", ".bmp": "🎨",
	".tif": "🎨", ".tiff": "🎨", ".pict": "🎨", ".pct": "🎨", ".webp": "🎨",
	".mp3": "🎵", ".aif": "🎵", ".aiff": "🎵", ".wav": "🎵", ".m4a": "🎵",
	".flac": "🎵", ".ogg": "🎵", ".mod": "🎵", ".mid": "🎵", ".snd": "🎵",
	".mov": "🎬", ".mp4": "🎬", ".m4v": "🎬", ".mpg": "🎬", ".mpeg": "🎬",
	".avi": "🎬", ".mkv": "🎬",
	".sit": "📦", ".sitx": "📦", ".zip": "📦", ".tgz": "📦", ".gz": "📦",
	".tar": "📦", ".hqx": "📦", ".bin": "📦", ".sea": "📦", ".cpt": "📦",
	".rar": "📦", ".7z": "📦",
	".img": "💾", ".dmg": "💾", ".iso": "💾", ".toast": "💾", ".dsk": "💾",
	".pdf": "📄",
	".txt": "📝", ".md": "📝", ".nfo": "📝", ".rtf": "📝",
	".incomplete": "⏳",
}

func (i fileItem) FilterValue() string { return i.displayName() }

// icon is the emoji that marks the item's kind.
func (i fileItem) icon() string {
	if i.isFolder {
		return "📁"
	}
	return fileTypeEmoji(i.fileType, i.displayName())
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
	return []string{i.icon() + " " + name, i.sizeLabel()}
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
	)
	return newColumnDelegate(fileColumns, bindings...)
}
