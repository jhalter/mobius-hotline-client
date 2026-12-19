package internal

import (
	"testing"
)

// recordPreferenceWrites makes the model record the settings it writes.
func recordPreferenceWrites(m *Model) *[]Settings {
	var writes []Settings
	m.preferencesWriter = func(_ string, settings Settings) error {
		writes = append(writes, cloneSettings(&settings))
		return nil
	}
	return &writes
}

func TestSettingsSaveWritesFromItsCommand(t *testing.T) {
	m := newTestModel(t)
	writes := recordPreferenceWrites(m)
	m.PushScreen(ScreenSettings)

	_, cmd := m.Update(SettingsSavedMsg{Username: "Renamed"})
	if len(*writes) != 0 || m.prefs.Username == "Renamed" || m.CurrentScreen() != ScreenSettings {
		t.Fatalf("Update wrote or applied settings: writes=%d username=%q screen=%v", len(*writes), m.prefs.Username, m.CurrentScreen())
	}

	saved, ok := cmd().(preferencesSavedMsg)
	if !ok || saved.err != nil || len(*writes) != 1 || (*writes)[0].Username != "Renamed" {
		t.Fatalf("save command = %#v, writes = %#v", saved, *writes)
	}
	_, _ = m.Update(saved)
	if m.prefs.Username != "Renamed" || m.CurrentScreen() != ScreenHome {
		t.Fatalf("after the write: username=%q screen=%v", m.prefs.Username, m.CurrentScreen())
	}
}

func TestQueuedBookmarkDeletesEachApplyToTheSavedBookmarks(t *testing.T) {
	m := newTestModel(t)
	writes := recordPreferenceWrites(m)
	a := Bookmark{Name: "Alpha", Addr: "alpha:5500"}
	b := Bookmark{Name: "Bravo", Addr: "bravo:5500"}
	c := Bookmark{Name: "Charlie", Addr: "charlie:5500"}
	m.prefs.Bookmarks = []Bookmark{a, b, c}

	// The second delete arrives while the first is being written.
	_, _ = m.handleBookmarkDeletedMsg(BookmarkDeletedMsg{Bookmark: a, Index: 0})
	_, _ = m.handleBookmarkDeletedMsg(BookmarkDeletedMsg{Bookmark: b, Index: 0})
	finishPreferenceSaves(t, m)

	if len(m.prefs.Bookmarks) != 1 || m.prefs.Bookmarks[0] != c {
		t.Fatalf("bookmarks after two deletes = %#v, want only Charlie", m.prefs.Bookmarks)
	}
	if len(*writes) != 2 || len((*writes)[1].Bookmarks) != 1 {
		t.Fatalf("writes = %#v, want the second to keep the first delete", *writes)
	}
}

func TestBookmarkFormIgnoresASecondSubmitWhileSaving(t *testing.T) {
	m := newTestModel(t)
	recordPreferenceWrites(m)
	m.NavigateTo(ScreenJoinServer)

	m.handleJoinServerBookmarkCreatedMsg(JoinServerBookmarkCreatedMsg{Name: "New", Addr: "new:5500"})
	if cmd := m.handleJoinServerBookmarkCreatedMsg(JoinServerBookmarkCreatedMsg{Name: "New", Addr: "new:5500"}); cmd != nil {
		t.Fatal("second submit while saving returned a command")
	}
	finishPreferenceSaves(t, m)
	if len(m.prefs.Bookmarks) != 1 {
		t.Fatalf("bookmarks = %#v, want one", m.prefs.Bookmarks)
	}
}

func TestConnectAndSaveConnectsOnceTheBookmarkIsSaved(t *testing.T) {
	m := newTestModel(t)
	recordPreferenceWrites(m)
	m.NavigateTo(ScreenJoinServer)

	m.handleJoinServerConnectMsg(JoinServerConnectMsg{Name: "New", Addr: "new:5500", Save: true})
	if m.loadingScreen != nil || len(m.connectAttempts) != 0 {
		t.Fatal("connect started before the bookmark was saved")
	}
	finishPreferenceSaves(t, m)
	if len(m.prefs.Bookmarks) != 1 || m.CurrentScreen() != ScreenLoading || len(m.connectAttempts) != 1 {
		t.Fatalf("after saving: bookmarks=%d screen=%v attempts=%d", len(m.prefs.Bookmarks), m.CurrentScreen(), len(m.connectAttempts))
	}
	for id := range m.connectAttempts {
		m.endConnectAttempt(id)
	}
}
