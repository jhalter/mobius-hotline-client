package internal

import (
	"context"
	"fmt"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

// Submissions: requests that change something on the server, such as posting
// an article or deleting an account. Each waits under its transaction ID for
// the server's answer. Until it comes, nothing says the request succeeded and
// the form it was sent from stays open; if the server refuses, the form is
// still there with what was typed in it.

// submission is a request waiting for the server's answer.
type submission struct {
	screen  Screen                       // the form it was sent from
	form    submittingForm               // that form, to tell it from a later one
	success string                       // what to say when the server accepts
	list    Screen                       // the screen listing what the request changes
	refresh func() []outboundTransaction // asks for that list again

	// For a private message, which has no form to keep: who it is for. A
	// server may never answer one.
	message bool
	to      hotline.ClientID
	toName  string
}

// submittingForm is a form that stays open while the server considers what
// it sent.
type submittingForm interface {
	ScreenModel
	setSending(bool)
}

// submissionAnsweredMsg carries the server's answer to a submission. It is
// always carried inside SessionMsg.
type submissionAnsweredMsg struct {
	txID    uint32
	refused bool
	unsent  bool // it never reached the server
	text    string
}

// discardWarningMsg reports that esc was pressed over text not sent yet.
type discardWarningMsg struct {
	form    *writingState
	warning int
}

// discardExpiredMsg reports that a warning is no longer on screen.
type discardExpiredMsg discardWarningMsg

// writingState is what the forms that send something to the server share.
type writingState struct {
	sending    bool // the server has yet to answer
	discarding bool // esc was just pressed over text not sent yet
	warning    int  // counts the warnings about that
}

func (w *writingState) setSending(sending bool) { w.sending = sending }

// sendingTitle adds to a form's title that it is waiting for the server.
func (w *writingState) sendingTitle(title string) string {
	if w.sending {
		return title + " · Sending…"
	}
	return title
}

// intercept handles esc, which closes the form with cancelled, but asks for
// a second press first if there is unsent text. It also keeps typing out of a
// form that is waiting for the server. handled is false for a message the
// form should get.
func (w *writingState) intercept(msg tea.Msg, unsent bool, cancelled tea.Msg) (cmd tea.Cmd, handled bool) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if msg.String() != "esc" {
			break
		}
		if unsent && !w.discarding {
			w.discarding = true
			w.warning++
			warning := discardWarningMsg{form: w, warning: w.warning}
			return func() tea.Msg { return warning }, true
		}
		return func() tea.Msg { return cancelled }, true
	case tea.PasteMsg:
	default:
		return nil, false
	}
	w.discarding = false
	return nil, w.sending
}

func (m *Model) handleDiscardWarning(msg tea.Msg) (tea.Model, tea.Cmd) {
	expired := discardExpiredMsg(msg.(discardWarningMsg))
	return m, tea.Batch(
		m.pushToast(toastInfo, "esc again to discard"),
		tea.Tick(toastLifetime, func(time.Time) tea.Msg { return expired }),
	)
}

// handleDiscardExpired makes esc warn again once the last warning has gone.
func (m *Model) handleDiscardExpired(msg tea.Msg) (tea.Model, tea.Cmd) {
	if expired := msg.(discardExpiredMsg); expired.form.warning == expired.warning {
		expired.form.discarding = false
	}
	return m, nil
}

// submit sends a request and records what to do when the server answers.
func (m *Model) submit(session *ServerSession, t hotline.Transaction, action string, sub submission) tea.Cmd {
	t.ID = session.newRequestID()
	if !sub.message {
		if form, ok := sessionScreenModel(session, sub.screen).(submittingForm); ok {
			sub.form = form
			form.setSending(true)
		}
	}
	if session.submissions == nil {
		session.submissions = make(map[uint32]submission)
	}
	session.submissions[t.ID] = sub

	sessionID, txID := session.ID, t.ID
	return m.queueSend(session, outboundTransaction{
		tran:   t,
		action: action,
		result: func(err error) tea.Msg {
			if err == nil {
				return nil // the server's answer follows
			}
			return SessionMsg{SessionID: sessionID, Msg: submissionAnsweredMsg{
				txID: txID, refused: true, unsent: true, text: fmt.Sprintf("Couldn't %s: %v", action, err),
			}}
		},
	})
}

// HandleSubmissionReply passes on the server's answer to a submission.
func (m *Model) HandleSubmissionReply(ctx context.Context, _ *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
	answer := submissionAnsweredMsg{txID: t.ID, refused: t.ErrorCode != 0}
	if answer.refused {
		answer.text = hotlineText(t.Field(hotline.FieldError).Data)
	}
	m.send(SessionMsg{SessionID: getSessionIDFromContext(ctx), Msg: answer})
	return nil, nil
}

func (m *Model) reduceSubmissionAnswered(session *ServerSession, answer submissionAnsweredMsg) tea.Cmd {
	sub, waiting := session.submissions[answer.txID]
	delete(session.submissions, answer.txID)
	if answer.refused && (answer.text == "" || slices.Contains(ignoredErrorMessages, answer.text)) {
		answer.text = "The server refused the request."
	}
	if !waiting {
		if answer.refused {
			return m.reduceSessionError(session, errorMsg{text: answer.text})
		}
		return nil
	}

	if sub.message {
		to := ""
		if sub.toName != "" {
			to = " to " + sub.toName
		}
		if !answer.refused {
			return m.pushToast(toastSuccess, "Message sent"+to)
		}
		m.addSystemMessage(session, "✖", "message"+to+" not sent")
		if answer.unsent {
			return m.pushToast(toastError, "Message"+to+" not sent")
		}
		return m.reduceSessionError(session, errorMsg{text: answer.text})
	}

	if sub.form != nil {
		sub.form.setSending(false)
	}
	if answer.refused {
		return m.reduceSessionError(session, errorMsg{text: answer.text})
	}
	stillOpen := sub.form != nil && sessionScreenModel(session, sub.screen) == ScreenModel(sub.form)
	if stillOpen && m.closeSessionScreen(session, sub.screen) && sub.screen == ScreenNewsArticlePost {
		// A reply shows up in the article list, not in the article it
		// answers.
		if session.CurrentScreen() == ScreenNewsArticleView {
			m.closeSessionScreen(session, ScreenNewsArticleView)
		}
	}
	cmd := m.pushToast(toastSuccess, sub.success)
	// Elsewhere, the list would open over what the user went on to do.
	if session.CurrentScreen() == sub.list {
		cmd = tea.Batch(cmd, m.queueSend(session, sub.refresh()...))
	}
	return cmd
}

// closeSessionScreen closes one of a session's screens wherever it is: a
// dialog may be over it, or another tab showing. It reports whether the
// screen was open.
func (m *Model) closeSessionScreen(session *ServerSession, screen Screen) bool {
	at := lastScreen(session.screenHistory, screen)
	if at < 0 {
		return false
	}
	session.screenHistory = slices.Delete(session.screenHistory, at, at+1)
	if session != m.activeSession() {
		return true
	}
	at = lastScreen(m.screenHistory, screen)
	switch {
	case at < 0:
	case at > 0 && isServerScreen(m.screenHistory[at-1]):
		m.screenHistory = slices.Delete(m.screenHistory, at, at+1)
	default:
		// The entry is what marks the root history as showing the session.
		m.screenHistory[at] = session.CurrentScreen()
	}
	return true
}

func lastScreen(history []Screen, screen Screen) int {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i] == screen {
			return i
		}
	}
	return -1
}
