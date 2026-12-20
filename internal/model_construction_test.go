package internal

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

type constructionSound struct {
	enabled bool
}

func (*constructionSound) PlayAsync(SoundEvent) {}
func (s *constructionSound) SetEnabled(enabled bool) {
	s.enabled = enabled
}

type constructionEffects struct {
	settings *Settings
	home     string
	banner   string
	sound    soundOutput

	configErr error
	homeErr   error
	bannerErr error
	soundErr  error

	loadConfigCalls int
	homeCalls       int
	bannerCalls     int
	soundCalls      int
	bellCalls       int
	soundEnabled    []bool
}

func newConstructionEffects(settings *Settings) *constructionEffects {
	return &constructionEffects{
		settings: settings,
		home:     filepath.Join(string(filepath.Separator), "home", "tester"),
		banner:   "Injected welcome banner",
		sound:    &constructionSound{},
	}
}

func (effects *constructionEffects) dependencies() modelDependencies {
	return modelDependencies{
		loadConfig: func(string) (*Settings, error) {
			effects.loadConfigCalls++
			return effects.settings, effects.configErr
		},
		homeDirectory: func() (string, error) {
			effects.homeCalls++
			return effects.home, effects.homeErr
		},
		newSound: func(enabled bool) (soundOutput, error) {
			effects.soundCalls++
			effects.soundEnabled = append(effects.soundEnabled, enabled)
			return effects.sound, effects.soundErr
		},
		pickBanner: func() (string, error) {
			effects.bannerCalls++
			return effects.banner, effects.bannerErr
		},
		bell: func() tea.Cmd {
			effects.bellCalls++
			return nil
		},
		latestRelease: func(context.Context) (string, error) {
			return "", errors.New("no network in tests")
		},
	}
}

func TestModelConstructionWrapsFatalDependencyFailures(t *testing.T) {
	tests := []struct {
		name      string
		configure func(*constructionEffects) error
		wantText  string
		wantCalls [4]int
	}{
		{
			name: "config",
			configure: func(effects *constructionEffects) error {
				effects.configErr = errors.New("config unavailable")
				return effects.configErr
			},
			wantText:  "test-config.yaml",
			wantCalls: [4]int{1, 0, 0, 0},
		},
		{
			name: "home",
			configure: func(effects *constructionEffects) error {
				effects.homeErr = errors.New("home unavailable")
				return effects.homeErr
			},
			wantText:  "home directory",
			wantCalls: [4]int{1, 1, 0, 0},
		},
		{
			name: "banner",
			configure: func(effects *constructionEffects) error {
				effects.bannerErr = errors.New("banner unavailable")
				return effects.bannerErr
			},
			wantText:  "welcome banner",
			wantCalls: [4]int{1, 1, 1, 0},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			effects := newConstructionEffects(&Settings{})
			wantErr := test.configure(effects)

			model, err := newModelWithDependencies("test-config.yaml", nil, nil, effects.dependencies())

			if model != nil {
				t.Fatalf("model = %#v, want nil", model)
			}
			if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), test.wantText) {
				t.Fatalf("constructor error = %v", err)
			}
			gotCalls := [4]int{
				effects.loadConfigCalls,
				effects.homeCalls,
				effects.bannerCalls,
				effects.soundCalls,
			}
			if gotCalls != test.wantCalls {
				t.Fatalf("dependency calls = %v, want %v", gotCalls, test.wantCalls)
			}
		})
	}
}

func TestModelConstructionRejectsMissingDependencies(t *testing.T) {
	tests := []struct {
		name      string
		configure func(*modelDependencies)
		want      string
	}{
		{
			name: "loadConfig",
			configure: func(dependencies *modelDependencies) {
				dependencies.loadConfig = nil
			},
			want: "loadConfig",
		},
		{
			name: "partial dependency set missing homeDirectory",
			configure: func(dependencies *modelDependencies) {
				dependencies.homeDirectory = nil
			},
			want: "homeDirectory",
		},
		{
			name: "newSound",
			configure: func(dependencies *modelDependencies) {
				dependencies.newSound = nil
			},
			want: "newSound",
		},
		{
			name: "pickBanner",
			configure: func(dependencies *modelDependencies) {
				dependencies.pickBanner = nil
			},
			want: "pickBanner",
		},
		{
			name: "bell",
			configure: func(dependencies *modelDependencies) {
				dependencies.bell = nil
			},
			want: "bell",
		},
		{
			name: "latestRelease",
			configure: func(dependencies *modelDependencies) {
				dependencies.latestRelease = nil
			},
			want: "latestRelease",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			effects := newConstructionEffects(&Settings{})
			dependencies := effects.dependencies()
			test.configure(&dependencies)

			model, err := newModelWithDependencies("config.yaml", nil, nil, dependencies)

			if model != nil || err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("constructor = model %#v, error %v", model, err)
			}
			if effects.loadConfigCalls != 0 || effects.homeCalls != 0 || effects.bannerCalls != 0 || effects.soundCalls != 0 {
				t.Fatalf("invalid dependencies were invoked: config %d, home %d, banner %d, sound %d",
					effects.loadConfigCalls, effects.homeCalls, effects.bannerCalls, effects.soundCalls)
			}
		})
	}
}

