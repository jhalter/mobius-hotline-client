package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	got, err := defaultConfigPath()
	if err != nil {
		t.Fatalf("defaultConfigPath() error = %v", err)
	}
	if got != want {
		t.Fatalf("defaultConfigPath() = %q, want %q", got, want)
	}
}

func TestDefaultConfigPathReturnsHomeError(t *testing.T) {
	wantErr := errors.New("home unavailable")
	got, err := defaultConfigPathWithHome(func() (string, error) {
		return "", wantErr
	})
	if got != "" || !errors.Is(err, wantErr) {
		t.Fatalf("defaultConfigPathWithHome() = %q, %v", got, err)
	}
	if !strings.Contains(err.Error(), "home directory") {
		t.Fatalf("home error = %q", err)
	}
}

func TestDefaultConfigPathRejectsEmptyHome(t *testing.T) {
	got, err := defaultConfigPathWithHome(func() (string, error) {
		return "", nil
	})
	if got != "" || err == nil || !strings.Contains(err.Error(), "empty path") {
		t.Fatalf("defaultConfigPathWithHome() = %q, %v", got, err)
	}
}

func TestReportFatalErrorWritesSuppliedWriter(t *testing.T) {
	var output bytes.Buffer
	wantErr := errors.New("startup failed")

	reportFatalError(&output, "unable to initialize application", wantErr)

	got := output.String()
	if !strings.Contains(got, "unable to initialize application") || !strings.Contains(got, wantErr.Error()) || !strings.HasSuffix(got, "\n") {
		t.Fatalf("fatal report = %q", got)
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
	if got.Username != internal.DefaultSettings.Username || got.IconID != internal.DefaultSettings.IconID || !slices.Equal(got.Trackers, internal.DefaultSettings.Trackers) {
		t.Fatalf("written defaults = %#v, want %#v", got, internal.DefaultSettings)
	}
	if !slices.Contains(got.Trackers, "hltracker.com:5498") || !slices.Contains(got.Trackers, "tracker.preterhuman.net:5498") {
		t.Fatalf("default trackers = %q", got.Trackers)
	}
	if !got.EnableSounds {
		t.Fatal("default config turns sounds off")
	}
	if got.AutoReconnect {
		t.Fatal("default config turns reconnecting on")
	}
	if !slices.Equal(got.Bookmarks, internal.DefaultSettings.Bookmarks) {
		t.Fatalf("written bookmarks = %#v, want %#v", got.Bookmarks, internal.DefaultSettings.Bookmarks)
	}
	if !slices.ContainsFunc(got.Bookmarks, func(b internal.Bookmark) bool {
		return b.Name == "MacDomain" && b.Addr == "hotline.system7today.com:5500"
	}) {
		t.Fatalf("default bookmarks %#v are missing MacDomain", got.Bookmarks)
	}
}

func TestCreateDefaultConfigReturnsWriteError(t *testing.T) {
	if err := createDefaultConfig(t.TempDir()); err == nil {
		t.Fatal("createDefaultConfig() writing to a directory returned nil")
	}
}
