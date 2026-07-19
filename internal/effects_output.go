package internal

import (
	"fmt"
	"os"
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
	bell          func()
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
		pickBanner: pickEmbeddedBanner,
		bell: func() {
			fmt.Print("\a")
		},
	}
}

func (m *Model) ringBell() {
	if m.bell != nil {
		m.bell()
	}
}

func (m *Model) nextBanner() (string, error) {
	if m.bannerPicker == nil {
		return "", fmt.Errorf("banner picker is not configured")
	}
	return m.bannerPicker()
}
