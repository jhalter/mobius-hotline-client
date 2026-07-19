package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jhalter/mobius-hotline-client/internal"
	"gopkg.in/yaml.v3"
)

func TestDefaultConfigPathUsesUserHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir() error = %v", err)
	}
	want := filepath.Join(home, ".mobius-client-config.yaml")
	if got := defaultConfigPath(); got != want {
		t.Fatalf("defaultConfigPath() = %q, want %q", got, want)
	}
}

func TestCreateDefaultConfigWritesReadableDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := createDefaultConfig(path); err != nil {
		t.Fatalf("createDefaultConfig() error = %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	var got internal.Settings
	if err := yaml.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if got.Username != internal.DefaultSettings.Username || got.IconID != internal.DefaultSettings.IconID || got.Tracker != internal.DefaultSettings.Tracker {
		t.Fatalf("written defaults = %#v, want %#v", got, internal.DefaultSettings)
	}
}

func TestCreateDefaultConfigReturnsWriteError(t *testing.T) {
	if err := createDefaultConfig(t.TempDir()); err == nil {
		t.Fatal("createDefaultConfig() writing to a directory returned nil")
	}
}
