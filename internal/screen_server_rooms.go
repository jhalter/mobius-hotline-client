package internal

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/mobius-hotline-client/internal/style"
	"github.com/jhalter/mobius/hotline"
)

// Messages sent from ServerScreen to parent about private chats.

// ServerStartPrivateChatMsg asks to start a private chat with a user.
type ServerStartPrivateChatMsg struct {
	TargetUserID [2]byte
}

// ServerLeavePrivateChatMsg asks to leave a private chat.
type ServerLeavePrivateChatMsg struct {
	ChatID hotline.ChatID
}

// ServerOpenChatInviteMsg asks to pick a user to invite into a private chat.
type ServerOpenChatInviteMsg struct {
	ChatID hotline.ChatID
}

// ServerOpenChatSubjectMsg asks to change a private chat's subject.
type ServerOpenChatSubjectMsg struct {
	ChatID hotline.ChatID
}

// publicRoomLabel names the public chat in the room strip.
const publicRoomLabel = "Public"

// maxRoomLabelWidth is the most columns a room's name takes in the strip.
const maxRoomLabelWidth = 24

// chatRoom is one conversation shown in the server screen's chat pane: the
// public chat, or a private chat. Only the active room's log is rendered
// into the chat viewport; the others keep their place for when they return.
type chatRoom struct {
	id      hotline.ChatID // zero for the public chat
	label   string
	members []hotline.User // members of a private chat; the public chat uses the user list

	messages []string    // text of each entry, styled when the chat is rebuilt
	kinds    []chatKind  // how each entry is drawn
	times    []time.Time // arrival time of each entry
	unread   int         // entries received while scrolled back or out of view

	// Saved while another room is shown.
	draft    string
	yOffset  int
	atBottom bool
}

// isPrivate reports whether the room is a private chat.
func (r *chatRoom) isPrivate() bool {
	return r.id != hotline.ChatID{}
}

// roomRegion is the column span of one room's tab in the room strip.
type roomRegion struct {
	start, end int
	index      int
}

// room is the room shown in the chat pane.
func (s *ServerScreen) room() *chatRoom {
	if s.activeRoom < 0 || s.activeRoom >= len(s.rooms) {
		s.activeRoom = 0
	}
	return s.rooms[s.activeRoom]
}

// publicRoom is the server's public chat.
func (s *ServerScreen) publicRoom() *chatRoom {
	return s.rooms[0]
}

// roomIndex returns the index of the room with the given chat ID, or -1.
func (s *ServerScreen) roomIndex(id hotline.ChatID) int {
	for i, room := range s.rooms {
		if room.id == id {
			return i
		}
	}
	return -1
}

// ActiveChatID is the chat ID of the room on screen; zero for public chat.
func (s *ServerScreen) ActiveChatID() hotline.ChatID {
	return s.room().id
}

// visibleUsers is the list the user pane shows: the active private chat's
// members, or everyone on the server.
func (s *ServerScreen) visibleUsers() []hotline.User {
	if room := s.room(); room.isPrivate() {
		return room.members
	}
	return s.userList
}

// AddPrivateRoom adds a room for a private chat, or updates the one already
// there, and returns its index.
func (s *ServerScreen) AddPrivateRoom(id hotline.ChatID, label string, members []hotline.User) int {
	if i := s.roomIndex(id); i >= 0 {
		s.rooms[i].label = label
		s.SetRoomMembers(id, members)
		return i
	}
	s.rooms = append(s.rooms, &chatRoom{id: id, label: label, members: members, atBottom: true})
	s.syncRoomKeys()
	s.layout() // the room strip may have just appeared
	return len(s.rooms) - 1
}

// RemoveRoom takes a private chat's room away, showing the public chat if
// it was on screen.
func (s *ServerScreen) RemoveRoom(id hotline.ChatID) {
	i := s.roomIndex(id)
	if i <= 0 {
		return
	}
	wasActive := i == s.activeRoom
	s.rooms = append(s.rooms[:i], s.rooms[i+1:]...)
	switch {
	case wasActive:
		s.activeRoom = 0
		s.loadRoom()
	case i < s.activeRoom:
		s.activeRoom--
	}
	s.syncRoomKeys()
	s.layout() // the room strip may have just gone
}

// SetRoomMembers replaces a private chat's member list.
func (s *ServerScreen) SetRoomMembers(id hotline.ChatID, members []hotline.User) {
	i := s.roomIndex(id)
	if i <= 0 {
		return
	}
	s.rooms[i].members = members
	if i == s.activeRoom {
		s.clampSelection()
		s.refreshUserList()
	}
}

// SetRoomLabel renames a private chat's room.
func (s *ServerScreen) SetRoomLabel(id hotline.ChatID, label string) {
	if i := s.roomIndex(id); i > 0 {
		s.rooms[i].label = label
	}
}

// SwitchToRoom shows the room with the given chat ID.
func (s *ServerScreen) SwitchToRoom(id hotline.ChatID) {
	if i := s.roomIndex(id); i >= 0 {
		s.switchRoom(i)
	}
}

// switchRoom shows the room at index i, keeping the place and unsent text
// of the room it leaves.
func (s *ServerScreen) switchRoom(i int) {
	if i < 0 || i >= len(s.rooms) || i == s.activeRoom {
		return
	}
	s.saveRoom()
	s.activeRoom = i
	s.loadRoom()
	s.syncRoomKeys()
}

// saveRoom keeps the active room's unsent text and scroll position.
func (s *ServerScreen) saveRoom() {
	room := s.room()
	room.draft = s.chatInput.Value()
	room.atBottom = s.chatViewport.AtBottom()
	room.yOffset = s.chatViewport.YOffset()
}

