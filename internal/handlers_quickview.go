package internal

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/mobius/hotline"
)

// handleFilesQuickviewMsg opens a preview of a file and asks the server for
// it. The request is a download request that carries the file transfer
// options field, which asks for the file's data alone.
func (m *Model) handleFilesQuickviewMsg(msg FilesQuickviewMsg) tea.Cmd {
	session := m.activeSession()
	if session == nil {
		return nil
	}
	kind := quickviewKindFor(msg.FileName, msg.FileType)
	if kind == quickviewNone {
		return m.pushToast(toastInfo, "No quickview for this kind of file")
	}
	if kind == quickviewImage && msg.FileSize > maxQuickviewImageBytes {
		return m.pushToast(toastInfo, fmt.Sprintf("Too large to preview: pictures up to %s", formatBytes(maxQuickviewImageBytes)))
	}

	t := hotline.NewTransaction(
		hotline.TranDownloadFile,
		[2]byte{},
		hotline.NewField(hotline.FieldFileName, []byte(msg.FileName)),
		hotline.NewField(hotline.FieldFileTransferOptions, quickviewTransferOption),
	)
	if len(msg.FilePath) > 0 {
		t.Fields = append(t.Fields, hotline.NewField(hotline.FieldFilePath, hotline.EncodeFilePath(strings.Join(msg.FilePath, "/"))))
	}

	session.quickviewSeq++
	seq := session.quickviewSeq
	t, err := reserveQuickviewTransaction(session, t, quickviewRequest{seq: seq, kind: kind})
	if err != nil {
		return func() tea.Msg { return errorMsg{text: err.Error()} }
	}

	m.closeQuickview(session)
	label := msg.Label
	if label == "" {
		label = msg.FileName
	}
	session.quickviewScreen = NewQuickviewScreen(m, seq, label, msg.FileSize)
	m.PushScreen(ScreenQuickview)

	sessionID := session.ID
	txID := t.ID
	return m.queueSend(session, outboundTransaction{
		tran:   t,
		action: "request quickview",
		result: func(err error) tea.Msg {
			if err == nil {
				return nil
			}
			return SessionMsg{SessionID: sessionID, Msg: quickviewRequestFailedMsg{txID: txID, err: err}}
		},
	})
}

// quickviewRequest is a preview waiting for the server's reply.
type quickviewRequest struct {
	seq  uint64
	kind quickviewKind
}

// quickviewRequestFailedMsg reports that a preview request could not be sent.
type quickviewRequestFailedMsg struct {
	txID [4]byte
	err  error
}

// reserveQuickviewTransaction gives a preview request a transaction ID no
// other transfer is waiting on, and records it.
func reserveQuickviewTransaction(session *ServerSession, t hotline.Transaction, request quickviewRequest) (hotline.Transaction, error) {
	if session.pendingQuickviews == nil {
		session.pendingQuickviews = make(map[[4]byte]quickviewRequest)
	}
	candidate := binary.BigEndian.Uint32(t.ID[:])
	for range maxTransferTransactionIDProbes {
		if t.ID != ([4]byte{}) && !transferTransactionPending(session, t.ID) {
			session.pendingQuickviews[t.ID] = request
			return t, nil
		}
		candidate++
		if candidate == 0 {
			candidate++
		}
		binary.BigEndian.PutUint32(t.ID[:], candidate)
	}
	return hotline.Transaction{}, fmt.Errorf("unable to reserve a transfer transaction ID after %d attempts", maxTransferTransactionIDProbes)
}

// reduceQuickviewReply starts downloading a preview once the server has
// agreed to send it. It reports false when the reply is not for a preview.
func (m *Model) reduceQuickviewReply(session *ServerSession, reply downloadReplyMsg) (tea.Cmd, bool) {
	request, ok := session.pendingQuickviews[reply.txID]
	if !ok {
		return nil, false
	}
	delete(session.pendingQuickviews, reply.txID)
	screen := session.quickviewScreen
	if screen == nil || screen.seq != request.seq {
		return nil, true // closed while the server answered
	}
	serverAddr, err := transferServerAddress(session)
	if err != nil {
		screen.SetError(err.Error())
		return nil, true
	}
	if request.kind == quickviewImage && reply.transferSize > maxQuickviewImageBytes {
		screen.SetError(fmt.Sprintf("Too large to preview: pictures up to %s", formatBytes(maxQuickviewImageBytes)))
		return nil, true
	}

	parent := session.connectionCtx
	if parent == nil {
		parent = context.Background()
	}
	// The session's context ends when it disconnects, which stops the
	// download with it.
	ctx, cancel := context.WithCancel(parent)
	screen.cancel = cancel
	sessionID := session.ID
	seq := request.seq
	kind := request.kind
	dialContext := m.transferDialContext(session)
	logger := m.logger
	transfer := quickviewReply{refNum: reply.refNum, transferSize: reply.transferSize}
	return func() tea.Msg {
		defer cancel()
		content, err := fetchQuickview(ctx, serverAddr, transfer, kind, dialContext)
		if err != nil && !errors.Is(err, context.Canceled) {
			logger.Info("Quickview failed", "err", err)
		}
		return SessionMsg{SessionID: sessionID, Msg: quickviewLoadedMsg{seq: seq, content: content, err: err}}
	}, true
}

