package internal

import tea "charm.land/bubbletea/v2"

func (m *Model) handleWindowResize(msg tea.Msg) (tea.Model, tea.Cmd) {
	windowMsg := msg.(tea.WindowSizeMsg)
	m.width = windowMsg.Width
	m.height = windowMsg.Height
	m.resizeAllScreens(windowMsg.Width, windowMsg.Height)
	return m, nil
}

func (m *Model) resizeAllScreens(w, h int) {
	// Resize global/pre-connection screens
	if m.homeScreen != nil {
		m.homeScreen.SetSize(w, h)
	}
	if m.joinServerScreen != nil {
		m.joinServerScreen.SetSize(w, h)
	}
	if m.bookmarkScreen != nil {
		m.bookmarkScreen.SetSize(w, h)
	}
	if m.trackerScreen != nil {
		m.trackerScreen.SetSize(w, h)
	}
	if m.settingsScreen != nil {
		m.settingsScreen.SetSize(w, h)
	}
	if m.tasksScreen != nil {
		m.tasksScreen.SetSize(w, h)
	}
	if m.logsScreen != nil {
		m.logsScreen.SetSize(w, h)
	}
	if m.filePickerScreen != nil {
		m.filePickerScreen.SetSize(w, h)
	}
	if m.modalScreen != nil {
		m.modalScreen.SetSize(w, h)
	}
	if m.loadingScreen != nil {
		m.loadingScreen.SetSize(w, h)
	}
	if m.quickMenuScreen != nil {
		m.quickMenuScreen.SetSize(w, h)
	}

	// Resize all session-specific screens
	for _, session := range m.sessions {
		session.resizeAllScreens(w, h)
	}
}