func TestModelConstructionRejectsInvalidDependencyResults(t *testing.T) {
	t.Run("loadConfig nil settings and nil error", func(t *testing.T) {
		effects := newConstructionEffects(nil)
		model, err := newModelWithDependencies("config.yaml", nil, nil, effects.dependencies())
		if model != nil || err == nil || !strings.Contains(err.Error(), "no settings returned") {
			t.Fatalf("constructor = model %#v, error %v", model, err)
		}
		if effects.loadConfigCalls != 1 || effects.homeCalls != 0 || effects.bannerCalls != 0 || effects.soundCalls != 0 {
			t.Fatalf("dependency calls = config %d, home %d, banner %d, sound %d",
				effects.loadConfigCalls, effects.homeCalls, effects.bannerCalls, effects.soundCalls)
		}
	})

	t.Run("empty home path", func(t *testing.T) {
		effects := newConstructionEffects(&Settings{})
		effects.home = ""
		model, err := newModelWithDependencies("config.yaml", nil, nil, effects.dependencies())
		if model != nil || err == nil || !strings.Contains(err.Error(), "empty path") {
			t.Fatalf("constructor = model %#v, error %v", model, err)
		}
		if effects.loadConfigCalls != 1 || effects.homeCalls != 1 || effects.bannerCalls != 0 || effects.soundCalls != 0 {
			t.Fatalf("dependency calls = config %d, home %d, banner %d, sound %d",
				effects.loadConfigCalls, effects.homeCalls, effects.bannerCalls, effects.soundCalls)
		}
	})

	t.Run("newSound nil output and nil error", func(t *testing.T) {
		effects := newConstructionEffects(&Settings{})
		effects.sound = nil
		model, err := newModelWithDependencies("config.yaml", nil, nil, effects.dependencies())
		if model != nil || err == nil || !strings.Contains(err.Error(), "sound player") {
			t.Fatalf("constructor = model %#v, error %v", model, err)
		}
		if effects.loadConfigCalls != 1 || effects.homeCalls != 1 || effects.bannerCalls != 1 || effects.soundCalls != 1 {
			t.Fatalf("dependency calls = config %d, home %d, banner %d, sound %d",
				effects.loadConfigCalls, effects.homeCalls, effects.bannerCalls, effects.soundCalls)
		}
	})
}

func TestNewModelReturnsMissingConfigErrorWithoutExiting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing-config.yaml")
	model, err := NewModel(path, nil, nil)
	if model != nil || err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("NewModel(%q) = model %#v, error %v", path, model, err)
	}
}

func TestModelConstructionUsesConfiguredOrDefaultDownloadDirectory(t *testing.T) {
	tests := []struct {
		name        string
		downloadDir string
		want        func(string) string
	}{
		{
			name:        "configured",
			downloadDir: filepath.Join(string(filepath.Separator), "configured", "downloads"),
			want:        func(string) string { return filepath.Join(string(filepath.Separator), "configured", "downloads") },
		},
		{
			name: "default",
			want: func(home string) string { return filepath.Join(home, "Downloads", "Hotline") },
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			settings := &Settings{DownloadDir: test.downloadDir, EnableSounds: true}
			effects := newConstructionEffects(settings)

			model, err := newModelWithDependencies("config.yaml", nil, nil, effects.dependencies())
			if err != nil {
				t.Fatalf("newModelWithDependencies: %v", err)
			}
			if model.downloadDir != test.want(effects.home) {
				t.Fatalf("download directory = %q", model.downloadDir)
			}
			if model.lastPickerLocation != effects.home {
				t.Fatalf("picker location = %q, want %q", model.lastPickerLocation, effects.home)
			}
			if effects.homeCalls != 1 {
				t.Fatalf("home directory calls = %d, want 1", effects.homeCalls)
			}
			if effects.loadConfigCalls != 1 || effects.bannerCalls != 1 || effects.soundCalls != 1 {
				t.Fatalf("dependency calls = config %d, banner %d, sound %d", effects.loadConfigCalls, effects.bannerCalls, effects.soundCalls)
			}
			if !reflect.DeepEqual(effects.soundEnabled, []bool{true}) {
				t.Fatalf("sound enabled arguments = %v", effects.soundEnabled)
			}
		})
	}
}

