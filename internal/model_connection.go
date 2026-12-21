package internal

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/google/uuid"
	"github.com/jhalter/hotline"
)

// handlerRegistrar is what registerHandlers registers transaction handlers with: a session's
// *hotline.Client, or a recorder in tests.
type handlerRegistrar interface {
	HandleFunc(hotline.TranType, hotline.ClientHandler)
}

// registerSessionHandlers registers all transaction handlers for a session's client
func (m *Model) registerSessionHandlers(session *ServerSession) {
	m.registerHandlers(session.hlClient, session.ID)
}

// registerHandlers registers all transaction handlers for the session sid with c.
func (m *Model) registerHandlers(c handlerRegistrar, sid string) {

	c.HandleFunc(hotline.TranAgreed, m.makeSessionHandler(sid, m.HandleTranAgreed))
	c.HandleFunc(hotline.TranChatMsg, m.makeSessionHandler(sid, m.HandleClientChatMsg))
	c.HandleFunc(hotline.TranDownloadBanner, m.makeSessionHandler(sid, m.HandleDownloadBanner))
	c.HandleFunc(hotline.TranDownloadFile, m.makeSessionHandler(sid, m.HandleDownloadFile))
	c.HandleFunc(hotline.TranServerBanner, m.makeSessionHandler(sid, m.HandleServerBanner))
	c.HandleFunc(hotline.TranDownloadInfo, m.makeSessionHandler(sid, m.HandleDownloadInfo))
	c.HandleFunc(hotline.TranDownloadFldr, m.makeSessionHandler(sid, m.HandleDownloadFolder))
	c.HandleFunc(hotline.TranGetClientInfoText, m.makeSessionHandler(sid, m.HandleGetClientInfoText))
	c.HandleFunc(hotline.TranGetFileInfo, m.makeSessionHandler(sid, m.HandleGetFileInfo))
	c.HandleFunc(hotline.TranGetFileNameList, m.makeSessionHandler(sid, m.HandleGetFileNameList))
	c.HandleFunc(hotline.TranGetMsgs, m.makeSessionHandler(sid, m.TranGetMsgs))
	c.HandleFunc(hotline.TranGetNewsArtData, m.makeSessionHandler(sid, m.HandleGetNewsArtData))
	c.HandleFunc(hotline.TranGetNewsArtNameList, m.makeSessionHandler(sid, m.HandleGetNewsArtNameList))
	c.HandleFunc(hotline.TranGetNewsCatNameList, m.makeSessionHandler(sid, m.HandleGetNewsCatNameList))
	c.HandleFunc(hotline.TranGetUserNameList, m.makeSessionHandler(sid, m.HandleClientGetUserNameList))
	c.HandleFunc(hotline.TranKeepAlive, m.makeSessionHandler(sid, m.HandleKeepAlive))
	c.HandleFunc(hotline.TranListUsers, m.makeSessionHandler(sid, m.HandleListUsers))
	c.HandleFunc(hotline.TranNewMsg, m.makeSessionHandler(sid, m.HandleNewMsg))
	c.HandleFunc(hotline.TranNewNewsCat, m.makeSessionHandler(sid, m.HandleNewNewsCat))
	c.HandleFunc(hotline.TranNewNewsFldr, m.makeSessionHandler(sid, m.HandleNewNewsFldr))
	c.HandleFunc(hotline.TranNotifyChangeUser, m.makeSessionHandler(sid, m.HandleNotifyChangeUser))
	c.HandleFunc(hotline.TranInviteNewChat, m.makeSessionHandler(sid, m.HandleInviteNewChat))
	c.HandleFunc(hotline.TranInviteToChat, m.makeSessionHandler(sid, m.HandleInviteToChat))
	c.HandleFunc(hotline.TranJoinChat, m.makeSessionHandler(sid, m.HandleJoinChat))
	c.HandleFunc(hotline.TranNotifyChatChangeUser, m.makeSessionHandler(sid, m.HandleNotifyChatChangeUser))
	c.HandleFunc(hotline.TranNotifyChatDeleteUser, m.makeSessionHandler(sid, m.HandleNotifyChatDeleteUser))
	c.HandleFunc(hotline.TranNotifyChatSubject, m.makeSessionHandler(sid, m.HandleNotifyChatSubject))
	c.HandleFunc(hotline.TranNotifyDeleteUser, m.makeSessionHandler(sid, m.HandleNotifyDeleteUser))
	c.HandleFunc(hotline.TranPostNewsArt, m.makeSessionHandler(sid, m.HandlePostNewsArt))
	c.HandleFunc(hotline.TranServerMsg, m.makeSessionHandler(sid, m.HandleTranServerMsg))
	c.HandleFunc(hotline.TranShowAgreement, m.makeSessionHandler(sid, m.HandleClientTranShowAgreement))
	c.HandleFunc(hotline.TranUploadFile, m.makeSessionHandler(sid, m.HandleUploadFile))
	c.HandleFunc(hotline.TranUploadFldr, m.makeSessionHandler(sid, m.HandleUploadFolder))
	c.HandleFunc(hotline.TranUserAccess, m.makeSessionHandler(sid, m.HandleClientTranUserAccess))
}

