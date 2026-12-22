package internal

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestGlobalScreenActionMessagesAreRootRegistered(t *testing.T) {
	m := newTestModel(t)
	for _, action := range globalScreenActionMessages() {
		actionType := reflect.TypeOf(action)
		if handler, ok := m.msgHandlers[actionType]; !ok || handler == nil {
			t.Errorf("%v is not registered with the root model", actionType)
		}
	}
}

func TestGlobalScreenActionMessagesIgnoreStaleSources(t *testing.T) {
	for _, action := range globalScreenActionMessages() {
		t.Run(reflect.TypeOf(action).Name(), func(t *testing.T) {
			m := newTestModel(t)
			m.NavigateTo(ScreenSettings)
			beforeHistory := append([]Screen(nil), m.screenHistory...)
			beforePreferences := cloneSettings(m.prefs)
			beforeBanner := m.welcomeBanner

			_, cmd := m.Update(action)

			if cmd != nil {
				t.Fatalf("stale %T returned a command", action)
			}
			if !reflect.DeepEqual(m.screenHistory, beforeHistory) {
				t.Fatalf("stale %T changed screen history from %v to %v", action, beforeHistory, m.screenHistory)
			}
			if !reflect.DeepEqual(*m.prefs, beforePreferences) {
				t.Fatalf("stale %T changed preferences", action)
			}
			if m.welcomeBanner != beforeBanner {
				t.Fatalf("stale %T changed the banner", action)
			}
			if m.joinServerScreen != nil || m.bookmarkScreen != nil || m.trackerScreen != nil ||
				m.loadingScreen != nil || m.filePickerScreen != nil {
				t.Fatalf("stale %T constructed or retained an action screen", action)
			}
		})
	}
}

func globalScreenActionMessages() []tea.Msg {
	return []tea.Msg{
		HomeJoinServerMsg{},
		HomeBookmarksMsg{},
		HomeTrackerMsg{},
		HomeSettingsMsg{},
		HomeQuitMsg{},
		HomeRefreshBannerMsg{},
		BookmarkSelectedMsg{},
		BookmarkEditMsg{},
		BookmarkCreateMsg{},
		BookmarkCancelledMsg{},
		BookmarkDeletedMsg{},
		TrackerServerSelectedMsg{},
		TrackerCancelledMsg{},
		JoinServerConnectMsg{},
		JoinServerBookmarkSavedMsg{},
		JoinServerBookmarkCreatedMsg{},
		JoinServerCancelledMsg{},
		FilePickerFileSelectedMsg{},
		FilePickerCancelledMsg{},
		QuickMenuJoinServerMsg{},
		QuickMenuBookmarksMsg{},
		QuickMenuTrackerMsg{},
		QuickMenuSettingsMsg{},
		QuickMenuCancelledMsg{},
		LogsCancelledMsg{},
	}
}

func TestQuickMenuRootActionsPopBeforeOpeningDestination(t *testing.T) {
	tests := []struct {
		name    string
		action  tea.Msg
		want    []Screen
		wantCmd bool
	}{
		{
			name:    "join server",
			action:  QuickMenuJoinServerMsg{},
			want:    []Screen{ScreenSettings, ScreenJoinServer},
			wantCmd: true,
		},
		{
			name:   "bookmarks",
			action: QuickMenuBookmarksMsg{},
			want:   []Screen{ScreenSettings, ScreenBookmarks},
		},
		{
			name:    "tracker",
			action:  QuickMenuTrackerMsg{},
			want:    []Screen{ScreenSettings, ScreenLoading},
			wantCmd: true,
		},
		{
			name:   "settings while already there",
			action: QuickMenuSettingsMsg{},
			want:   []Screen{ScreenSettings},
		},
		{
			name:   "cancel",
			action: QuickMenuCancelledMsg{},
			want:   []Screen{ScreenSettings},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := newTestModel(t)
			m.NavigateTo(ScreenSettings)
			m.quickMenuScreen = NewQuickMenuScreen(m)
			m.PushScreen(ScreenQuickMenu)

			_, cmd := m.Update(test.action)

			if !reflect.DeepEqual(m.screenHistory, test.want) {
				t.Fatalf("screen history = %v, want %v", m.screenHistory, test.want)
			}
			if (cmd != nil) != test.wantCmd {
				t.Fatalf("command present = %v, want %v", cmd != nil, test.wantCmd)
			}
		})
	}
}
