package internal

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/jhalter/hotline"
)

// MaxSessions is the maximum number of concurrent server connections
const MaxSessions = 10

// ServerSession encapsulates all state for a single server connection
type ServerSession struct {
	// Identity
	ID          string // UUID for session identification
	DisplayName string // Server name for tab display
	Address     string // Connection address

	// Hotline client
	hlClient *hotline.Client
	useTLS   bool // The session, and so its file transfers, use TLS
	encoding textEncoding
	// The account the session logged in with, kept so the server can be
	// rejoined the next time the app starts; see LastServers.
	login    string
	password string

	// Connection lifecycle
	background          bool // it joined without the user waiting for it, in a rejoin
	connectionCtx       context.Context
	connectionCtxCancel context.CancelFunc
	clientDisconnecting bool
	// disconnectMessage is what the server said as it disconnected us, or
	// empty if it has not.
	disconnectMessage string
	// offline is set once the connection has dropped, and connection counts
	// the times the session has reconnected; see reconnect.go.
	offline    bool
	connection int
	// reconnectWait is the ID of the wait for the next automatic try to
	// reconnect, or 0 when none is due. reconnectTries counts those tries
	// since the connection was last steady, which it is once it has lasted
	// from resumedAt for steadyConnection. reconnectProblem is why the last
	// try failed.
	reconnectWait    uint64
	reconnectTries   int
	resumedAt        time.Time
	reconnectProblem string

	// Transactions waiting to be written, in order, and whether a write
	// command is in flight; see queueSend.
	outbox        []outboundTransaction
	outboxSending bool

	// Server state
	serverName      string
	userList        []hotline.User
	userAccess      hotline.AccessBitmap
	privateMessages []PrivateMessage

	// The name and icon the server knows us by: the ones the session logged
	// in with, until they are changed in Settings or with /nick. Updating our user info
	// sends both, and the server takes the name as given.
	loginName string
	loginIcon []byte
	// legacyLogin is set for servers that use the 1.2.3 login flow. They
	// let us in at the login and do not know TranAgreed, so our name and
	// icon follow the login and accepting their agreement sends nothing.
	legacyLogin bool
	// awaitingUserList is set from a 1.2.3 login until the first user list.
	// Such a server announces us to ourselves in between, without saying that
	// it is us.
	awaitingUserList bool
	// holdUntilAgreed is set from the login until a 1.5+ server has accepted
	// TranAgreed. The outbox keeps everything else until then: the original
	// servers close the connection if anything comes before TranAgreed.
	holdUntilAgreed bool
	// agreementSeen is set once the server has sent its agreement, or word
	// that there is none.
	agreementSeen bool
	// serverVersion is the version the server gave in its login reply, or
	// legacyServerVersion if it gave none. It decides whether keepalives
	// are sent.
	serverVersion uint16
	// lastTraffic is when anything last crossed the connection either way,
	// in Unix nanoseconds; see trafficConn. It is written by the connection's
	// reads and writes, off the update loop.
	lastTraffic atomic.Int64

	// Private chats we are in, in the order we entered them; see
	// private_chat.go.
	privateChats []*privateChat
	// Our own user ID, once a server reply has told us.
	selfID      hotline.ClientID
	selfIDKnown bool
	// Invitations waiting for the user to join or decline, oldest first.
	chatInvites []chatInvite
	// Join requests waiting for the server, by transaction ID, and the chat
	// each asked to join: the reply does not name it.
	pendingChatJoins map[uint32]hotline.ChatID
	// New-chat invitations waiting for the server, by transaction ID, and
	// the name of the user invited.
	pendingChatInvites map[uint32]string

	// Agreement state is session-owned even though only one global modal can be
	// presented at a time.
	pendingAgreement      string
	hasPendingAgreement   bool
	pendingAgreementToken uint64
	agreementSubmitting   bool
	deferredModals        []deferredGlobalModal

	// Per-session screen stack
	screenHistory []Screen

	// Per-session screens (server-specific)
	serverScreen           *ServerScreen
	newsScreen             *NewsScreen
	newsArticlePostScreen  *NewsArticlePostScreen
	newsArticleViewScreen  *NewsArticleViewScreen
	newsBundleFormScreen   *NewsBundleFormScreen
	newsCategoryFormScreen *NewsCategoryFormScreen
	legacyNewsPostScreen   *LegacyNewsPostScreen
	accountsScreen         *AccountsScreen
	accountEditScreen      *AccountEditScreen
	filesScreen            *FilesScreen
	messageBoardScreen     *MessageBoardScreen
	composeMessageScreen   *ComposeMessageScreen
	quickviewScreen        *QuickviewScreen
	chatInviteScreen       *ChatInviteScreen
	chatSubjectScreen      *ChatSubjectScreen

	// File transfer state (per-session)
	pendingDownloads map[uint32]string // transaction ID -> task ID
	pendingUploads   map[uint32]string // transaction ID -> task ID
	// Downloads waiting in the server's queue, by reference number, and
	// their task IDs; see transfer_queue.go.
	queuedDownloads map[[4]byte]string

	// Requests that fill in a panel, by transaction ID; see panels.go. The
	// files and the news move to a folder or path only when its list arrives,
	// so a refused request leaves them where they were.
	panelRequests map[uint32]panelRequest

	// The news article asked for last.
	pendingArticle articleRequest

	// Changes the server has yet to accept or refuse, by transaction ID; see
	// submissions.go.
	submissions map[uint32]submission

	// Quickview requests waiting for the server, by transaction ID, and the
	// number of the latest one.
	pendingQuickviews map[uint32]quickviewRequest
	quickviewSeq      uint64

	// Activity indicator for tab display
	hasUnreadActivity bool
	// calledFor marks activity meant for us: a mention, a private message or
	// an invitation.
	calledFor bool
}

