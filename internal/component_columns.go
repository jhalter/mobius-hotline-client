package internal

import (
	"fmt"
	"io"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// listColumn describes one column of a columnDelegate. A Width of 0 makes the
// column take the space the others leave.
type listColumn struct {
	Title string
	Width int
	Align lipgloss.Position
}

// columnItem is a list item that renders as a row of cells.
type columnItem interface {
	list.Item
	Cells() []string
}

// columnDelegate renders bubbles/list items as single-line table rows, so a
// list keeps its filtering, paging and help while reading like a table.
type columnDelegate struct {
	columns  []listColumn
	bindings []key.Binding
}

func newColumnDelegate(columns []listColumn, bindings ...key.Binding) columnDelegate {
	return columnDelegate{columns: columns, bindings: bindings}
}

func (d columnDelegate) Height() int                             { return 1 }
func (d columnDelegate) Spacing() int                            { return 0 }
func (d columnDelegate) Update(_ tea.Msg, _ *list.Model) tea.Cmd { return nil }

func (d columnDelegate) ShortHelp() []key.Binding { return d.bindings }

func (d columnDelegate) FullHelp() [][]key.Binding { return [][]key.Binding{d.bindings} }

// columnGutter is the columns at the start of a row that the cursor goes in.
const columnGutter = 2

// widths resolves column widths for a row of the given total width, less its
// cursor gutter.
func (d columnDelegate) widths(total int) []int {
	widths := make([]int, len(d.columns))
	fixed, flex := columnGutter, -1
	for i, column := range d.columns {
		if column.Width == 0 && flex < 0 {
			flex = i
			continue
		}
		widths[i] = column.Width
		fixed += column.Width + 1
	}
	if flex >= 0 {
		widths[flex] = max(total-fixed-1, 8)
	}
	return widths
}

func (d columnDelegate) row(cells []string, widths []int, styles func(col int) lipgloss.Style) string {
	parts := make([]string, len(d.columns))
	for i, column := range d.columns {
		cell := ""
		if i < len(cells) {
			// A line break in a cell would spill the row over the ones
			// around it, and a carriage return would print over its start.
			cell = joinLines(cells[i])
		}
		parts[i] = styles(i).
			Width(widths[i]).
			MaxWidth(widths[i]).
			Align(column.Align).
			Render(ansi.Truncate(cell, widths[i], "…"))
	}
	return strings.Join(parts, " ")
}

// Header renders the column titles for a list of the given width.
func (d columnDelegate) Header(width int) string {
	titles := make([]string, len(d.columns))
	for i, column := range d.columns {
		titles[i] = column.Title
	}
	header := style.TableHeaderStyle.UnsetPadding()
	return "  " + d.row(titles, d.widths(width), func(int) lipgloss.Style { return header })
}

func (d columnDelegate) Render(w io.Writer, m list.Model, index int, item list.Item) {
	row, ok := item.(columnItem)
	if !ok {
		return
	}
	widths := d.widths(m.Width())
	if index == m.Index() {
		selected := style.SelectedRowStyle
		cells := row.Cells()
		for i := range cells {
			cells[i] = ansi.Strip(cells[i])
		}
		line := "❯ " + d.row(cells, widths, func(int) lipgloss.Style { return lipgloss.NewStyle() })
		_, _ = fmt.Fprint(w, selected.Width(m.Width()).Render(line))
		return
	}
	muted := lipgloss.NewStyle().Foreground(style.CurrentTheme.TextMuted)
	_, _ = fmt.Fprint(w, "  "+d.row(row.Cells(), widths, func(col int) lipgloss.Style {
		if col == 0 {
			return lipgloss.NewStyle()
		}
		return muted
	}))
}
