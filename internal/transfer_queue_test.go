package internal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
)

const queueTestTxID = uint32(77)

var queueTestRef = [4]byte{5, 6, 7, 8}

// newQueueTestModel returns a model with a session on the transfers screen
// and one download whose request is waiting for the server's reply.
func newQueueTestModel(t *testing.T) (*Model, *ServerSession, *Task) {
	t.Helper()
	m := newTestModel(t)
	session := newTestSession("queue")
	attachTransferAddressClient(m, session, "server.test:5500")
	session.screenHistory = []Screen{ScreenTasks}
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.screenHistory = []Screen{ScreenServerUI, ScreenTasks}
	m.downloadDir = t.TempDir()
	m.tasksScreen = NewTasksScreen(m)

	task := &Task{ID: "task", FileName: "file.bin", Status: TaskPending, SessionID: session.ID}
	m.taskManager.Add(task)
	session.pendingDownloads[queueTestTxID] = task.ID
	return m, session, task
}

func queueTestReply(waiting uint32) downloadReplyMsg {
	return downloadReplyMsg{txID: queueTestTxID, refNum: queueTestRef, transferSize: 1024, waitingCount: waiting}
}

func toSession(session *ServerSession, msg tea.Msg) SessionMsg {
	return SessionMsg{SessionID: session.ID, Msg: msg}
}

// takeCancelRequests returns the reference numbers of the Cancel Download
// requests that are queued or being written, and empties the outbox.
func takeCancelRequests(t *testing.T, session *ServerSession) [][4]byte {
	t.Helper()
	var refs [][4]byte
	for _, item := range session.outbox {
		if item.tran.Type == hotline.TranCancelDownload {
			refs = append(refs, [4]byte(item.tran.Field(hotline.FieldRefNum).Data))
		}
	}
	session.outbox = nil
	return refs
}

func TestQueuedDownloadWaitsForItsTurn(t *testing.T) {
	m, session, task := newQueueTestModel(t)
	dials := 0
	m.networkDial = func(context.Context, string, string) (net.Conn, error) {
		dials++
		return newScriptedTransferConn(validDownloadResponse(t, 2, []byte("payload"), nil)), nil
	}

	if _, cmd := m.Update(toSession(session, queueTestReply(3))); cmd != nil {
		t.Fatal("a queued download started at once")
	}
	if task.Status != TaskPending || task.QueuePosition != 3 {
		t.Fatalf("queued task = status %v, position %d", task.Status, task.QueuePosition)
	}
	if view := ansi.Strip(m.tasksScreen.View().Content); !strings.Contains(view, "number 3 in the server's queue") {
		t.Fatalf("transfers screen omits the queue position: %q", view)
	}
	if got := ansi.Strip(m.renderCompactTask(task, 20)); !strings.HasSuffix(got, "  #3") {
		t.Fatalf("compact task = %q", got)
	}

	if _, cmd := m.Update(toSession(session, downloadInfoMsg{refNum: queueTestRef, waitingCount: 1})); cmd != nil || task.QueuePosition != 1 {
		t.Fatalf("moving up: started = %v, position %d", cmd != nil, task.QueuePosition)
	}
	if _, cmd := m.Update(toSession(session, downloadInfoMsg{refNum: [4]byte{9}, waitingCount: 0})); cmd != nil {
		t.Fatal("another download's turn started this one")
	}

	_, cmd := m.Update(toSession(session, downloadInfoMsg{refNum: queueTestRef}))
	if cmd == nil || task.Status != TaskActive || task.QueuePosition != 0 || len(session.queuedDownloads) != 0 {
		t.Fatalf("at its turn: started = %v, task = %#v", cmd != nil, task)
	}
	status := runCommandAs[taskStatusMsg](t, cmd)
	if status.status != TaskCompleted || dials != 1 {
		t.Fatalf("download = %#v after %d dials", status, dials)
	}
}

func TestQueuedDownloadFailsWithItsSession(t *testing.T) {
	m, session, task := newQueueTestModel(t)
	_, _ = m.Update(toSession(session, queueTestReply(1)))
	m.failPendingTransfersForSession(session)
	if task.Status != TaskFailed || !errors.Is(task.Error, errTransferSessionDisconnected) || len(session.queuedDownloads) != 0 {
		t.Fatalf("task = %#v, queued = %v", task, session.queuedDownloads)
	}
}

