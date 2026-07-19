package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCreateDefaultConfigInitialFileIsPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "first-run.yaml")
	if err := createDefaultConfig(path); err != nil {
		t.Fatalf("createDefaultConfig() error = %v", err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat first-run config: %v", err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Fatalf("first-run config mode = %#o, want 0600", got)
		}
	}
}

func TestCreateDefaultConfigUsesPrivateAtomicReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("Username: exposed\n"), 0o644); err != nil {
		t.Fatalf("seed config: %v", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatalf("set seed mode: %v", err)
		}
	}

	if err := createDefaultConfig(path); err != nil {
		t.Fatalf("createDefaultConfig() error = %v", err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat default config: %v", err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Fatalf("default config mode = %#o, want 0600", got)
		}
	}
}
