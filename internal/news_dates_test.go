package internal

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/go-hotline"
)

// TestNewsDatesUseTheNewsFormat pins that article dates are read in the
// threaded news format, seconds since the start of the year, which servers
// such as Mobius send. Reading them as file dates, seconds since 1904, put
// every article in 1904.
func TestNewsDatesUseTheNewsFormat(t *testing.T) {
	posted := time.Date(2026, time.March, 4, 15, 6, 0, 0, time.Local)
	date := hotline.NewNewsTime(posted)

	item := newsArticleItem{title: "Hello", poster: "Alice", date: date}
	if got := item.Cells()[2]; got != "Mar 4, 2026 15:06" {
		t.Errorf("article list date = %q, want Mar 4, 2026 15:06", got)
	}

	m := newTestModel(t)
	screen := NewNewsArticleViewScreen(1, "Hello", "Alice", date, "Body", []string{"General"}, m)
	screen.SetSize(80, 20)
	if view := ansi.Strip(screen.View().Content); !strings.Contains(view, "Mar 4, 2026 at 3:06 PM") {
		t.Errorf("article view does not show the date:\n%s", view)
	}
}
