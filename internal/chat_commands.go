package internal

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Commands the chat line understands. Other text that starts with a slash is
// sent as it is.
const (
	actionCommand = "/me"
	nickCommand   = "/nick"
)

// ServerSetNameMsg asks to change the user's name, as Settings does.
type ServerSetNameMsg struct {
	Name string
}

// cutChatCommand splits a line of chat into the command that starts it, in
// lower case, and the text after it. A line that isn't one of our commands
// returns an empty command.
func cutChatCommand(line string) (command, arg string) {
	word, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
	switch word = strings.ToLower(word); word {
	case actionCommand, nickCommand:
		return word, strings.TrimSpace(rest)
	}
	return "", ""
}

// submitChat sends the line in the chat input, or does what it says if it is
// a command. A line that can't be used stays in the input.
func (s *ServerScreen) submitChat() tea.Cmd {
	text := s.chatInput.Value()
	if text == "" {
		return nil
	}
	command, arg := cutChatCommand(text)
	switch {
	case command == nickCommand && arg == "":
		s.setChatError("Type a name after /nick")
		return nil
	case command == nickCommand:
		s.setChatError("")
		s.chatInput.SetValue("")
		return func() tea.Msg { return ServerSetNameMsg{Name: arg} }
	case s.room().ended:
		return func() tea.Msg { return chatEndedMsg{} }
	case command == actionCommand && arg == "":
		s.setChatError("Type an action after /me, such as /me waves")
		return nil
	}

	msg := ServerSendChatMsg{Text: text, ChatID: s.room().id}
	if command == actionCommand {
		msg.Text, msg.Action = arg, true
	}
	s.setChatError("")
	s.chatInput.SetValue("")
	return func() tea.Msg { return msg }
}

// setChatError shows an error under the chat input, or none for "".
func (s *ServerScreen) setChatError(text string) {
	if s.chatError == text {
		return
	}
	s.chatError = text
	s.layout() // the error takes a line from the chat
}

// typed is the message as the user typed it, to put back in the input when
// it can't be sent.
func (msg ServerSendChatMsg) typed() string {
	if msg.Action {
		return actionCommand + " " + msg.Text
	}
	return msg.Text
}

// handleServerSetNameMsg saves a new name and tells the servers we are on.
func (m *Model) handleServerSetNameMsg(msg tea.Msg) (tea.Model, tea.Cmd) {
	name := strings.TrimSpace(msg.(ServerSetNameMsg).Name)
	if name == "" {
		return m, nil
	}
	if name == m.prefs.Username && !m.preferencesSavePending() {
		return m, m.pushToast(toastInfo, "Your name is already "+name)
	}
	var old Settings
	return m, m.savePreferencesThen(preferencesSaveRequest{
		failure: "Failed to save your name",
		apply: func(settings Settings) (Settings, bool) {
			old = settings
			settings.Username = name
			return settings, settings.Username != old.Username
		},
		onSaved: func() tea.Cmd {
			return tea.Batch(m.sendChangedUserInfo(old), m.pushToast(toastSuccess, "Your name is now "+name))
		},
	})
}