// reduceQuickviewLoaded shows a finished preview, if it is still open.
func (m *Model) reduceQuickviewLoaded(session *ServerSession, loaded quickviewLoadedMsg) tea.Cmd {
	screen := session.quickviewScreen
	if screen == nil || screen.seq != loaded.seq {
		return nil
	}
	if loaded.err != nil {
		if !errors.Is(loaded.err, context.Canceled) {
			screen.SetError(quickviewErrorText(loaded.err))
		}
		return nil
	}
	cmd := screen.SetContent(session.ID, loaded.content)
	if loaded.content.kind == quickviewBookmark && m.hasBookmark(screen.bookmark()) {
		screen.SetBookmarkSaved()
	}
	if loaded.content.kind == quickviewImage && !m.imageCellsKnown {
		// Size the picture to the terminal's real cell shape.
		cmd = tea.Batch(cmd, tea.RequestImageSupport)
	}
	return cmd
}

// quickviewErrorText is a failed preview's error as the panel shows it.
func quickviewErrorText(err error) string {
	if errors.Is(err, errQuickviewBinary) {
		return "This file isn't text or a picture, so it can't be previewed."
	}
	text := err.Error()
	return strings.ToUpper(text[:1]) + text[1:]
}

// reduceQuickviewRejected shows the server's refusal of a preview in the
// preview. It reports false when the refusal is not for a preview.
func (m *Model) reduceQuickviewRejected(session *ServerSession, rejected transferRejectedMsg) bool {
	request, ok := session.pendingQuickviews[rejected.txID]
	if !ok {
		return false
	}
	delete(session.pendingQuickviews, rejected.txID)
	if screen := session.quickviewScreen; screen != nil && screen.seq == request.seq {
		text := rejected.text
		if text == "" {
			text = "The server refused the preview."
		}
		screen.SetError(text)
	}
	return true
}

// reduceQuickviewRequestFailed shows that a preview request was never sent.
func (m *Model) reduceQuickviewRequestFailed(session *ServerSession, failed quickviewRequestFailedMsg) {
	request, ok := session.pendingQuickviews[failed.txID]
	if !ok {
		return
	}
	delete(session.pendingQuickviews, failed.txID)
	if screen := session.quickviewScreen; screen != nil && screen.seq == request.seq {
		screen.SetError(fmt.Sprintf("Failed to request the preview: %v", failed.err))
	}
}

// handleQuickviewJoinBookmarkMsg closes a bookmark file's preview and
// connects to the server it names, in a session of its own.
func (m *Model) handleQuickviewJoinBookmarkMsg(msg QuickviewJoinBookmarkMsg) tea.Cmd {
	m.handleQuickviewClosedMsg()
	bookmark := msg.Bookmark
	return m.handleJoinServerConnectMsg(JoinServerConnectMsg{
		Name:     bookmark.Name,
		Addr:     bookmark.Addr,
		Login:    bookmark.Login,
		Password: bookmark.Password,
		TLS:      bookmark.TLS,
	})
}

// handleQuickviewSaveBookmarkMsg adds the server a bookmark file names to
// the bookmarks, unless they already have it.
func (m *Model) handleQuickviewSaveBookmarkMsg(msg QuickviewSaveBookmarkMsg) tea.Cmd {
	bookmark := msg.Bookmark
	sessionID := ""
	if session := m.activeSession(); session != nil {
		sessionID = session.ID
	}
	// markSaved shows the preview the bookmark came from, if it is still
	// open, as saved.
	markSaved := func() {
		session := m.getSessionByID(sessionID)
		if session == nil || session.quickviewScreen == nil {
			return
		}
		if screen := session.quickviewScreen; screen.showsBookmark() && sameBookmarkServer(screen.bookmark(), bookmark) {
			screen.SetBookmarkSaved()
		}
	}
	if m.hasBookmark(bookmark) {
		markSaved()
		return m.pushToast(toastInfo, "Already in your bookmarks")
	}

	duplicate := false
	return m.savePreferencesThen(preferencesSaveRequest{
		failure: "Failed to save bookmark",
		apply: func(settings Settings) (Settings, bool) {
			// An earlier save may have added it meanwhile.
			for _, saved := range settings.Bookmarks {
				if sameBookmarkServer(saved, bookmark) {
					duplicate = true
					return settings, false
				}
			}
			settings.AddBookmark(bookmark.Name, bookmark.Addr, bookmark.Login, bookmark.Password, bookmark.TLS)
			return settings, true
		},
		onSaved: func() tea.Cmd {
			markSaved()
			return m.pushToast(toastSuccess, "Saved "+bookmark.Name+" to bookmarks")
		},
		onUnsaved: func() tea.Cmd {
			if duplicate {
				markSaved()
			}
			return nil
		},
	})
}

// hasBookmark reports whether the bookmarks already reach bookmark's server
// with its login.
func (m *Model) hasBookmark(bookmark Bookmark) bool {
	if m.prefs == nil {
		return false
	}
	for _, saved := range m.prefs.Bookmarks {
		if sameBookmarkServer(saved, bookmark) {
			return true
		}
	}
	return false
}

// handleQuickviewClosedMsg closes the preview and returns to the files.
func (m *Model) handleQuickviewClosedMsg() {
	if session := m.activeSession(); session != nil {
		m.closeQuickview(session)
	}
	m.PopScreen()
}

// closeQuickview stops a session's preview and forgets it. A reply still on
// its way finds no preview waiting and is dropped.
func (m *Model) closeQuickview(session *ServerSession) {
	if session.quickviewScreen == nil {
		return
	}
	session.quickviewScreen.Close()
	for txID, request := range session.pendingQuickviews {
		if request.seq == session.quickviewScreen.seq {
			delete(session.pendingQuickviews, txID)
		}
	}
	session.quickviewScreen = nil
}

// quickviewOnScreen reports whether a session's preview can be seen, so an
// animated picture pauses while it can't.
func (m *Model) quickviewOnScreen(session *ServerSession) bool {
	return m.activeSession() == session && m.visibleScreen() == ScreenQuickview && !m.inBackground()
}
