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

func (m *Model) savePreferences() error {
	return m.persistPreferences(*m.prefs)
}

func (m *Model) persistPreferences(settings Settings) error {
	if m.preferencesWriter != nil {
		return m.preferencesWriter(m.cfgPath, settings)
	}
	return SaveSettingsAtomic(m.cfgPath, settings)
}