// CurrentScreen returns the current screen for this session
// tabName is the name the session goes by in its tab and in messages: its
// display name, or its address when it has none. The name can come from a
// tracker listing, so it is made safe for the terminal: it also ends up in
// the window title, where a BEL or newline would end the title sequence.
func (s *ServerSession) tabName() string {
	if s.DisplayName != "" {
		return singleLineText(s.DisplayName)
	}
	return singleLineText(s.Address)
}

func (s *ServerSession) CurrentScreen() Screen {
	if len(s.screenHistory) == 0 {
		return ScreenServerUI
	}
	return s.screenHistory[len(s.screenHistory)-1]
}

// PreviousScreen returns the previous screen for this session
func (s *ServerSession) PreviousScreen() Screen {
	if len(s.screenHistory) < 2 {
		return ScreenServerUI
	}
	return s.screenHistory[len(s.screenHistory)-2]
}

// PushScreen adds a new screen to this session's history
func (s *ServerSession) PushScreen(screen Screen) {
	s.screenHistory = append(s.screenHistory, screen)
}

// PopScreen removes current screen and returns to previous
func (s *ServerSession) PopScreen() Screen {
	if len(s.screenHistory) <= 1 {
		s.screenHistory = []Screen{ScreenServerUI}
		return ScreenServerUI
	}
	s.screenHistory = s.screenHistory[:len(s.screenHistory)-1]
	return s.screenHistory[len(s.screenHistory)-1]
}

// ReplaceScreen replaces the current screen without adding to history
func (s *ServerSession) ReplaceScreen(screen Screen) {
	if len(s.screenHistory) == 0 {
		s.screenHistory = []Screen{screen}
	} else {
		s.screenHistory[len(s.screenHistory)-1] = screen
	}
}

// NavigateTo clears history and jumps to a screen
func (s *ServerSession) NavigateTo(screen Screen) {
	s.screenHistory = []Screen{screen}
}

// currentScreenModel returns the current screen as a ScreenModel interface
func (s *ServerSession) currentScreenModel() ScreenModel {
	return sessionScreenModel(s, s.CurrentScreen())
}

// resizeAllScreens resizes all session-specific screens
func (s *ServerSession) resizeAllScreens(w, h int) {
	resizeSessionScreens(s, w, h)
}

// Disconnect cleans up the session connection. It closes the connection
// itself, so Update uses detach instead; Disconnect is for commands handling
// sessions the model never installed.
func (s *ServerSession) Disconnect() {
	if client := s.detach(); client != nil {
		_ = client.Close()
	}
}

// newRequestID returns the ID for a request whose reply the session must
// recognize, so that it can be recorded before the request is sent.
func (s *ServerSession) newRequestID() uint32 {
	return s.hlClient.NextID()
}

// detach marks the session as disconnecting by the client and cancels its
// context, returning the client whose connection still needs closing.
func (s *ServerSession) detach() *hotline.Client {
	s.clientDisconnecting = true
	if s.connectionCtxCancel != nil {
		s.connectionCtxCancel()
		s.connectionCtxCancel = nil
	}
	s.connectionCtx = nil
	return s.hlClient
}
