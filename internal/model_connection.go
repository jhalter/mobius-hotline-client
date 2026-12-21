package internal

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/google/uuid"
	"github.com/jhalter/mobius/hotline"
)

// registerSessionHandlers registers all transaction handlers for a session's client
func (m *Model) registerSessionHandlers(session *ServerSession) {
	c := session.hlClient
	sid := session.ID

	c.HandleFunc(hotline.TranAgreed, m.makeSessionHandler(sid, m.HandleTranAgreed))
	c.HandleFunc(hotline.TranChatMsg, m.makeSessionHandler(sid, m.HandleClientChatMsg))
	c.HandleFunc(hotline.TranDownloadBanner, m.makeSessionHandler(sid, m.HandleDownloadBanner))
	c.HandleFunc(hotline.TranDownloadFile, m.makeSessionHandler(sid, m.HandleDownloadFile))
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
	c.HandleFunc(hotline.TranLogin, m.makeSessionHandler(sid, m.HandleClientTranLogin))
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
}

// connectServer dials the server, completes the Hotline handshake and sends
// the login, giving up when ctx is cancelled or its deadline passes. It does
// not mutate Model; Model.Update installs the resulting session.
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
		hlClient:         hotline.NewClient(request.username, newTransactionLogger(m.logger)),
		useTLS:           request.useTLS,
		login:            request.login,
		password:         request.password,
		loginName:        request.username,
		loginIcon:        append([]byte(nil), request.icon...),
		screenHistory:    []Screen{ScreenServerUI},
		pendingDownloads: make(map[[4]byte]string),
		pendingUploads:   make(map[[4]byte]string),
	}

	// Create cancellable context for this connection
	session.connectionCtx, session.connectionCtxCancel = context.WithCancel(context.Background())
	session.clientDisconnecting = false

	// Register transaction handlers for this session
	m.registerSessionHandlers(session)

	conn, err := dial(ctx, "tcp", addr)
	if err != nil {
		session.connectionCtxCancel()
		return serverConnectionAttemptMsg{err: connectAttemptError(ctx, "connecting", err)}
	}
	if request.useTLS {
		tlsConn := tls.Client(conn, &tls.Config{InsecureSkipVerify: true})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			session.connectionCtxCancel()
			return serverConnectionAttemptMsg{err: connectAttemptError(ctx, "TLS connection", err)}
		}
		conn = tlsConn
	}
	setTCPKeepalive(conn)
	session.noteTraffic(time.Now())
	session.hlClient.Connection = trafficConn{Conn: conn, session: session}

	if err := loginToServer(ctx, session.hlClient, request); err != nil {
		_ = conn.Close()
		session.connectionCtxCancel()
		return serverConnectionAttemptMsg{err: err}
	}

	return serverConnectionAttemptMsg{session: session}
}

// loginToServer performs the Hotline handshake and sends the login on the
// client's connection. The connection's deadline follows ctx, and cancelling
// ctx closes the connection so a silent server can't hold the attempt open.
func loginToServer(ctx context.Context, client *hotline.Client, request serverConnectionRequest) error {
	conn := client.Connection
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })

	err := client.Handshake()
	if err != nil {
		err = connectAttemptError(ctx, "handshake", err)
	} else if err = client.Send(
		hotline.NewTransaction(
			hotline.TranLogin, [2]byte{0, 0},
			hotline.NewField(hotline.FieldUserName, []byte(request.username)),
			hotline.NewField(hotline.FieldUserIconID, request.icon),
			hotline.NewField(hotline.FieldUserLogin, hotline.EncodeString([]byte(request.login))),
			hotline.NewField(hotline.FieldUserPassword, hotline.EncodeString([]byte(request.password))),
		),
	); err != nil {
		err = connectAttemptError(ctx, "login", err)
	}

	if !stop() {
		// ctx ended first and its AfterFunc closed the connection.
		return connectAttemptError(ctx, "connecting", context.Cause(ctx))
	}
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Time{})
	return nil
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
		err := readSessionTransactions(connectionCtx, client)
		m.logger.Error("Transaction scanning failed", "err", err, "sessionID", sessionID)
		return disconnectSessionMsg{sessionID: sessionID}
	}
}
