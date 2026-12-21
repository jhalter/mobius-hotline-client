package internal

import (
	"strings"

	"github.com/jhalter/go-hotline"
)

// Limits on what a server can make the client hold. A hostile server could
// otherwise flood a session with invitations or chats.
const (
	maxPrivateChats      = 32
	maxPendingChatInvite = 16
	maxChatSubjectBytes  = 255
)

// privateChat is a private chat the session is in.
type privateChat struct {
	id      hotline.ChatID
	subject string
	members []hotline.User
}

// chatInvite is an invitation waiting for the user to join or decline.
type chatInvite struct {
	chatID   hotline.ChatID
	fromName string
	fromID   hotline.ClientID
}

// findPrivateChat returns the private chat with the given ID, or nil.
func (s *ServerSession) findPrivateChat(id hotline.ChatID) *privateChat {
	for _, chat := range s.privateChats {
		if chat.id == id {
			return chat
		}
	}
	return nil
}

// removePrivateChat forgets a private chat, reporting whether it was there.
func (s *ServerSession) removePrivateChat(id hotline.ChatID) bool {
	for i, chat := range s.privateChats {
		if chat.id == id {
			s.privateChats = append(s.privateChats[:i], s.privateChats[i+1:]...)
			return true
		}
	}
	return false
}

// hasChatInvite reports whether an invitation to the chat is waiting.
func (s *ServerSession) hasChatInvite(id hotline.ChatID) bool {
	for _, invite := range s.chatInvites {
		if invite.chatID == id {
			return true
		}
	}
	return false
}

// isSelf reports whether a chat member is us: by user ID once the server has
// told us ours, by the name we logged in with until then.
func (s *ServerSession) isSelf(u hotline.User) bool {
	if s.selfIDKnown {
		return u.ID == s.selfID
	}
	return s.loginName != "" && u.Name == s.loginName
}

// roomLabel names a private chat: its subject, else the other members, else
// a generic name.
func (s *ServerSession) roomLabel(chat *privateChat) string {
	if subject := strings.TrimSpace(chat.subject); subject != "" {
		return subject
	}
	var names []string
	skippedSelf := false
	for _, member := range chat.members {
		// Without our ID, a namesake would also match; skip only one.
		if !skippedSelf && s.isSelf(member) {
			skippedSelf = true
			continue
		}
		if name := strings.TrimSpace(member.Name); name != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return "Private chat"
	}
	return strings.Join(names, ", ")
}

// memberIndex returns the index of the member with the given ID, or -1.
func (c *privateChat) memberIndex(id hotline.ClientID) int {
	for i, member := range c.members {
		if member.ID == id {
			return i
		}
	}
	return -1
}
