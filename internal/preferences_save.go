package internal

import (
	tea "charm.land/bubbletea/v2"
)

// preferencesSaveRequest is a change to the saved preferences waiting to be
// written. Requests are written one at a time, in order, from a command;
// Update applies the new settings only once they are on disk.
type preferencesSaveRequest struct {
	// failure prefixes the error shown if the write fails, such as "Failed
	// to save preferences".
	failure string
	// apply returns the settings with the change made. It runs when the
	// request's turn comes, against the settings saved by earlier requests;
	// ok false means there is nothing to save.
	apply func(Settings) (settings Settings, ok bool)
	// onSaved runs in Update once the settings are saved and applied.
	onSaved func() tea.Cmd
	// onUnsaved runs in Update when the write fails or apply had nothing to
	// save.
	onUnsaved func() tea.Cmd
}

// preferencesSavedMsg reports the outcome of a preferences write.
type preferencesSavedMsg struct {
	err error
}

// savePreferencesThen queues the request and returns the command that writes
// it, unless a write is in flight; the queue then continues when that write
// finishes.
func (m *Model) savePreferencesThen(request preferencesSaveRequest) tea.Cmd {
	m.preferencesQueue = append(m.preferencesQueue, request)
	return m.startNextPreferencesSave()
}

// preferencesSavePending reports whether a preferences change is waiting to
// be written or being written. Forms ignore a second submission meanwhile.
func (m *Model) preferencesSavePending() bool {
	return m.preferencesSaving != nil || len(m.preferencesQueue) > 0
}

func (m *Model) startNextPreferencesSave() tea.Cmd {
	var cmds []tea.Cmd
	for m.preferencesSaving == nil && len(m.preferencesQueue) > 0 {
		request := m.preferencesQueue[0]
		m.preferencesQueue = m.preferencesQueue[1:]

		settings, ok := request.apply(cloneSettings(m.prefs))
		if !ok {
			if request.onUnsaved != nil {
				cmds = append(cmds, request.onUnsaved())
			}
			continue
		}

		m.preferencesSaving = &request
		m.preferencesSavingSettings = settings
		write := m.preferencesWriteFunc()
		path := m.cfgPath
		cmds = append(cmds, func() tea.Msg {
			return preferencesSavedMsg{err: write(path, settings)}
		})
	}
	return tea.Batch(cmds...)
}

func (m *Model) handlePreferencesSavedMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	request := m.preferencesSaving
	if request == nil {
		return m, nil
	}
	m.preferencesSaving = nil

	var cmds []tea.Cmd
	if err := msg.(preferencesSavedMsg).err; err != nil {
		m.logger.Error(request.failure, "err", err)
		cmds = append(cmds, preferenceErrorCommand(request.failure, err))
		if request.onUnsaved != nil {
			cmds = append(cmds, request.onUnsaved())
		}
	} else {
		*m.prefs = m.preferencesSavingSettings
		if request.onSaved != nil {
			cmds = append(cmds, request.onSaved())
		}
	}
	cmds = append(cmds, m.startNextPreferencesSave())
	return m, tea.Batch(cmds...)
}