// makeSessionHandler wraps a transaction handler to include session context
// The handler will receive the session ID in the context
func (m *Model) makeSessionHandler(sessionID string, handler func(context.Context, *hotline.Client, *hotline.Transaction) ([]hotline.Transaction, error)) func(context.Context, *hotline.Client, *hotline.Transaction) ([]hotline.Transaction, error) {
	return func(ctx context.Context, c *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
		// Store session ID in context for handlers to access
		ctx = context.WithValue(ctx, sessionIDKey, sessionID)
		return handler(ctx, c, t)
	}
}

// sessionIDKey is the context key for session ID
type sessionIDKeyType struct{}

var sessionIDKey = sessionIDKeyType{}

// getSessionIDFromContext extracts the session ID from context
func getSessionIDFromContext(ctx context.Context) string {
	if id, ok := ctx.Value(sessionIDKey).(string); ok {
		return id
	}
	return ""
}

type serverConnectionRequest struct {
	displayName string
	addr        string
	login       string
	password    string
	useTLS      bool
	username    string
	icon        []byte
	// reached, if set, is called once the server is reached, before the
	// login.
	reached func()
}

// connectServer dials the server, completes the Hotline handshake and logs
// in, giving up when ctx is cancelled or its deadline passes. It does not
// mutate Model; Model.Update installs the resulting session.
func (m *Model) connectServer(ctx context.Context, request serverConnectionRequest, dial dialContextFunc) serverConnectionAttemptMsg {
	addr := request.addr

	// Append default port to address if no port supplied
	if len(strings.Split(addr, ":")) == 1 {
		if request.useTLS {
			addr += ":5600"
		} else {
			addr += ":5500"
		}
	}

	// Create new session
	session := &ServerSession{
		ID:               uuid.New().String(),
		DisplayName:      request.displayName,
		Address:          addr,
		useTLS:           request.useTLS,
		login:            request.login,
		password:         request.password,
		loginName:        request.username,
		loginIcon:        append([]byte(nil), request.icon...),
		screenHistory:    []Screen{ScreenServerUI},
		pendingDownloads: make(map[uint32]string),
		pendingUploads:   make(map[uint32]string),
	}

	conn, err := dial(ctx, "tcp", addr)
	if err != nil {
		return serverConnectionAttemptMsg{err: connectAttemptError(ctx, "connecting", err)}
	}
	if request.useTLS {
		tlsConn := tls.Client(conn, &tls.Config{InsecureSkipVerify: true})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return serverConnectionAttemptMsg{err: connectAttemptError(ctx, "TLS connection", err)}
		}
		conn = tlsConn
	}
	setTCPKeepalive(conn)
	if request.reached != nil {
		request.reached()
	}
	session.noteTraffic(time.Now())
	// The session sends its own keepalives when the connection goes quiet
	// (keepalive.go), so it counts the traffic that crosses the connection.
	client, err := hotline.NewClient(ctx, trafficConn{Conn: conn, session: session}, hotline.Config{
		Login:    request.login,
		Password: request.password,
		Username: request.username,
		IconID:   iconID(request.icon),
		Logger:   m.logger,
	})
	if err != nil {
		_ = conn.Close()
		var refused *hotline.ReplyError
		if errors.As(err, &refused) {
			return serverConnectionAttemptMsg{err: loginRefusedError(refused)}
		}
		return serverConnectionAttemptMsg{err: connectAttemptError(ctx, "login", err)}
	}
	session.hlClient = client
	session.connectionCtx, session.connectionCtxCancel = context.WithCancel(context.Background())
	m.registerSessionHandlers(session)

	return serverConnectionAttemptMsg{session: session}
}

// iconID is the icon number in a 2-byte icon field, or 0 if the field is malformed.
func iconID(icon []byte) uint16 {
	if len(icon) != 2 {
		return 0
	}
	return binary.BigEndian.Uint16(icon)
}

// loginRefusedError describes a login the server refused, in the server's
// words when it gives them.
func loginRefusedError(refused *hotline.ReplyError) error {
	if text := hotlineText([]byte(refused.Text)); text != "" {
		return fmt.Errorf("login refused: %s", text)
	}
	return errors.New("login refused")
}

// errConnectCancelled reports an attempt the user cancelled.
var errConnectCancelled = errors.New("connection cancelled")

// connectAttemptError describes a failed step of a connection attempt,
// preferring the attempt's own timeout or cancellation over the low-level
// error it caused.
func connectAttemptError(ctx context.Context, step string, err error) error {
	switch {
	// The connection's deadline matches ctx's and can expire first.
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded):
		return fmt.Errorf("timed out after %s (%s)", connectTimeout, step)
	case errors.Is(ctx.Err(), context.Canceled):
		return errConnectCancelled
	default:
		return fmt.Errorf("%s error: %w", step, err)
	}
}

// waitForSessionDisconnect runs the blocking transaction loop as a Bubble Tea
// command. It returns a message and never mutates Model directly.
func (m *Model) waitForSessionDisconnect(sessionID string, client *hotline.Client, connectionCtx context.Context) tea.Cmd {
	return func() tea.Msg {
		err := client.Serve(connectionCtx)
		m.logger.Error("Transaction scanning failed", "err", err, "sessionID", sessionID)
		return disconnectSessionMsg{sessionID: sessionID}
	}
}
