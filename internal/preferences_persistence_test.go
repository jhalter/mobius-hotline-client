package internal

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"gopkg.in/yaml.v3"
)

func TestSaveSettingsAtomicCreatesAndReplacesPrivateFile(t *testing.T) {
	directory := t.TempDir()
	if runtime.GOOS != "windows" {
		if err := os.Chmod(directory, 0o750); err != nil {
			t.Fatalf("set directory mode: %v", err)
		}
	}
	path := filepath.Join(directory, "preferences.yaml")
	if err := os.WriteFile(path, []byte("old partial-prone contents"), 0o644); err != nil {
		t.Fatalf("seed existing preferences: %v", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatalf("set seed mode: %v", err)
		}
	}

	want := Settings{
		Username:     "Alice",
		IconID:       777,
		Trackers:     []string{"tracker.example:5498"},
		DownloadDir:  "/private/downloads",
		EnableBell:   true,
		EnableSounds: true,
		Bookmarks: []Bookmark{{
			Name:     "Private",
			Addr:     "private.example:5500",
			Login:    "member",
			Password: "secret",
			TLS:      true,
		}},
	}
	if err := SaveSettingsAtomic(path, want); err != nil {
		t.Fatalf("SaveSettingsAtomic() error = %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read replaced preferences: %v", err)
	}
	if strings.Contains(string(data), "old partial-prone contents") {
		t.Fatalf("replacement retained old contents: %q", data)
	}
	var got Settings
	if err := yaml.Unmarshal(data, &got); err != nil {
		t.Fatalf("decode replaced preferences: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("replaced preferences = %#v, want %#v", got, want)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat preferences: %v", err)
		}
		if gotMode := info.Mode().Perm(); gotMode != privateConfigMode {
			t.Fatalf("preferences mode = %#o, want %#o", gotMode, privateConfigMode)
		}
		directoryInfo, err := os.Stat(directory)
		if err != nil {
			t.Fatalf("stat directory: %v", err)
		}
		if gotMode := directoryInfo.Mode().Perm(); gotMode != 0o750 {
			t.Fatalf("directory mode changed to %#o", gotMode)
		}
	}
	assertNoPreferenceTemps(t, directory, filepath.Base(path))
}

func TestSaveSettingsAtomicCleansUpAfterRenameFailure(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "preferences.yaml")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatalf("create conflicting destination directory: %v", err)
	}
	marker := filepath.Join(path, "keep")
	if err := os.WriteFile(marker, []byte("original"), 0o600); err != nil {
		t.Fatalf("write destination marker: %v", err)
	}

	err := SaveSettingsAtomic(path, Settings{Username: "Replacement"})
	if err == nil || !strings.Contains(err.Error(), "replace preferences file") {
		t.Fatalf("rename failure = %v", err)
	}
	if data, readErr := os.ReadFile(marker); readErr != nil || string(data) != "original" {
		t.Fatalf("failed replacement damaged destination: data %q, error %v", data, readErr)
	}
	assertNoPreferenceTemps(t, directory, filepath.Base(path))
}

func TestSaveSettingsAtomicReportsCreateFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "preferences.yaml")
	err := SaveSettingsAtomic(path, Settings{Username: "Alice"})
	if err == nil || !strings.Contains(err.Error(), "create temporary preferences file") {
		t.Fatalf("create failure = %v", err)
	}
}

func TestModelPreferenceWriterSurfacesInjectedWriteFailure(t *testing.T) {
	m := newTestModel(t)
	wantErr := errors.New("injected write failure")
	called := false
	m.preferencesWriter = func(path string, settings Settings) error {
		called = true
		if path != m.cfgPath || settings.Username != m.prefs.Username {
			t.Fatalf("writer called with path %q and settings %#v", path, settings)
		}
		return wantErr
	}
	if err := m.preferencesWriteFunc()(m.cfgPath, *m.prefs); !errors.Is(err, wantErr) {
		t.Fatalf("preferences write error = %v", err)
	}
	if !called {
		t.Fatal("injected preference writer was not called")
	}
}

