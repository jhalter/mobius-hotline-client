package internal

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
)

type soundOutput interface {
	PlayAsync(SoundEvent)
	SetEnabled(bool)
}

type soundOutputFactory func(bool) (soundOutput, error)
type configLoaderFunc func(string) (*Settings, error)
type homeDirectoryFunc func() (string, error)
type bannerPickerFunc func() (string, error)

type modelDependencies struct {
	loadConfig    configLoaderFunc
	homeDirectory homeDirectoryFunc
	newSound      soundOutputFactory
	pickBanner    bannerPickerFunc
	// bell returns the command that rings the terminal bell.
	bell func() tea.Cmd
	// latestRelease looks up the newest release for the update check.
	latestRelease latestReleaseFunc
}

func defaultModelDependencies() modelDependencies {
	return modelDependencies{
		loadConfig:    readConfig,
		homeDirectory: os.UserHomeDir,
		newSound: func(enabled bool) (soundOutput, error) {
			player, err := NewSoundPlayer(enabled)
			if player == nil {
				return nil, err
			}
			return player, err
		},
		pickBanner:    pickEmbeddedBanner,
		bell:          ringTerminalBell,
		latestRelease: fetchLatestRelease,
	}
}

// ringTerminalBell sends BEL through the program, which writes it in step
// with the renderer instead of interleaving it with a frame.
func ringTerminalBell() tea.Cmd {
	return tea.Raw("\a")
}

// ringBell returns the command that rings the bell.
func (m *Model) ringBell() tea.Cmd {
	if m.bell == nil {
		return nil
	}
	return m.bell()
}

func (m *Model) nextBanner() (string, error) {
	if m.bannerPicker == nil {
		return "", fmt.Errorf("banner picker is not configured")
	}
	return m.bannerPicker()
}