// loadRoom puts the active room on screen where it was left.
func (s *ServerScreen) loadRoom() {
	room := s.room()
	s.chatInput.SetValue(room.draft)
	s.chatInput.CursorEnd()
	s.clampSelection()
	s.refreshUserList()
	s.rebuildChatContent()
	if room.atBottom {
		s.chatViewport.GotoBottom()
	} else {
		s.chatViewport.SetYOffset(room.yOffset)
	}
	s.syncScrollback()
}

// clampSelection keeps the selected user within the user pane's list.
func (s *ServerScreen) clampSelection() {
	users := s.visibleUsers()
	if s.selectedUserIdx >= len(users) {
		s.selectedUserIdx = len(users) - 1
	}
	if s.selectedUserIdx < 0 {
		s.selectedUserIdx = 0
	}
}

// syncRoomKeys enables the private-chat keys that apply to the room shown.
func (s *ServerScreen) syncRoomKeys() {
	private := s.room().isPrivate()
	s.keys.NextRoom.SetEnabled(len(s.rooms) > 1)
	s.keys.LeaveRoom.SetEnabled(private)
	s.keys.StartChat.SetEnabled(s.canOpenChat)
	s.keys.InviteToChat.SetEnabled(private && s.canOpenChat)
	s.keys.ChatSubject.SetEnabled(private)
}

// roomStripRows is the height of the room strip across the top of the
// screen: shown only while there is a private chat to switch to.
func (s *ServerScreen) roomStripRows() int {
	if len(s.rooms) > 1 {
		return 1
	}
	return 0
}

// roomStrip renders the room strip, width columns wide, and the span of
// each room's tab.
func (s *ServerScreen) roomStrip(width int) (string, []roomRegion) {
	if s.roomStripRows() == 0 {
		return "", nil
	}
	theme := style.CurrentTheme
	activeStyle := lipgloss.NewStyle().Bold(true).Underline(true).Foreground(theme.Accent)
	inactiveStyle := lipgloss.NewStyle().Foreground(theme.TextMuted)
	unreadStyle := lipgloss.NewStyle().Bold(true).Foreground(theme.Highlight)

	var b strings.Builder
	var regions []roomRegion
	x := 1
	b.WriteString(" ")
	for i, room := range s.rooms {
		if i > 0 {
			b.WriteString(inactiveStyle.Render(" │ "))
			x += 3
		}
		label := room.label
		if !room.isPrivate() {
			label = publicRoomLabel
		} else if label == "" {
			label = "Private chat"
		}
		label = ansi.Truncate(label, maxRoomLabelWidth, "…")
		var tab string
		if i == s.activeRoom {
			tab = activeStyle.Render(label)
		} else {
			tab = inactiveStyle.Render(label)
			if room.unread > 0 {
				tab += unreadStyle.Render(fmt.Sprintf(" ●%d", room.unread))
			}
		}
		w := lipgloss.Width(tab)
		regions = append(regions, roomRegion{start: x, end: x + w, index: i})
		b.WriteString(tab)
		x += w
	}
	return ansi.Truncate(b.String(), width, "…"), regions
}

// roomAt returns the room whose tab is under column x of the room strip.
func (s *ServerScreen) roomAt(x int) (int, bool) {
	_, regions := s.roomStrip(s.width)
	for _, region := range regions {
		if x >= region.start && x < region.end {
			return region.index, true
		}
	}
	return 0, false
}

// AddRoomEntry adds an entry to a room's chat. A room off screen counts it
// as unread. It reports whether the room exists.
func (s *ServerScreen) AddRoomEntry(id hotline.ChatID, text string, kind chatKind) bool {
	i := s.roomIndex(id)
	if i < 0 {
		return false
	}
	if i == s.activeRoom {
		s.appendToActiveRoom(text, kind)
		return true
	}
	room := s.rooms[i]
	room.messages = append(room.messages, text)
	room.kinds = append(room.kinds, kind)
	room.times = append(room.times, s.model.now)
	room.unread++
	return true
}

// handleRoomKeys handles the private-chat keys. ok is false for any other
// key.
func (s *ServerScreen) handleRoomKeys(msg tea.KeyPressMsg) (cmd tea.Cmd, ok bool) {
	room := s.room()
	users := s.visibleUsers()
	selected := s.focusOnUserList && s.selectedUserIdx >= 0 && s.selectedUserIdx < len(users)
	switch msg.String() {
	case "ctrl+o":
		if len(s.rooms) > 1 {
			s.switchRoom((s.activeRoom + 1) % len(s.rooms))
		}
		return nil, true
	case "ctrl+x":
		if room.isPrivate() {
			id := room.id
			return func() tea.Msg { return ServerLeavePrivateChatMsg{ChatID: id} }, true
		}
		return nil, true
	case "c":
		if selected && s.keys.StartChat.Enabled() {
			target := users[s.selectedUserIdx].ID
			return func() tea.Msg { return ServerStartPrivateChatMsg{TargetUserID: target} }, true
		}
	case "a":
		if s.focusOnUserList && s.keys.InviteToChat.Enabled() {
			id := room.id
			return func() tea.Msg { return ServerOpenChatInviteMsg{ChatID: id} }, true
		}
	case "s":
		if s.focusOnUserList && s.keys.ChatSubject.Enabled() {
			id := room.id
			return func() tea.Msg { return ServerOpenChatSubjectMsg{ChatID: id} }, true
		}
	}
	return nil, false
}
