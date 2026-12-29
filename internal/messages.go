package internal

import (
	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

// Internal message types for BubbleTea communication

// SessionMsg wraps any tea.Msg with the originating session ID
// Used to route messages from server connections to the correct session
type SessionMsg struct {
	SessionID string
	Msg       tea.Msg
}

// sessionScreenActionMsg binds a user action emitted by a session-owned screen
// to the session that produced it. This prevents a delayed command from being
// applied to another active session showing the same screen type.
type sessionScreenActionMsg struct {
	sessionID string
	msg       tea.Msg
}

// disconnectSessionMsg is sent when a specific session disconnects
type disconnectSessionMsg struct {
	sessionID string
}

// serverDisconnectMsg carries what a server said as it disconnected us. The
// session goes with the disconnectSessionMsg that follows.
type serverDisconnectMsg struct {
	text string
}

// chatMsg carries a line of chat. chatID is zero for the public chat and
// names the private chat the line belongs to otherwise.
type chatMsg struct {
	text   string
	chatID hotline.ChatID
}

// chatSendResultMsg restores a failed outbound chat message to the session
// screen that produced it. It is always carried inside SessionMsg.
type chatSendResultMsg struct {
	text   string
	chatID hotline.ChatID // the chat the message was for; zero for public chat
	err    error
}

type newNewsMsg struct{}

type userListMsg struct {
	users []hotline.User
}

type userInfoMsg struct {
	name string
	text string
}

// Keep account details and network addresses out of the debug log.
func (userInfoMsg) String() string { return "user info" }

type messageBoardMsg struct {
	txID uint32 // the request this answers
	text string
}

type errorMsg struct {
	text string
	// err, if set, is the cause of the error. It is logged, not shown.
	err error
}

type serverMsgMsg struct {
	from   string
	userID hotline.ClientID
	text   string
	time   string
	// refused is set when the text says that the user takes no private
	// messages, in answer to one we sent.
	refused bool
	// broadcast is set for a message to everyone on the server.
	broadcast bool
}

// PrivateMessage represents a pending private message in the stack
type PrivateMessage struct {
	From   string
	UserID hotline.ClientID
	Text   string
	Time   string

	Broadcast bool // sent to everyone on the server

	connection int // which of the session's connections UserID is from
}

type agreementMsg struct {
	text string
	// none is set when a 1.5+ server says this account has no agreement to
	// show: the client accepts without asking.
	none bool
}

// agreementSendResultMsg reports the local TranAgreed send result to the
// originating session without replacing its agreement modal.
type agreementSendResultMsg struct {
	token uint64
	err   error
}

type trackerListMsg struct {
	servers  []hotline.ServerRecord
	failures []trackerFailure // the trackers whose servers are missing
}

type serverConnectedMsg struct {
	sessionID string
	// legacyLogin reports a server that uses the 1.2.3 login flow; see
	// usesLegacyLogin.
	legacyLogin bool
	// serverVersion is the version in the login reply; see
	// loginServerVersion.
	serverVersion uint16
}

// serverReachedMsg reports that a connection attempt reached its server and
// is logging in.
type serverReachedMsg struct {
	attemptID uint64
}

// serverConnectionAttemptMsg is sent after joinServer() completes (success or failure)
type serverConnectionAttemptMsg struct {
	// attemptID is the connection attempt the result belongs to; results
	// for attempts that are no longer tracked are dropped.
	attemptID uint64
	session   *ServerSession
	err       error
}

// userChangedMsg carries a parsed user update from a connection worker. The
// enclosing SessionMsg identifies the session whose state must be updated.
type userChangedMsg struct {
	user hotline.User
}

// userDeletedMsg carries a parsed user removal from a connection worker.
type userDeletedMsg struct {
	userID hotline.ClientID
}

// userAccessMsg carries permissions parsed by a connection worker.
type userAccessMsg struct {
	access hotline.AccessBitmap
}

// agreedMsg signals that a session completed the agreement transaction.
type agreedMsg struct{}

// agreeRefusedMsg signals that the server refused TranAgreed.
type agreeRefusedMsg struct{}

// agreementOverdueMsg says that a 1.5+ server has had long enough since the
// login on client's connection to send its agreement.
type agreementOverdueMsg struct {
	client *hotline.Client
}

type filesMsg struct {
	txID  uint32 // the file list request this answers
	files []hotline.FileNameWithInfo
	sizes map[int]int64 // negotiated companion sizes by file list index
}

type taskProgressMsg struct {
	taskID string
	bytes  int64
	items  int // completed items of a folder transfer
}

type disconnectMsg struct {
}

type taskStatusMsg struct {
	taskID string
	status TaskStatus
	err    error
	path   string
}

// transferRequestResultMsg reports whether a download/upload request was sent.
// Pending-map and task mutations are applied by Model.Update.
type transferRequestResultMsg struct {
	sessionID string
	taskID    string
	txID      uint32
	upload    bool
	err       error
}

// fileUploadPreparedMsg contains immutable file metadata gathered by a worker.
// Model.Update creates the task and transaction after receiving this message.
type fileUploadPreparedMsg struct {
	sessionID string
	localPath string
	filePath  []string
	fileName  string
	fileSize  int64
	wireSize  int64 // full flattened object for negotiated uploads
	isFolder  bool
	items     []folderUploadItem // folder contents, parents before children
	resume    bool               // ask the server to go on from the part it has
	// listedName is the name that the server lists that part by.
	listedName string
	err        error
}

type downloadReplyMsg struct {
	txID         uint32
	refNum       [4]byte
	transferSize int64
	largeFiles   bool
	fileSize     int64
	exactSize    bool
	waitingCount uint32 // place in the server's queue; 0 to start now
}

type folderDownloadReplyMsg struct {
	txID         uint32
	refNum       [4]byte
	transferSize int64
	largeFiles   bool
	itemCount    int
	waitingCount uint32 // place in the server's queue; 0 to start now
}

// downloadInfoMsg reports a queued download's new place in the server's
// queue; at 0 it may start.
type downloadInfoMsg struct {
	refNum       [4]byte
	waitingCount uint32
}

// bannerLinkMsg carries the web page the server's banner links to, or ""
// for none.
type bannerLinkMsg struct {
	url string
}

// transferRejectedMsg reports that the server answered a transfer request with
// an error, so the pending task can be failed instead of waiting forever.
type transferRejectedMsg struct {
	txID uint32
	text string
}

type uploadReplyMsg struct {
	txID        uint32
	refNum      [4]byte
	large       bool
	digest      *hotline.PartialDigest
	emptyFolder bool
	resume      resumeOffsets // what the server already has of the file
}

type newsCategoriesMsg struct {
	txID       uint32 // the request this answers
	categories []newsItem
}

type newsArticlesMsg struct {
	txID     uint32 // the request this answers
	articles []newsArticleItem
}

type newsArticleDataMsg struct {
	txID    uint32 // the request this answers
	article hotline.NewsArticle
}

type fileInfoMsg struct {
	fileName          string
	fileTypeString    string
	fileCreatorString string
	fileType          hotline.FourCC
	createDate        hotline.FileTime
	modifyDate        hotline.FileTime
	comment           string
	fileSize          int64
	hasFileSize       bool // Differentiates files from folders
}

// Account management types

type accountListMsg struct {
	txID     uint32 // the request this answers
	accounts []accountItem
}

type accountItem struct {
	login   string
	name    string
	hasPass bool
	access  hotline.AccessBitmap
	index   int
}

// login is the account's login exactly as the server sent it, for requests
// back to the server; displayLogin is the form safe to show.
func (a accountItem) displayLogin() string { return singleLineText(decodeHotlineText([]byte(a.login))) }

func (a accountItem) FilterValue() string { return a.displayLogin() }
func (a accountItem) Title() string       { return a.displayLogin() }

// Cells renders the account as a table row: login, name, password.
func (a accountItem) Cells() []string {
	password := ""
	if a.hasPass {
		password = "••••"
	}
	return []string{a.displayLogin(), a.name, password}
}

func (a accountItem) Description() string {
	desc := a.name
	if a.hasPass {
		desc += " [password set]"
	}
	return desc
}

type selectedAccountData struct {
	login          string
	name           string
	originalAccess hotline.AccessBitmap
	hasPassword    bool
}

type accessBitInfo struct {
	bit  hotline.Access
	name string
}

// chatCreatedMsg reports the server's reply to our invitation to a new
// private chat: the chat's ID and our own user record as the server knows it.
type chatCreatedMsg struct {
	txID   uint32
	chatID hotline.ChatID
	self   hotline.User
}

// chatInviteMsg is an invitation from another user to join a private chat.
type chatInviteMsg struct {
	chatID   hotline.ChatID
	fromName string
	fromID   hotline.ClientID
}

// chatJoinedMsg is the server's reply to joining a private chat. The reply
// does not name the chat; txID identifies the join request it answers.
type chatJoinedMsg struct {
	txID    uint32
	subject string
	members []hotline.User
}

// chatRequestFailedMsg reports that the server refused a request to start
// or join a private chat, so its pending entry can be dropped.
type chatRequestFailedMsg struct {
	txID uint32
}

// chatMemberChangedMsg reports a user who joined a private chat, or whose
// details changed while in it.
type chatMemberChangedMsg struct {
	chatID hotline.ChatID
	user   hotline.User
}

// chatMemberLeftMsg reports a user who left a private chat.
type chatMemberLeftMsg struct {
	chatID hotline.ChatID
	userID hotline.ClientID
}

// chatSubjectMsg reports a private chat's new subject.
type chatSubjectMsg struct {
	chatID  hotline.ChatID
	subject string
}
