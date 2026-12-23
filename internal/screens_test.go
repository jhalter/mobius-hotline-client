package internal

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
)

func TestEncodeNewsPathRoundTrip(t *testing.T) {
	tests := [][]string{
		nil,
		{"General"},
		{"Top Level", "Nested Category"},
	}

	for _, path := range tests {
		field := hotline.NewField(hotline.FieldNewsPath, encodeNewsPath(path))
		got, err := field.DecodeNewsPath()
		if err != nil {
			t.Fatalf("DecodeNewsPath(%q) error = %v", path, err)
		}
		if !reflect.DeepEqual(got, path) && !(len(got) == 0 && len(path) == 0) {
			t.Fatalf("news path round trip = %q, want %q", got, path)
		}
	}
}

func TestFormatBytes(t *testing.T) {
	tests := []struct {
		bytes int64
		want  string
	}{
		{bytes: 0, want: "0 B"},
		{bytes: 1023, want: "1023 B"},
		{bytes: 1024, want: "1.0 KB"},
		{bytes: 1536, want: "1.5 KB"},
		{bytes: 1024 * 1024, want: "1.0 MB"},
	}

	for _, tt := range tests {
		if got := formatBytes(tt.bytes); got != tt.want {
			t.Errorf("formatBytes(%d) = %q, want %q", tt.bytes, got, tt.want)
		}
	}
}

func TestFormatDuration(t *testing.T) {
	tests := []struct {
		duration time.Duration
		want     string
	}{
		{duration: 59*time.Second + 400*time.Millisecond, want: "0:59"},
		{duration: 59*time.Second + 600*time.Millisecond, want: "1:00"},
		{duration: 2*time.Minute + 3*time.Second, want: "2:03"},
		{duration: time.Hour + 2*time.Minute + 3*time.Second, want: "1:02:03"},
	}

	for _, tt := range tests {
		if got := formatDuration(tt.duration); got != tt.want {
			t.Errorf("formatDuration(%v) = %q, want %q", tt.duration, got, tt.want)
		}
	}
}

func TestListScreensSizeTheirListOutsideView(t *testing.T) {
	m := newTestModel(t)
	m.width, m.height = 90, 30
	bookmarks := NewBookmarkScreen([]Bookmark{{Name: "One", Addr: "one:5500"}}, m)
	files := NewFilesScreen(m)
	news := NewNewsScreen(m)

	// Bookmarks fit their list to the bookmarks, as a screen of the same
	// size with the same bookmarks shows.
	bookmarkListSize := func(width, height int) (int, int) {
		fitted := NewBookmarkScreen([]Bookmark{{Name: "One", Addr: "one:5500"}}, m)
		fitted.SetSize(width, height)
		return fitted.list.Width(), fitted.list.Height()
	}

	type listScreen struct {
		name   string
		screen ScreenModel
		list   *list.Model
		height int // the screen's height in the 30-row window
		size   func(width, height int) (int, int)
	}
	// Server screens such as files and news sit below the tab bar.
	for _, tc := range []listScreen{
		{"bookmarks", bookmarks, &bookmarks.list, 30, bookmarkListSize},
		{"files", files, &files.list, 29, tableListSize},
		{"news", news, &news.list, 29, tableListSize},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantWidth, wantHeight := tc.size(90, tc.height)
			if tc.list.Width() != wantWidth || tc.list.Height() != wantHeight {
				t.Fatalf("new list size = %dx%d, want %dx%d", tc.list.Width(), tc.list.Height(), wantWidth, wantHeight)
			}

			_, _ = tc.screen.Update(tea.WindowSizeMsg{Width: 120, Height: 50})
			wantWidth, wantHeight = tc.size(120, 50)
			if tc.list.Width() != wantWidth || tc.list.Height() != wantHeight {
				t.Fatalf("resized list size = %dx%d, want %dx%d", tc.list.Width(), tc.list.Height(), wantWidth, wantHeight)
			}

			// Rendering must leave the list alone.
			_ = tc.screen.View()
			if tc.list.Width() != wantWidth || tc.list.Height() != wantHeight {
				t.Fatalf("View changed the list size to %dx%d", tc.list.Width(), tc.list.Height())
			}
		})
	}
}

