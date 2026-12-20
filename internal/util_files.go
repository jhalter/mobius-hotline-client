package internal

import (
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// Files screen
type fileItem struct {
	name     string // the server's bytes for the name, sent back in requests
	label    string // the name decoded for display; empty means name
	isFolder bool
	size     uint32 // size in bytes
	fileType [4]byte
	creator  [4]byte
}

// fileTypeEmoji returns the appropriate emoji for a file type code
func fileTypeEmoji(typeCode [4]byte) string {
	tc := string(typeCode[:])

	switch tc {
	case "JPEG", "GIFf", "PNGf", "TIFF", "BMPf":
		return "🎨" // Image files (no variation selector: terminals disagree on its width)
	case "PDF ":
		return "📄" // PDF documents
	case "MooV", "MPEG":
		return "🎬" // Video files
	case "SIT!", "ZIP ", "Gzip":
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

func (i fileItem) FilterValue() string { return i.displayName() }
func (i fileItem) Title() string {
	if i.isFolder {
		return "📁 " + i.displayName()
	}
	emoji := fileTypeEmoji(i.fileType)
	return emoji + " " + i.displayName()
}

// displayName is the name as it should be shown.
func (i fileItem) displayName() string {
	if i.label != "" {
		return i.label
	}
	return i.name
}
func (i fileItem) Description() string {
	if i.isFolder {
		return "Folder"
	}
	return formatBytes(int64(i.size))
}

// newFileDelegate creates a custom delegate for file list items
func newFileDelegate() list.DefaultDelegate {
	d := list.NewDefaultDelegate()
	d.Styles = style.ListItemStyles

	// Add custom help text for file-specific keys
	bindings := []key.Binding{
		key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "open/download"),
		),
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
	}

	d.ShortHelpFunc = func() []key.Binding {
		return bindings
	}

	d.FullHelpFunc = func() [][]key.Binding {
		return [][]key.Binding{bindings}
	}

	return d
}
