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

	var prefs Settings
	decoder := yaml.NewDecoder(fh)
	if err := decoder.Decode(&prefs); err != nil {
		return nil, err
	}
	return &prefs, nil
}

// preferencesWriteFunc returns the function that writes preferences to disk.
// It runs in commands; see savePreferencesThen.
func (m *Model) preferencesWriteFunc() func(path string, settings Settings) error {
	if m.preferencesWriter != nil {
		return m.preferencesWriter
	}
	return SaveSettingsAtomic
}
