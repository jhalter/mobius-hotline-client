package internal

import (
	"context"
	"fmt"
	"net"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

// A server that limits downloads answers a request over its limit with the
// download's place in a queue. It reports each new place in a Download Info
// transaction (211), and the download may start once that place is 0; until
// then no transfer connection is opened. Cancel Download (214) gives up a
// download, whether it is waiting or under way.

// startTransfer marks task active and returns the command that runs it. run
// is given a dialer whose connection closes when the task is cancelled.
func (m *Model) startTransfer(session *ServerSession, task *Task, run func(dialContextFunc) tea.Msg) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	task.stop = cancel
	task.Status = TaskActive
	dialContext := cancellableDialContext(ctx, m.transferDialContext(session))
	return func() tea.Msg {
		msg := run(dialContext)
		if status, ok := msg.(taskStatusMsg); ok && status.saved != nil {
			// The connection stays open until the server has saved the file.
			go func() {
				<-status.saved
				cancel()
			}()
			return msg
		}
		cancel()
		return msg
	}
}

// startDownload starts a download the server has accepted or, if
// waitingCount is not 0, holds it until its turn comes.
func (m *Model) startDownload(session *ServerSession, task *Task, waitingCount uint32, run func(dialContextFunc) tea.Msg) tea.Cmd {
	if waitingCount == 0 {
		return m.startTransfer(session, task, run)
	}
	task.QueuePosition = int(waitingCount)
	task.start = m.startTransfer(session, task, run)
	task.Status = TaskPending
	if session.queuedDownloads == nil {
		session.queuedDownloads = make(map[[4]byte]string)
	}
	session.queuedDownloads[task.refNum] = task.ID
	return nil
}

// HandleDownloadInfo handles the server's report of a queued download's
// place in its queue.
func (m *Model) HandleDownloadInfo(ctx context.Context, c *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
	refNum := t.Field(hotline.FieldRefNum).Data
	waitingCount, ok := fieldUint32(t, hotline.FieldWaitingCount)
	if len(refNum) != 4 || !ok {
		return nil, fmt.Errorf("missing required fields in download info")
	}
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       downloadInfoMsg{refNum: [4]byte(refNum), waitingCount: waitingCount},
	})
	return nil, nil
}

// reduceDownloadInfo moves a queued download up, and starts it at place 0.
func (m *Model) reduceDownloadInfo(session *ServerSession, info downloadInfoMsg) tea.Cmd {
	taskID, ok := session.queuedDownloads[info.refNum]
	if !ok {
		return nil
	}
	task := m.taskManager.Get(taskID)
	if task == nil {
		delete(session.queuedDownloads, info.refNum)
		return nil
	}
	task.QueuePosition = int(info.waitingCount)
	if info.waitingCount > 0 {
		return nil
	}
	delete(session.queuedDownloads, info.refNum)
	start := task.start
	task.start = nil
	task.Status = TaskActive
	task.StartTime = time.Now() // leave the wait out of the transfer's duration
	return start
}

// cancelTransfer stops a transfer that has not finished. If the server has
// yet to answer its request, the answer finishes the job.
func (m *Model) cancelTransfer(task *Task) tea.Cmd {
	if task == nil || (task.Status != TaskActive && task.Status != TaskPending) {
		return nil
	}
	task.Status = TaskCancelled
	task.EndTime = time.Now()
	task.QueuePosition = 0
	task.start = nil
	delete(m.taskProgress, task.ID)
	if task.stop != nil {
		task.stop()
	}
	return m.sendCancelDownload(m.getSessionByID(task.SessionID), task)
}

// sendCancelDownload tells the server that a download it has accepted is
// cancelled, so that it frees the download's place at once. Servers from
// before 1.9 do not know the request; the reply is ignored either way.
func (m *Model) sendCancelDownload(session *ServerSession, task *Task) tea.Cmd {
	if session == nil || !task.hasRefNum {
		return nil
	}
	delete(session.queuedDownloads, task.refNum)
	return m.sendRequest(session, "cancel download", hotline.NewTransaction(hotline.TranCancelDownload,
		hotline.NewField(hotline.FieldRefNum, task.refNum[:]),
	))
}

// cancellableDialContext wraps dial so that ending ctx stops a dial under
// way and closes the connection it returned.
func cancellableDialContext(ctx context.Context, dial dialContextFunc) dialContextFunc {
	return func(dialCtx context.Context, network, address string) (net.Conn, error) {
		dialCtx, cancel := context.WithCancel(dialCtx)
		defer cancel()
		defer context.AfterFunc(ctx, cancel)()

		if err := ctx.Err(); err != nil {
			return nil, err
		}
		conn, err := dial(dialCtx, network, address)
		if err != nil {
			return nil, err
		}
		context.AfterFunc(ctx, func() { _ = conn.Close() })
		return conn, nil
	}
}