func TestBookmarkPanelFitsItsBookmarks(t *testing.T) {
	m := newTestModel(t)
	m.width, m.height = 120, 40
	few := []Bookmark{
		{Name: "Local Mobius", Addr: "127.0.0.1:5800", Login: "admin", TLS: true},
		{Name: "The Mobius Strip", Addr: "mobius.example:5600"},
	}
	screen := NewBookmarkScreen(few, m)
	maxWidth, maxHeight := subscreenListSize(m.width, m.height)
	if w := screen.list.Width(); w >= maxWidth {
		t.Fatalf("list width = %d, want less than the window allows (%d)", w, maxWidth)
	}
	if h := screen.list.Height(); h >= maxHeight-1 || screen.list.Paginator.TotalPages != 1 {
		t.Fatalf("list height = %d with %d pages, want every bookmark on one short page", h, screen.list.Paginator.TotalPages)
	}
	view := ansi.Strip(screen.View().Content)
	// The help line is shown whole, up to the key for the rest of it.
	for _, want := range []string{"Name", "Address", "Login", "Local Mobius 🔒", "127.0.0.1:5800", "admin", "guest", "? more"} {
		if !strings.Contains(view, want) {
			t.Fatalf("bookmark panel lacks %q:\n%s", want, view)
		}
	}

	// Showing all the help keeps every bookmark on the page.
	_, _ = screen.Update(keyPress("?"))
	if !screen.list.Help.ShowAll || screen.list.Paginator.TotalPages != 1 {
		t.Fatalf("full help: shown %v, pages %d", screen.list.Help.ShowAll, screen.list.Paginator.TotalPages)
	}

	// More bookmarks than the window holds page within it.
	many := make([]Bookmark, 100)
	for i := range many {
		many[i] = Bookmark{Name: fmt.Sprintf("Server %d", i), Addr: "example:5500"}
	}
	screen = NewBookmarkScreen(many, m)
	if h := screen.list.Height(); h != maxHeight-1 || screen.list.Paginator.TotalPages < 2 {
		t.Fatalf("long list height = %d with %d pages, want %d and paging", h, screen.list.Paginator.TotalPages, maxHeight-1)
	}
}

// Lists show help for their own keys, such as the one that filters, beside
// that of the screen they're on, which must not repeat any.
func TestListHelpNamesEachKeyOnce(t *testing.T) {
	m := newTestModel(t)
	m.width, m.height = 100, 30
	bookmarks := []Bookmark{{Name: "One", Addr: "one:5500"}}
	users := []hotline.User{{ID: 1, Name: "alice"}}
	files := NewFilesScreen(m)
	files.SetFiles([]hotline.FileNameWithInfo{{Name: []byte("notes")}})
	for name, l := range map[string]list.Model{
		"tracker":     NewTrackerScreen([]hotline.ServerRecord{{Name: "One"}}, m).list,
		"bookmarks":   NewBookmarkScreen(bookmarks, m).list,
		"files":       files.list,
		"news":        NewNewsScreen(m).list,
		"chat invite": NewChatInviteScreen(0, "chat", users, m).list,
	} {
		keys := map[string][]key.Binding{"short": l.ShortHelp(), "full": slices.Concat(l.FullHelp()...)}
		for length, bindings := range keys {
			seen := make(map[string]bool)
			for _, binding := range bindings {
				help := binding.Help()
				if !binding.Enabled() || help.Key == "" {
					continue
				}
				if seen[help.Key] {
					t.Errorf("%s: %s help shows %q (%s) more than once", name, length, help.Key, help.Desc)
				}
				seen[help.Key] = true
			}
		}
	}
}