func TestModelConstructionInitializesCompleteRuntimeState(t *testing.T) {
	settings := &Settings{Username: "tester", EnableSounds: true}
	effects := newConstructionEffects(settings)

	model, err := newModelWithDependencies("config.yaml", nil, nil, effects.dependencies())
	if err != nil {
		t.Fatalf("newModelWithDependencies: %v", err)
	}
	if model.cfgPath != "config.yaml" || model.prefs != settings {
		t.Fatalf("configuration state = path %q, prefs %p", model.cfgPath, model.prefs)
	}
	if model.logger == nil || model.debugBuffer == nil {
		t.Fatal("nil logger or debug buffer was not defaulted")
	}
	if model.msgHandlers == nil || model.screenActionOwners == nil || model.taskProgress == nil {
		t.Fatal("constructor omitted a runtime map")
	}
	if model.sessions == nil || len(model.sessions) != 0 || cap(model.sessions) != MaxSessions || model.activeSessionIndex != -1 {
		t.Fatalf("session state = len %d, cap %d, active %d", len(model.sessions), cap(model.sessions), model.activeSessionIndex)
	}
	if model.agreementQueue == nil || len(model.agreementQueue) != 0 {
		t.Fatalf("agreement queue = %#v", model.agreementQueue)
	}
	if model.taskManager == nil || model.screenHistory == nil || !reflect.DeepEqual(model.screenHistory, []Screen{ScreenHome}) {
		t.Fatalf("task/history state = manager %p, history %v", model.taskManager, model.screenHistory)
	}
	if model.welcomeBanner != effects.banner || model.soundPlayer != effects.sound || model.bannerPicker == nil || model.bell == nil {
		t.Fatal("constructor omitted an output dependency")
	}
	if effects.loadConfigCalls != 1 || effects.homeCalls != 1 || effects.bannerCalls != 1 || effects.soundCalls != 1 || effects.bellCalls != 0 {
		t.Fatalf("initial dependency calls = config %d, home %d, banner %d, sound %d, bell %d",
			effects.loadConfigCalls, effects.homeCalls, effects.bannerCalls, effects.soundCalls, effects.bellCalls)
	}

	model.ringBell()
	if effects.bellCalls != 1 {
		t.Fatalf("stored bell calls = %d", effects.bellCalls)
	}
	nextBanner, err := model.nextBanner()
	if err != nil || nextBanner != effects.banner || effects.bannerCalls != 2 {
		t.Fatalf("stored banner picker = %q, error %v, calls %d", nextBanner, err, effects.bannerCalls)
	}
}

func TestModelConstructionRetainsPartialSoundOnNonfatalError(t *testing.T) {
	wantErr := errors.New("one embedded sound failed")
	partial := &constructionSound{}
	effects := newConstructionEffects(&Settings{EnableSounds: true})
	effects.sound = partial
	effects.soundErr = wantErr
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))

	model, err := newModelWithDependencies("config.yaml", logger, nil, effects.dependencies())
	if err != nil {
		t.Fatalf("sound error became fatal: %v", err)
	}
	if model.soundPlayer != partial {
		t.Fatalf("sound output = %#v, want partial output", model.soundPlayer)
	}
	if !strings.Contains(logs.String(), "Failed to initialize sound player") || !strings.Contains(logs.String(), wantErr.Error()) {
		t.Fatalf("sound warning log = %q", logs.String())
	}
}

func TestModelConstructionAllowsNilSoundOnNonfatalError(t *testing.T) {
	effects := newConstructionEffects(&Settings{EnableSounds: true})
	effects.sound = nil
	effects.soundErr = errors.New("audio unavailable")

	model, err := newModelWithDependencies("config.yaml", nil, nil, effects.dependencies())
	if err != nil {
		t.Fatalf("nil sound error became fatal: %v", err)
	}
	if model == nil || model.soundPlayer != nil || model.taskManager == nil || model.msgHandlers == nil {
		t.Fatalf("model with nil sound is not usable: %#v", model)
	}
	if cmd := model.Init(); cmd == nil || model.homeScreen == nil {
		t.Fatalf("initialized model = home %p, command %v", model.homeScreen, cmd)
	}
}
