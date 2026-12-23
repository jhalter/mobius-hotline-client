package internal

import (
	"os"

	"gopkg.in/yaml.v3"
)

func readConfig(cfgPath string) (*Settings, error) {
	fh, err := os.Open(cfgPath)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = fh.Close()
	}()

	// A setting that's on by default stays on when the file leaves it out.
	file := struct {
		Settings `yaml:",inline"`
		// Tracker is what files had before there could be several.
		Tracker string `yaml:"Tracker"`
	}{Settings: Settings{EnableSounds: true}}
	decoder := yaml.NewDecoder(fh)
	if err := decoder.Decode(&file); err != nil {
		return nil, err
	}
	if file.Trackers == nil {
		file.Trackers = migrateTracker(file.Tracker)
	}
	return &file.Settings, nil
}

// preferencesWriteFunc returns the function that writes preferences to disk.
// It runs in commands; see savePreferencesThen.
func (m *Model) preferencesWriteFunc() func(path string, settings Settings) error {
	if m.preferencesWriter != nil {
		return m.preferencesWriter
	}
	return SaveSettingsAtomic
}
