package internal

import (
	"path/filepath"
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

// pressBookmarkKey sends key to the bookmark screen, delivers any list
// messages its commands produce back to the screen, and returns the other
// messages for the model to handle.
func pressBookmarkKey(t *testing.T, screen *BookmarkScreen, key tea.KeyPressMsg) []tea.Msg {
	t.Helper()
	screen.list.StatusMessageLifetime = 0 // skip the status message timer
	_, cmd := screen.Update(key)
	var parentMsgs []tea.Msg
	pending := []tea.Cmd{cmd}
	for len(pending) > 0 {
		next := pending[0]
		pending = pending[1:]
		if next == nil {
			continue
		}
		switch msg := next().(type) {
		case tea.BatchMsg:
			pending = append(pending, msg...)
		case list.FilterMatchesMsg:
			_, _ = screen.Update(msg)
		case BookmarkDeleteRequestedMsg, BookmarkEditMsg:
			parentMsgs = append(parentMsgs, msg)
		}
	}
	return parentMsgs
}

func deleteSelectedBookmark(t *testing.T, m *Model) {
	t.Helper()
	msgs := pressBookmarkKey(t, m.bookmarkScreen, keyPress("x"))
	if len(msgs) != 1 {
		t.Fatalf("delete produced %d parent messages, want 1", len(msgs))
	}
	_, _ = m.handleBookmarkDeleteRequestedMsg(msgs[0])
	_ = m.handleModalButtonClickedMsg(modalButtonMessage(m, ModalTypeConfirm, "Delete", ""))
	finishPreferenceSaves(t, m)
}

func editSelectedBookmark(t *testing.T, screen *BookmarkScreen) BookmarkEditMsg {
	t.Helper()
	msgs := pressBookmarkKey(t, screen, keyPress("e"))
	if len(msgs) != 1 {
		t.Fatalf("edit produced %d parent messages, want 1", len(msgs))
	}
	return msgs[0].(BookmarkEditMsg)
}

func TestBookmarkEditAfterDeleteTargetsTheSameBookmark(t *testing.T) {
	m := newTestModel(t)
	m.cfgPath = filepath.Join(t.TempDir(), "prefs.yaml")
	a := Bookmark{Name: "Alpha", Addr: "alpha:5500"}
	b := Bookmark{Name: "Bravo", Addr: "bravo:5500"}
	c := Bookmark{Name: "Charlie", Addr: "charlie:5500"}
	m.prefs.Bookmarks = []Bookmark{a, b, c}
	m.bookmarkScreen = NewBookmarkScreen(m.prefs.Bookmarks, m)

	deleteSelectedBookmark(t, m)
	if len(m.prefs.Bookmarks) != 2 || m.prefs.Bookmarks[0] != b || m.prefs.Bookmarks[1] != c {
		t.Fatalf("bookmarks after deleting Alpha = %#v", m.prefs.Bookmarks)
	}

	// Edit Charlie, now the second row. Its index must point at Charlie in
	// the saved bookmarks, or saving the edit overwrites another bookmark.
	m.bookmarkScreen.list.Select(1)
	edit := editSelectedBookmark(t, m.bookmarkScreen)
	if edit.Bookmark != c || edit.Index != 1 {
		t.Fatalf("edit message = %#v, want Charlie at index 1", edit)
	}
	m.handleJoinServerBookmarkSavedMsg(JoinServerBookmarkSavedMsg{Index: edit.Index, Original: edit.Bookmark, Name: "Charlie 2", Addr: c.Addr})
	finishPreferenceSaves(t, m)
	if m.prefs.Bookmarks[0] != b || m.prefs.Bookmarks[1].Name != "Charlie 2" {
		t.Fatalf("bookmarks after editing Charlie = %#v", m.prefs.Bookmarks)
	}
}

func TestBookmarkDeleteWithFilterRemovesTheSelectedBookmark(t *testing.T) {
	m := newTestModel(t)
	m.cfgPath = filepath.Join(t.TempDir(), "prefs.yaml")
	a := Bookmark{Name: "Alpha", Addr: "alpha:5500"}
	b := Bookmark{Name: "Bravo", Addr: "bravo:5500"}
	c := Bookmark{Name: "Charlie", Addr: "charlie:5500"}
	m.prefs.Bookmarks = []Bookmark{a, b, c}
	m.bookmarkScreen = NewBookmarkScreen(m.prefs.Bookmarks, m)

	m.bookmarkScreen.list.SetFilterText("Charlie")
	if got := m.bookmarkScreen.list.SelectedItem().(bookmarkItem).bookmark; got != c {
		t.Fatalf("filtered selection = %#v, want Charlie", got)
	}

	deleteSelectedBookmark(t, m)
	if len(m.prefs.Bookmarks) != 2 || m.prefs.Bookmarks[0] != a || m.prefs.Bookmarks[1] != b {
		t.Fatalf("saved bookmarks after deleting Charlie = %#v", m.prefs.Bookmarks)
	}
	items := m.bookmarkScreen.list.Items()
	if len(items) != 2 || items[0].(bookmarkItem).bookmark != a || items[1].(bookmarkItem).bookmark != b {
		t.Fatalf("listed bookmarks after deleting Charlie = %#v", items)
	}
}

func TestBookmarkDeleteFallsBackToMatchingBookmark(t *testing.T) {
	m := newTestModel(t)
	m.cfgPath = filepath.Join(t.TempDir(), "prefs.yaml")
	a := Bookmark{Name: "Alpha", Addr: "alpha:5500"}
	b := Bookmark{Name: "Bravo", Addr: "bravo:5500"}
	m.prefs.Bookmarks = []Bookmark{a, b}

	// A stale index that no longer holds the bookmark falls back to a search.
	_, _ = m.handleBookmarkDeletedMsg(BookmarkDeletedMsg{Bookmark: b, Index: 0})
	finishPreferenceSaves(t, m)
	if len(m.prefs.Bookmarks) != 1 || m.prefs.Bookmarks[0] != a {
		t.Fatalf("bookmarks after deleting Bravo = %#v", m.prefs.Bookmarks)
	}

	// A bookmark that is gone leaves the saved bookmarks alone.
	_, _ = m.handleBookmarkDeletedMsg(BookmarkDeletedMsg{Bookmark: b, Index: 0})
	finishPreferenceSaves(t, m)
	if len(m.prefs.Bookmarks) != 1 || m.prefs.Bookmarks[0] != a {
		t.Fatalf("bookmarks after deleting a missing bookmark = %#v", m.prefs.Bookmarks)
	}
}
