package internal

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// A tracker can list a server whose description has a line break in it, such
// as "Your Archiving Resource\r'With a particular focus on Macintosh users'".
func TestColumnDelegateRowStaysOnOneLine(t *testing.T) {
	d := newColumnDelegate([]listColumn{{Title: "Server", Width: 10}, {Title: "Description"}})
	plain := func(int) lipgloss.Style { return lipgloss.NewStyle() }

	for _, breakText := range []string{"\r", "\n", "\r\n", "\t"} {
		row := d.row([]string{"Name", "first" + breakText + "second"}, []int{10, 30}, plain)

		if strings.ContainsAny(row, "\r\n\t") {
			t.Errorf("row for %q holds a line break or tab: %q", breakText, row)
		}
		if got := ansi.StringWidth(row); got != 41 {
			t.Errorf("row for %q is %d columns wide, want 41: %q", breakText, got, row)
		}
		for _, word := range []string{"first", "second"} {
			if !strings.Contains(row, word) {
				t.Errorf("row for %q lost %q: %q", breakText, word, row)
			}
		}
	}
}

func TestColumnDelegateRowKeepsCellStyling(t *testing.T) {
	d := newColumnDelegate([]listColumn{{Title: "Users", Width: 10}})
	styled := lipgloss.NewStyle().Bold(true).Render("●") + " 2"

	row := d.row([]string{styled}, []int{10}, func(int) lipgloss.Style { return lipgloss.NewStyle() })

	if !strings.Contains(row, styled) {
		t.Errorf("row dropped the cell's styling: %q", row)
	}
}