func TestPreferenceHandlersRetainStateAndReturnErrors(t *testing.T) {
	wantErr := errors.New("disk unavailable")

	t.Run("settings", func(t *testing.T) {
		m := newFailingPreferenceModel(t, wantErr)
		before := cloneSettings(m.prefs)
		beforeDownloadDir := m.downloadDir
		m.screenHistory = []Screen{ScreenHome, ScreenSettings}
		_, _ = m.Update(SettingsSavedMsg{Username: "Changed", IconID: 999, DownloadDir: "/changed"})
		assertPreferenceError(t, finishPreferenceSaves(t, m), "Failed to save preferences", wantErr)
		if !reflect.DeepEqual(*m.prefs, before) || m.downloadDir != beforeDownloadDir || m.CurrentScreen() != ScreenSettings {
			t.Fatalf("failed settings save changed state: prefs %#v, directory %q, screen %v", m.prefs, m.downloadDir, m.CurrentScreen())
		}
	})

	t.Run("connect and save bookmark", func(t *testing.T) {
		m := newFailingPreferenceModel(t, wantErr)
		before := cloneSettings(m.prefs)
		m.NavigateTo(ScreenJoinServer)
		m.handleJoinServerConnectMsg(JoinServerConnectMsg{Name: "New", Addr: "new:5500", Save: true})
		assertPreferenceError(t, finishPreferenceSaves(t, m), "Failed to save bookmark", wantErr)
		if !reflect.DeepEqual(*m.prefs, before) || m.loadingScreen != nil || m.CurrentScreen() != ScreenJoinServer {
			t.Fatalf("failed connect-save changed state: prefs %#v, loading %v, screen %v", m.prefs, m.loadingScreen != nil, m.CurrentScreen())
		}
	})

	t.Run("edit bookmark", func(t *testing.T) {
		m := newFailingPreferenceModel(t, wantErr)
		m.prefs.Bookmarks = []Bookmark{{Name: "Original", Addr: "old:5500"}}
		before := cloneSettings(m.prefs)
		m.NavigateTo(ScreenJoinServer)
		m.handleJoinServerBookmarkSavedMsg(JoinServerBookmarkSavedMsg{Index: 0, Original: m.prefs.Bookmarks[0], Name: "Changed", Addr: "new:5500"})
		assertPreferenceError(t, finishPreferenceSaves(t, m), "Failed to save bookmark", wantErr)
		if !reflect.DeepEqual(*m.prefs, before) || m.CurrentScreen() != ScreenJoinServer {
			t.Fatalf("failed bookmark edit changed state: prefs %#v, screen %v", m.prefs, m.CurrentScreen())
		}
	})

	t.Run("create bookmark through screen", func(t *testing.T) {
		m := newFailingPreferenceModel(t, wantErr)
		before := cloneSettings(m.prefs)
		screen, _ := NewJoinServerScreenForCreate(m)
		m.joinServerScreen = screen
		m.NavigateTo(ScreenJoinServer)
		_, _ = m.Update(JoinServerBookmarkCreatedMsg{Name: "New", Addr: "new:5500"})
		assertPreferenceError(t, finishPreferenceSaves(t, m), "Failed to create bookmark", wantErr)
		if !reflect.DeepEqual(*m.prefs, before) || m.CurrentScreen() != ScreenJoinServer {
			t.Fatalf("failed bookmark create changed state: prefs %#v, screen %v", m.prefs, m.CurrentScreen())
		}
	})

	t.Run("delete bookmark", func(t *testing.T) {
		m := newFailingPreferenceModel(t, wantErr)
		bookmark := Bookmark{Name: "Keep", Addr: "keep:5500"}
		m.prefs.Bookmarks = []Bookmark{bookmark}
		before := cloneSettings(m.prefs)
		m.NavigateTo(ScreenBookmarks)
		_, _ = m.handleBookmarkDeletedMsg(BookmarkDeletedMsg{Bookmark: bookmark})
		assertPreferenceError(t, finishPreferenceSaves(t, m), "Failed to delete bookmark", wantErr)
		if !reflect.DeepEqual(*m.prefs, before) || m.CurrentScreen() != ScreenBookmarks {
			t.Fatalf("failed bookmark delete changed state: prefs %#v, screen %v", m.prefs, m.CurrentScreen())
		}
	})
}

func newFailingPreferenceModel(t *testing.T, saveErr error) *Model {
	t.Helper()
	m := newTestModel(t)
	m.preferencesWriter = func(_ string, _ Settings) error { return saveErr }
	return m
}

func assertPreferenceError(t *testing.T, cmd tea.Cmd, action string, wantErr error) {
	t.Helper()
	message := runCommandAs[errorMsg](t, cmd)
	if !strings.Contains(message.text, action) || !strings.Contains(message.text, wantErr.Error()) {
		t.Fatalf("preference error message = %q", message.text)
	}
}

func assertNoPreferenceTemps(t *testing.T, directory, base string) {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatalf("read preference directory: %v", err)
	}
	prefix := "." + base + ".tmp-"
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), prefix) {
			t.Fatalf("temporary preference file was not cleaned up: %q", entry.Name())
		}
	}
}
