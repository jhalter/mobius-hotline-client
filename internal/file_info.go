package internal

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// fileInfoLabelCols is the width of the label column of a file's details.
const fileInfoLabelCols = 10

// kind is what the file is, for its icon. It is the same as in the files
// table.
func (f fileInfoMsg) kind() fileKind {
	if f.fileType == "fldr" {
		return kindOfFolder(f.fileName)
	}
	return kindOfFile(f.fileType, f.fileName)
}

// details are the labels and values to show about the file. What the server
// left out, or has nothing to say about, is not among them.
func (f fileInfoMsg) details() [][2]string {
	var rows [][2]string
	add := func(label, value string) {
		value = strings.TrimSpace(value)
		if value != "" && !strings.EqualFold(value, "n/a") {
			rows = append(rows, [2]string{label, value})
		}
	}
	date := func(t hotline.FileTime) string {
		if t == (hotline.FileTime{}) {
			return ""
		}
		return t.Time().Format("Jan 2, 2006 3:04 PM")
	}

	if f.hasFileSize {
		add("Size", fmt.Sprintf("%s (%d bytes)", formatBytes(int64(f.fileSize)), f.fileSize))
	}
	// The kind is under the name already.
	if !strings.EqualFold(strings.TrimSpace(f.fileTypeString), f.kind().name) {
		add("Type", f.fileTypeString)
	}
	add("Creator", f.fileCreatorString)
	add("Created", date(f.createDate))
	add("Modified", date(f.modifyDate))
	return rows
}

// card lays out the file's information in at most width columns: its icon
// beside its name and kind, then its details and comment. With pictures, it
// has marks where the icon goes; see placeIconPreview.
func (f fileInfoMsg) card(width int, pictures bool) string {
	theme := style.CurrentTheme
	muted := lipgloss.NewStyle().Foreground(theme.TextMuted)
	text := lipgloss.NewStyle().Foreground(theme.TextColor)
	// Text is wrapped before it is laid out, so that a long name or value
	// stays in its own column.
	wrap := func(s lipgloss.Style, value string, width int) string {
		return s.Render(ansi.Wrap(value, max(width, 1), ""))
	}

	kind := f.kind()
	icon := kind.emoji
	if pictures {
		icon = iconPreviewMarkRows()
	}
	icon += " "
	heading := lipgloss.JoinVertical(lipgloss.Left,
		wrap(lipgloss.NewStyle().Foreground(theme.Highlight).Bold(true), f.fileName, width-lipgloss.Width(icon)-1),
		muted.Render(kind.name),
	)
	parts := []string{lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().PaddingRight(1).Render(icon), heading)}

	if rows := f.details(); len(rows) > 0 {
		parts = append(parts, "")
		for _, row := range rows {
			parts = append(parts, lipgloss.JoinHorizontal(lipgloss.Top,
				muted.Width(fileInfoLabelCols).Render(row[0]),
				wrap(text, row[1], width-fileInfoLabelCols),
			))
		}
	}
	if strings.TrimSpace(f.comment) != "" {
		parts = append(parts, "", muted.Render("Comment"), wrap(text, f.comment, width))
	}
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}
