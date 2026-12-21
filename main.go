package main

import (
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"

	"charm.land/log/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/jhalter/mobius-hotline-client/internal"
)

// Values swapped in by go-releaser at build time
var (
	version = "dev"
)

var logLevels = map[string]log.Level{
	"debug": log.DebugLevel,
	"info":  log.InfoLevel,
}

func main() {
	defaultPath, err := defaultConfigPath()
	if err != nil {
		reportFatalError(os.Stderr, "could not determine default config path", err)
		os.Exit(1)
	}

	configPath := flag.String("config", defaultPath, "Path to config file")
	logLevel := flag.String("log-level", "info", "Log level (debug, info)")

	flag.Parse()

	// Create config file with defaults if it doesn't exist
	if _, err := os.Stat(*configPath); os.IsNotExist(err) {
		if err := createDefaultConfig(*configPath); err != nil {
			fmt.Fprintf(os.Stderr, "Error: could not create config file: %v\n", err)
			os.Exit(1)
		}
	}

	// init DebugBuffer
	db := &internal.DebugBuffer{}

	logHandler := log.NewWithOptions(db, log.Options{
		ReportTimestamp: true,
		TimeFormat:      time.TimeOnly,
	})

	// Force color output for logger.
	// By default, the charm logger package disables color for non-TTY.
	logHandler.SetColorProfile(colorprofile.TrueColor)
	logHandler.SetLevel(logLevels[*logLevel])

	logger := slog.New(logHandler)
	internal.Version = internal.ResolveVersion(version, debug.ReadBuildInfo)
	logger.Info("Started Mobius client", "Version", internal.Version)

	model, err := internal.NewModel(*configPath, logger, db)
	if err != nil {
		logger.Error("Unable to initialize application", "err", err)
		reportFatalError(os.Stderr, "unable to initialize application", err)
		os.Exit(1)
	}
	if err := model.Start(); err != nil {
		logger.Error("Application error", "err", err)
		reportFatalError(os.Stderr, "application error", err)
		os.Exit(1)
	}
}

func defaultConfigPath() (string, error) {
	return defaultConfigPathWithHome(os.UserHomeDir)
}

func defaultConfigPathWithHome(homeDirectory func() (string, error)) (string, error) {
	home, err := homeDirectory()
	if err != nil {
		return "", fmt.Errorf("determine home directory: %w", err)
	}
	if home == "" {
		return "", fmt.Errorf("determine home directory: empty path")
	}
	return filepath.Join(home, ".mobius-client-config.yaml"), nil
}

func reportFatalError(writer io.Writer, message string, err error) {
	_, _ = fmt.Fprintf(writer, "Error: %s: %v\n", message, err)
}

func createDefaultConfig(path string) error {
	return internal.SaveSettingsAtomic(path, internal.DefaultSettings)
}
