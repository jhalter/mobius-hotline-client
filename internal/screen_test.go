package internal

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestHomeScreenKeyCommands(t *testing.T) {
	tests := []struct {
		name string
		key  tea.Key
		want tea.Msg
	}{
		{name: "join", key: tea.Key{Code: 'j', Text: "j"}, want: HomeJoinServerMsg{}},
		{name: "bookmarks", key: tea.Key{Code: 'b', Text: "b"}, want: HomeBookmarksMsg{}},
		{name: "tracker", key: tea.Key{Code: 't', Text: "t"}, want: HomeTrackerMsg{}},
		{name: "settings", key: tea.Key{Code: 's', Text: "s"}, want: HomeSettingsMsg{}},
		{name: "refresh", key: tea.Key{Code: 'r', Mod: tea.ModCtrl}, want: HomeRefreshBannerMsg{}},
		{name: "quit", key: tea.Key{Code: 'q', Text: "q"}, want: HomeQuitMsg{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newTestModel(t)
			_, cmd := m.homeScreen.Update(tea.KeyPressMsg(tt.key))
			if cmd == nil {
				t.Fatal("key did not return a command")
			}
			if got := cmd(); reflect.TypeOf(got) != reflect.TypeOf(tt.want) {
				t.Fatalf("command returned %T, want %T", got, tt.want)
			}
		})
	}
}

func TestLoadingScreenEscapeCancels(t *testing.T) {
	m := newTestModel(t)
	screen, _ := NewLoadingScreen("Connecting", m)

	_, cmd := screen.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
	if cmd == nil {
		t.Fatal("escape did not return a command")
	}
	if _, ok := cmd().(LoadingCancelledMsg); !ok {
		t.Fatalf("escape command returned %T, want LoadingCancelledMsg", cmd())
	}
}
