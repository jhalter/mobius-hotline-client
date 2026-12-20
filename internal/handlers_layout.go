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
	resizeGlobalScreens(m, w, h)

	// Resize all session-specific screens
	for _, session := range m.sessions {
		session.resizeAllScreens(w, max(h-tabBarRows, 0))
	}
}