func TestDownloadHandlersReadTheQueuePosition(t *testing.T) {
	m, collector := newProtocolTestModel(t)
	ref := hotline.NewField(hotline.FieldRefNum, queueTestRef[:])
	size := hotline.NewField(hotline.FieldTransferSize, []byte{0, 0, 4, 0})
	waiting := hotline.NewField(hotline.FieldWaitingCount, []byte{0, 2})
	items := hotline.NewField(hotline.FieldFolderItemCount, []byte{0, 1})

	send := func(handler hotline.ClientHandler, fields ...hotline.Field) error {
		_, err := m.makeSessionHandler("s", handler)(t.Context(), nil, &hotline.Transaction{Fields: fields})
		return err
	}
	for _, err := range []error{
		send(m.HandleDownloadFile, ref, size, waiting),
		send(m.HandleDownloadFile, ref, size),
		send(m.HandleDownloadFolder, ref, size, items, waiting),
		send(m.HandleDownloadInfo, ref, waiting),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	var got []uint32
	for _, msg := range collector.all() {
		switch msg := msg.(SessionMsg).Msg.(type) {
		case downloadReplyMsg:
			got = append(got, msg.waitingCount)
		case folderDownloadReplyMsg:
			got = append(got, msg.waitingCount)
		case downloadInfoMsg:
			got = append(got, msg.waitingCount)
		}
	}
	if fmt.Sprint(got) != "[2 0 2 2]" {
		t.Fatalf("waiting counts = %v", got)
	}
	if send(m.HandleDownloadInfo, ref) == nil || send(m.HandleDownloadInfo, waiting) == nil {
		t.Fatal("an incomplete download info was accepted")
	}
}

func TestCancelDownload(t *testing.T) {
	cancel := func(t *testing.T, m *Model) {
		t.Helper()
		_, cmd := m.tasksScreen.Update(keyPress("x"))
		_, _ = m.Update(runCommandAs[TaskCancelRequestedMsg](t, cmd))
	}
	requireCancelled := func(t *testing.T, m *Model, task *Task) {
		t.Helper()
		if task.Status != TaskCancelled || task.EndTime.IsZero() || task.QueuePosition != 0 {
			t.Fatalf("task = %#v, want cancelled", task)
		}
		if view := ansi.Strip(m.tasksScreen.View().Content); !strings.Contains(view, "Cancelled") {
			t.Fatalf("transfers screen = %q", view)
		}
	}

	t.Run("in the server's queue", func(t *testing.T) {
		m, session, task := newQueueTestModel(t)
		session.outboxSending = true // keep requests in the outbox
		_, _ = m.Update(toSession(session, queueTestReply(2)))
		cancel(t, m)
		requireCancelled(t, m, task)
		if refs := takeCancelRequests(t, session); len(refs) != 1 || refs[0] != queueTestRef {
			t.Fatalf("cancel requests = %v", refs)
		}
		if _, cmd := m.Update(toSession(session, downloadInfoMsg{refNum: queueTestRef})); cmd != nil {
			t.Fatal("a cancelled download started")
		}
	})

	t.Run("before the server's reply", func(t *testing.T) {
		m, session, task := newQueueTestModel(t)
		session.outboxSending = true
		cancel(t, m)
		requireCancelled(t, m, task)
		if refs := takeCancelRequests(t, session); len(refs) != 0 {
			t.Fatalf("cancelled %v before knowing its number", refs)
		}
		_, _ = m.Update(toSession(session, queueTestReply(0)))
		requireCancelled(t, m, task)
		if refs := takeCancelRequests(t, session); len(refs) != 1 || refs[0] != queueTestRef {
			t.Fatalf("cancel requests = %v", refs)
		}
	})

	t.Run("refused after it was cancelled", func(t *testing.T) {
		m, session, task := newQueueTestModel(t)
		cancel(t, m)
		if _, cmd := m.Update(toSession(session, transferRejectedMsg{txID: queueTestTxID, text: "no"})); cmd != nil {
			t.Fatal("the refusal of a cancelled download was reported")
		}
		requireCancelled(t, m, task)
	})

	t.Run("under way", func(t *testing.T) {
		m, session, task := newQueueTestModel(t)
		session.outboxSending = true
		local, remote := net.Pipe()
		defer func() { _ = remote.Close() }()
		m.networkDial = func(context.Context, string, string) (net.Conn, error) { return local, nil }
		_, cmd := m.Update(toSession(session, queueTestReply(0)))
		done := make(chan tea.Msg, 1)
		go func() { done <- cmd() }()
		// The client has connected and now waits for the file.
		if _, err := io.ReadFull(remote, make([]byte, 16)); err != nil {
			t.Fatal(err)
		}

		cancel(t, m)
		select {
		case msg := <-done:
			if status := msg.(taskStatusMsg); status.status != TaskFailed {
				t.Fatalf("interrupted transfer = %#v", status)
			}
			if _, cmd := m.Update(msg); cmd != nil {
				t.Fatal("a cancelled transfer was reported as failed")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("cancelling did not interrupt the transfer")
		}
		requireCancelled(t, m, task)
		if refs := takeCancelRequests(t, session); len(refs) != 1 {
			t.Fatalf("cancel requests = %v", refs)
		}
	})

	t.Run("already finished", func(t *testing.T) {
		m, _, task := newQueueTestModel(t)
		cancel(t, m)
		_, _ = m.Update(taskStatusMsg{taskID: task.ID, status: TaskCompleted, path: "/tmp/file.bin"})
		if task.Status != TaskCompleted {
			t.Fatalf("status = %v, want the download that finished first shown as finished", task.Status)
		}
		if m.cancelTransfer(task) != nil || task.Status != TaskCompleted {
			t.Fatal("a finished transfer was cancelled")
		}
	})

	t.Run("upload", func(t *testing.T) {
		m, session, _ := newQueueTestModel(t)
		session.outboxSending = true
		upload := &Task{ID: "upload", Status: TaskPending, SessionID: session.ID}
		m.taskManager.Add(upload)
		session.pendingUploads[90] = upload.ID
		if m.cancelTransfer(upload) != nil {
			t.Fatal("cancelling an upload sent a request")
		}
		if _, cmd := m.Update(toSession(session, uploadReplyMsg{txID: 90, refNum: queueTestRef})); cmd != nil || upload.Status != TaskCancelled {
			t.Fatalf("cancelled upload: started = %v, status = %v", cmd != nil, upload.Status)
		}
		if refs := takeCancelRequests(t, session); len(refs) != 0 {
			t.Fatalf("cancel requests for an upload = %v", refs)
		}
	})
}

func TestCancellableDialContextStopsDial(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	dialing := make(chan struct{})
	dial := cancellableDialContext(ctx, func(dialCtx context.Context, _, _ string) (net.Conn, error) {
		close(dialing)
		<-dialCtx.Done()
		return nil, dialCtx.Err()
	})
	go func() { <-dialing; cancel() }()
	if _, err := dial(t.Context(), "tcp", "server.test:5501"); !errors.Is(err, context.Canceled) {
		t.Fatalf("dial = %v, want cancelled", err)
	}
}

func TestTasksScreenSelection(t *testing.T) {
	m := newTestModel(t)
	for i := range 20 {
		m.taskManager.Add(&Task{ID: fmt.Sprint(i), FileName: fmt.Sprintf("file-%02d", i), Status: TaskActive})
	}
	screen := NewTasksScreen(m)
	selectedLine := func() string {
		for line := range strings.Lines(ansi.Strip(screen.View().Content)) {
			if _, name, ok := strings.Cut(line, "❯ "); ok {
				return strings.Fields(name)[0]
			}
		}
		return ""
	}
	if got := selectedLine(); got != "file-00" {
		t.Fatalf("first selection = %q", got)
	}
	for i := 1; i < 20; i++ {
		_, _ = screen.Update(specialKey(tea.KeyDown))
		if got, want := selectedLine(), fmt.Sprintf("file-%02d", i); got != want {
			t.Fatalf("after %d downs, selection = %q, want %q", i, got, want)
		}
	}
	_, _ = screen.Update(specialKey(tea.KeyDown)) // stays on the last
	_, _ = screen.Update(specialKey(tea.KeyUp))
	if got := selectedLine(); got != "file-18" {
		t.Fatalf("after up, selection = %q", got)
	}

	// An earlier transfer finishing leaves the selection where it was; the
	// selected one finishing passes it to the next.
	m.taskManager.Get("3").Status = TaskCompleted
	if got := selectedLine(); got != "file-18" {
		t.Fatalf("selection moved to %q", got)
	}
	_, cmd := screen.Update(keyPress("x"))
	if got := runCommandAs[TaskCancelRequestedMsg](t, cmd).TaskID; got != "18" {
		t.Fatalf("cancelled %q, want 18", got)
	}
	m.taskManager.Get("18").Status = TaskCancelled
	if got := selectedLine(); got != "file-19" {
		t.Fatalf("after cancelling, selection = %q", got)
	}

	m.taskManager = NewTaskManager()
	if _, cmd := screen.Update(keyPress("x")); cmd != nil {
		t.Fatal("cancelled a transfer when there were none")
	}
}
