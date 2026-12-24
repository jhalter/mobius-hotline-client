package internal

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/jhalter/hotline"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// Panels: the files, news, message board and accounts, which show what the
// server answers. A panel opens at once and says it is loading. The answer
// fills it in only while it is still open, so a slow server can't pull the
// user out of what they went on to do.

// panel is a server screen that the server's answer fills in.
type panel interface {
	ScreenModel
	setLoading(bool)
	isFilled() bool
}

// panelState is what the panels share.
type panelState struct {
	loading bool // a request is waiting for the server
	filled  bool // the server has answered one
}

func (p *panelState) setLoading(loading bool) { p.loading = loading }
func (p *panelState) isFilled() bool          { return p.filled }

// fill records that the panel has something to show.
func (p *panelState) fill() { p.loading, p.filled = false, true }

// loadingTitle adds to the panel's title that it is waiting for more.
func (p *panelState) loadingTitle(title string) string {
	if p.loading && p.filled {
		return title + " · Loading…"
	}
	return title
}

// body is the panel's content, or in its place, and in the same space, a
// note that it is loading, with help under it.
func (p *panelState) body(content, help string) string {
	if !p.loading || p.filled {
		return content
	}
	muted := lipgloss.NewStyle().Foreground(style.CurrentTheme.TextMuted)
	rows := strings.Repeat("\n", max(lipgloss.Height(content)-1, 1))
	return lipgloss.NewStyle().Width(lipgloss.Width(content)).
		Render("  " + muted.Render("Loading…") + rows + "  " + muted.Render(help))
}

// panelRequest is a request whose answer fills in a panel.
type panelRequest struct {
	screen Screen
	panel  panel
	path   []string // the folder or news path asked for
	// refresh is set when the panel was at path already.
	refresh bool
}

// stale reports whether the request was to refresh a place the panel has
// since left, so its answer would take the user back there.
func (r panelRequest) stale() bool {
	return r.refresh && !slices.Equal(panelPath(r.panel), r.path)
}

// panelPath is where in the files or the news a panel is.
func panelPath(p panel) []string {
	switch p := p.(type) {
	case *FilesScreen:
		return p.GetFilePath()
	case *NewsScreen:
		return p.GetPath()
	}
	return nil
}

// panelRefusedMsg reports that a panel's request was refused, or never
// reached the server. It is always carried inside SessionMsg.
type panelRefusedMsg struct {
	txID   uint32
	unsent bool
	text   string
}

// requestPanel sends a request whose answer fills in one of the session's
// panels.
func (m *Model) requestPanel(session *ServerSession, screen Screen, t hotline.Transaction, path []string, action string) tea.Cmd {
	p, ok := sessionScreenModel(session, screen).(panel)
	if !ok {
		return nil
	}
	if session.panelRequests == nil {
		session.panelRequests = make(map[uint32]panelRequest)
	}
	t.ID = session.newRequestID()
	session.panelRequests[t.ID] = panelRequest{
		screen: screen, panel: p, path: slices.Clone(path),
		refresh: p.isFilled() && slices.Equal(panelPath(p), path),
	}
	p.setLoading(true)

	sessionID, txID := session.ID, t.ID
	return m.queueSend(session, outboundTransaction{
		tran:   t,
		action: action,
		result: func(err error) tea.Msg {
			if err == nil {
				return nil // the server's answer follows
			}
			return SessionMsg{SessionID: sessionID, Msg: panelRefusedMsg{txID: txID, unsent: true}}
		},
	})
}

// panelAnswered takes the request an answer is for. ok is false if there is
// none, or its panel has been closed since.
func (m *Model) panelAnswered(session *ServerSession, txID uint32) (request panelRequest, ok bool) {
	request, ok = session.panelRequests[txID]
	delete(session.panelRequests, txID)
	if !ok || !session.showsPanel(request) {
		return request, false
	}
	if request.stale() {
		return request, false
	}
	if session != m.activeSession() {
		session.hasUnreadActivity = true
	}
	return request, true
}

// showsPanel reports whether the panel a request is for is still open,
// rather than closed or opened afresh.
func (s *ServerSession) showsPanel(request panelRequest) bool {
	return sessionScreenModel(s, request.screen) == ScreenModel(request.panel) &&
		lastScreen(s.screenHistory, request.screen) >= 0
}

// checkPanelRefused is checkTransactionError for the answers that fill in a
// panel.
func (m *Model) checkPanelRefused(ctx context.Context, t *hotline.Transaction) bool {
	if t.ErrorCode == 0 {
		return false
	}
	m.refusePanel(ctx, t, hotlineText(t.Field(hotline.FieldError).Data))
	return true
}

func (m *Model) refusePanel(ctx context.Context, t *hotline.Transaction, text string) {
	m.send(SessionMsg{SessionID: getSessionIDFromContext(ctx), Msg: panelRefusedMsg{txID: t.ID, text: text}})
}

// reducePanelRefused closes a panel that has nothing to show, and otherwise
// leaves it where it was.
func (m *Model) reducePanelRefused(session *ServerSession, refused panelRefusedMsg) tea.Cmd {
	request, waiting := session.panelRequests[refused.txID]
	delete(session.panelRequests, refused.txID)
	if waiting {
		if !session.showsPanel(request) {
			return nil // closed since, so nobody is waiting for it
		}
		if request.stale() {
			return nil
		}
		request.panel.setLoading(false)
		if !request.panel.isFilled() {
			m.closeSessionScreen(session, request.screen)
		}
		if news, ok := request.panel.(*NewsScreen); ok && !refused.unsent && len(request.path) < len(news.GetPath()) {
			news.parentRefused = true
		}
	}
	if article := session.pendingArticle; article.txID == refused.txID && refused.txID != 0 {
		if !refused.unsent && !article.anyFormat {
			article.anyFormat = true
			return m.requestArticle(session, article)
		}
		session.pendingArticle = articleRequest{}
		session.newsScreen.setLoading(false)
		waiting = true
	}
	if refused.unsent {
		return nil // the connection is gone, which is reported on its own
	}
	if refused.text == "" || slices.Contains(ignoredErrorMessages, refused.text) {
		if !waiting {
			return nil
		}
		refused.text = "The server refused the request."
	}
	return m.reduceSessionError(session, errorMsg{text: refused.text})
}
