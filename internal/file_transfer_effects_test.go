package internal

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/progress"
	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/mobius/hotline"
)

func TestFileTransferWorkersUseInjectedContextDialer(t *testing.T) {
	wantDialErr := errors.New("injected dial failure")
	tests := []struct {
		name string
		run  func(*Model) tea.Msg
	}{
		{
			name: "download",
			run: func(m *Model) tea.Msg {
				return m.performFileTransfer("example.test:5500", t.TempDir(), "download", "file.bin", [4]byte{}, 0)
			},
		},
		{
			name: "upload",
			run: func(m *Model) tea.Msg {
				path := filepath.Join(t.TempDir(), "upload.bin")
				if err := os.WriteFile(path, []byte("payload"), 0o600); err != nil {
					t.Fatalf("write upload: %v", err)
				}
				return m.performFileUpload("example.test:5500", "upload", path, [4]byte{})
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := newTestModel(t)
			var (
				calls             int
				gotContext        context.Context
				gotNetwork        string
				gotAddress        string
				deadlineRemaining time.Duration
			)
			m.networkDial = func(ctx context.Context, network, address string) (net.Conn, error) {
				calls++
				gotContext = ctx
				gotNetwork = network
				gotAddress = address
				deadline, ok := ctx.Deadline()
				if !ok {
					t.Fatal("dial context has no deadline")
				}
				deadlineRemaining = time.Until(deadline)
				if err := ctx.Err(); err != nil {
					t.Fatalf("dial context already ended: %v", err)
				}
				return nil, wantDialErr
			}

			msg := test.run(m)
			status, ok := msg.(taskStatusMsg)
			if !ok || status.status != TaskFailed || !errors.Is(status.err, wantDialErr) {
				t.Fatalf("transfer status = %#v, want injected dial failure", msg)
			}
			if calls != 1 || gotNetwork != "tcp" || gotAddress != "example.test:5501" {
				t.Fatalf("dial = calls %d, network %q, address %q", calls, gotNetwork, gotAddress)
			}
			if deadlineRemaining <= 0 || deadlineRemaining > fileTransferDialTimeout {
				t.Fatalf("dial deadline bound = %v, want within (0, %v]", deadlineRemaining, fileTransferDialTimeout)
			}
			if gotContext == nil || !errors.Is(gotContext.Err(), context.Canceled) {
				t.Fatalf("dial context after return = %v, want canceled", gotContext)
			}
		})
	}
}

func TestTransferReplyCommandsCaptureInjectedDialer(t *testing.T) {
	tests := []struct {
		name    string
		prepare func(*testing.T, *Model, *ServerSession) tea.Cmd
	}{
		{
			name: "download",
			prepare: func(t *testing.T, m *Model, session *ServerSession) tea.Cmd {
				t.Helper()
				txID := [4]byte{1}
				task := &Task{ID: "captured-download", FileName: "file.bin", Status: TaskPending}
				m.taskManager.Add(task)
				session.pendingDownloads[txID] = task.ID
				_, cmd := m.handleDownloadReplyMsg(downloadReplyMsg{txID: txID})
				return cmd
			},
		},
		{
			name: "upload",
			prepare: func(t *testing.T, m *Model, session *ServerSession) tea.Cmd {
				t.Helper()
				path := filepath.Join(t.TempDir(), "file.bin")
				if err := os.WriteFile(path, []byte("payload"), 0o600); err != nil {
					t.Fatalf("write upload: %v", err)
				}
				txID := [4]byte{2}
				task := &Task{ID: "captured-upload", LocalPath: path, Status: TaskPending}
				m.taskManager.Add(task)
				session.pendingUploads[txID] = task.ID
				_, cmd := m.handleUploadReplyMsg(uploadReplyMsg{txID: txID})
				return cmd
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := newTestModel(t)
			session := newTestSession("captured-" + test.name)
			attachRecordingClient(m, session)
			m.sessions = []*ServerSession{session}
			m.activeSessionIndex = 0

			capturedErr := errors.New("captured dial failure")
			replacementCalls := 0
			m.networkDial = func(context.Context, string, string) (net.Conn, error) {
				return nil, capturedErr
			}
			cmd := test.prepare(t, m, session)
			if cmd == nil {
				t.Fatal("reply handler returned no transfer command")
			}
			m.networkDial = func(context.Context, string, string) (net.Conn, error) {
				replacementCalls++
				return nil, errors.New("replacement dial must not run")
			}

			status, ok := cmd().(taskStatusMsg)
			if !ok || status.status != TaskFailed || !errors.Is(status.err, capturedErr) {
				t.Fatalf("transfer result = %#v, want captured dial failure", status)
			}
			if replacementCalls != 0 {
				t.Fatalf("replacement dial calls = %d, want 0", replacementCalls)
			}
		})
	}
}

func TestDownloadReplyUsesOriginSessionAfterTabSwitch(t *testing.T) {
	m := newTestModel(t)
	origin := newTestSession("download-origin")
	active := newTestSession("download-active")
	attachTransferAddressClient(m, origin, "origin.download.test:5500")
	attachTransferAddressClient(m, active, "active.download.test:6500")
	m.sessions = []*ServerSession{origin, active}
	m.activeSessionIndex = 0
	m.downloadDir = t.TempDir()

	txID := [4]byte{1, 2, 3, 4}
	originTask := &Task{ID: "origin-download-task", FileName: "origin.bin", Status: TaskPending}
	activeTask := &Task{ID: "active-download-task", FileName: "active.bin", Status: TaskPending}
	m.taskManager.Add(originTask)
	m.taskManager.Add(activeTask)
	origin.pendingDownloads[txID] = originTask.ID
	active.pendingDownloads[txID] = activeTask.ID

	collector := &messageCollector{}
	m.messageSink = collector.send
	transferSize := make([]byte, 4)
	binary.BigEndian.PutUint32(transferSize, 1024)
	tx := &hotline.Transaction{
		ID: txID,
		Fields: []hotline.Field{
			hotline.NewField(hotline.FieldRefNum, []byte{5, 6, 7, 8}),
			hotline.NewField(hotline.FieldTransferSize, transferSize),
			hotline.NewField(hotline.FieldFileSize, transferSize),
		},
	}
	callback := m.makeSessionHandler(origin.ID, m.HandleDownloadFile)
	if _, err := callback(context.Background(), nil, tx); err != nil {
		t.Fatalf("HandleDownloadFile() error = %v", err)
	}
	reply := onlyMessage(t, collector.all())

	response := validDownloadResponse(t, 2, []byte("origin payload"), nil)
	transferConn := newScriptedTransferConn(response)
	dialCalls := 0
	gotAddress := ""
	m.networkDial = func(_ context.Context, _, address string) (net.Conn, error) {
		dialCalls++
		gotAddress = address
		return transferConn, nil
	}

	// The active tab changes after the callback emits its reply but before the
	// Bubble Tea update loop reduces it.
	m.activeSessionIndex = 1
	_, cmd := m.Update(reply)
	if cmd == nil {
		t.Fatal("scoped download reply returned no transfer command")
	}
	if _, ok := origin.pendingDownloads[txID]; ok {
		t.Fatal("origin download remained pending")
	}
	if got := active.pendingDownloads[txID]; got != activeTask.ID {
		t.Fatalf("active download pending task = %q, want %q", got, activeTask.ID)
	}
	if originTask.Status != TaskActive || originTask.TotalBytes != 1024 {
		t.Fatalf("origin task after reply = %#v", originTask)
	}
	if activeTask.Status != TaskPending || activeTask.TotalBytes != 0 {
		t.Fatalf("active task was changed = %#v", activeTask)
	}
	_, _ = m.Update(taskProgressMsg{taskID: originTask.ID, bytes: 128})
	if _, ok := m.taskProgress[originTask.ID]; !ok {
		t.Fatal("origin download task did not receive progress state")
	}

	// The command must retain all worker inputs resolved during reduction.
	originTask.FileName = "mutated/name.bin"
	attachTransferAddressClient(m, origin, "replacement.download.test:7500")
	replacementDialCalls := 0
	m.networkDial = func(context.Context, string, string) (net.Conn, error) {
		replacementDialCalls++
		return nil, errors.New("replacement dialer must not run")
	}
	status, ok := cmd().(taskStatusMsg)
	if !ok || status.status != TaskCompleted || status.taskID != originTask.ID {
		t.Fatalf("download result = %#v, want completed origin task", status)
	}
	_, _ = m.Update(status)
	wantPath := filepath.Join(m.downloadDir, "origin.bin")
	if status.path != wantPath {
		t.Fatalf("download path = %q, want captured path %q", status.path, wantPath)
	}
	if got, err := os.ReadFile(wantPath); err != nil || string(got) != "origin payload" {
		t.Fatalf("downloaded file = %q, %v", got, err)
	}
	if dialCalls != 1 || gotAddress != "origin.download.test:5501" || replacementDialCalls != 0 {
		t.Fatalf("download dials = origin %d at %q, replacement %d", dialCalls, gotAddress, replacementDialCalls)
	}
	if originTask.Status != TaskCompleted || originTask.EndTime.IsZero() || originTask.Error != nil {
		t.Fatalf("origin download task did not reach completed state: %#v", originTask)
	}
	if _, ok := m.taskProgress[originTask.ID]; ok {
		t.Fatal("completed download retained progress state")
	}
	if got := active.pendingDownloads[txID]; got != activeTask.ID || activeTask.Status != TaskPending || !activeTask.EndTime.IsZero() {
		t.Fatalf("active session changed after origin completion: pending=%q task=%#v", got, activeTask)
	}
}

func TestUploadReplyUsesOriginSessionAfterTabSwitch(t *testing.T) {
	m := newTestModel(t)
	origin := newTestSession("upload-origin")
	active := newTestSession("upload-active")
	attachTransferAddressClient(m, origin, "origin.upload.test:5500")
	attachTransferAddressClient(m, active, "active.upload.test:6500")
	m.sessions = []*ServerSession{origin, active}
	m.activeSessionIndex = 0

	originPath := filepath.Join(t.TempDir(), "origin.bin")
	if err := os.WriteFile(originPath, []byte("origin payload"), 0o600); err != nil {
		t.Fatalf("write origin upload: %v", err)
	}
	activePath := filepath.Join(t.TempDir(), "active.bin")
	if err := os.WriteFile(activePath, []byte("active payload"), 0o600); err != nil {
		t.Fatalf("write active upload: %v", err)
	}
	txID := [4]byte{4, 3, 2, 1}
	originTask := &Task{ID: "origin-upload-task", LocalPath: originPath, Status: TaskPending}
	activeTask := &Task{ID: "active-upload-task", LocalPath: activePath, Status: TaskPending}
	m.taskManager.Add(originTask)
	m.taskManager.Add(activeTask)
	origin.pendingUploads[txID] = originTask.ID
	active.pendingUploads[txID] = activeTask.ID

	collector := &messageCollector{}
	m.messageSink = collector.send
	tx := &hotline.Transaction{
		ID: txID,
		Fields: []hotline.Field{
			hotline.NewField(hotline.FieldRefNum, []byte{8, 7, 6, 5}),
		},
	}
	callback := m.makeSessionHandler(origin.ID, m.HandleUploadFile)
	if _, err := callback(context.Background(), nil, tx); err != nil {
		t.Fatalf("HandleUploadFile() error = %v", err)
	}
	reply := onlyMessage(t, collector.all())

	transferConn := newScriptedTransferConn(nil)
	dialCalls := 0
	gotAddress := ""
	m.networkDial = func(_ context.Context, _, address string) (net.Conn, error) {
		dialCalls++
		gotAddress = address
		return transferConn, nil
	}

	m.activeSessionIndex = 1
	_, cmd := m.Update(reply)
	if cmd == nil {
		t.Fatal("scoped upload reply returned no transfer command")
	}
	if _, ok := origin.pendingUploads[txID]; ok {
		t.Fatal("origin upload remained pending")
	}
	if got := active.pendingUploads[txID]; got != activeTask.ID {
		t.Fatalf("active upload pending task = %q, want %q", got, activeTask.ID)
	}
	if originTask.Status != TaskActive {
		t.Fatalf("origin task status = %v, want active", originTask.Status)
	}
	if activeTask.Status != TaskPending {
		t.Fatalf("active task was changed = %#v", activeTask)
	}
	_, _ = m.Update(taskProgressMsg{taskID: originTask.ID, bytes: 1})
	if _, ok := m.taskProgress[originTask.ID]; !ok {
		t.Fatal("origin upload task did not receive progress state")
	}

	originTask.LocalPath = filepath.Join(t.TempDir(), "replacement-does-not-exist.bin")
	attachTransferAddressClient(m, origin, "replacement.upload.test:7500")
	replacementDialCalls := 0
	m.networkDial = func(context.Context, string, string) (net.Conn, error) {
		replacementDialCalls++
		return nil, errors.New("replacement dialer must not run")
	}
	status, ok := cmd().(taskStatusMsg)
	if !ok || status.status != TaskCompleted || status.taskID != originTask.ID || status.path != originPath {
		t.Fatalf("upload result = %#v, want completed origin task at %q", status, originPath)
	}
	_, _ = m.Update(status)
	if dialCalls != 1 || gotAddress != "origin.upload.test:5501" || replacementDialCalls != 0 {
		t.Fatalf("upload dials = origin %d at %q, replacement %d", dialCalls, gotAddress, replacementDialCalls)
	}
	written := transferConn.writes.Bytes()
	if len(written) < 16 || !bytes.Equal(written[4:8], []byte{8, 7, 6, 5}) || !bytes.Contains(written, []byte("origin payload")) {
		t.Fatalf("upload bytes do not contain captured refnum and origin payload: %x", written)
	}
	if originTask.Status != TaskCompleted || originTask.EndTime.IsZero() || originTask.Error != nil || originTask.LocalPath != originPath {
		t.Fatalf("origin upload task did not reach completed state: %#v", originTask)
	}
	if _, ok := m.taskProgress[originTask.ID]; ok {
		t.Fatal("completed upload retained progress state")
	}
	if got := active.pendingUploads[txID]; got != activeTask.ID || activeTask.Status != TaskPending || !activeTask.EndTime.IsZero() {
		t.Fatalf("active session changed after origin completion: pending=%q task=%#v", got, activeTask)
	}
}

func TestSessionScopedTransferRepliesIgnoreMissingOrStaleOrigins(t *testing.T) {
	tests := []struct {
		name       string
		pendingMap func(*ServerSession) map[[4]byte]string
		reply      tea.Msg
	}{
		{
			name:       "download",
			pendingMap: func(session *ServerSession) map[[4]byte]string { return session.pendingDownloads },
			reply:      downloadReplyMsg{txID: [4]byte{9}},
		},
		{
			name:       "upload",
			pendingMap: func(session *ServerSession) map[[4]byte]string { return session.pendingUploads },
			reply:      uploadReplyMsg{txID: [4]byte{9}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := newTestModel(t)
			origin := newTestSession("origin")
			active := newTestSession("active")
			attachTransferAddressClient(m, origin, "origin.test:5500")
			attachTransferAddressClient(m, active, "active.test:6500")
			m.sessions = []*ServerSession{origin, active}
			m.activeSessionIndex = 1
			txID := [4]byte{9}
			activeTask := &Task{ID: "active-task", Status: TaskPending}
			m.taskManager.Add(activeTask)
			test.pendingMap(active)[txID] = activeTask.ID

			if _, cmd := m.Update(SessionMsg{SessionID: origin.ID, Msg: test.reply}); cmd != nil {
				t.Fatal("reply without an origin pending transaction returned a command")
			}
			if got := test.pendingMap(active)[txID]; got != activeTask.ID || activeTask.Status != TaskPending {
				t.Fatalf("active state changed for missing origin transaction: pending=%q task=%#v", got, activeTask)
			}

			m.sessions = []*ServerSession{active}
			m.activeSessionIndex = 0
			test.pendingMap(origin)[txID] = "stale-task"
			if _, cmd := m.Update(SessionMsg{SessionID: origin.ID, Msg: test.reply}); cmd != nil {
				t.Fatal("reply for a stale origin session returned a command")
			}
			if got := test.pendingMap(active)[txID]; got != activeTask.ID || activeTask.Status != TaskPending {
				t.Fatalf("active state changed for stale origin: pending=%q task=%#v", got, activeTask)
			}
		})
	}
}

func TestRemovingSessionFailsItsPendingTransfers(t *testing.T) {
	tests := []struct {
		name       string
		pendingMap func(*ServerSession) map[[4]byte]string
	}{
		{
			name:       "download",
			pendingMap: func(session *ServerSession) map[[4]byte]string { return session.pendingDownloads },
		},
		{
			name:       "upload",
			pendingMap: func(session *ServerSession) map[[4]byte]string { return session.pendingUploads },
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := newTestModel(t)
			origin := newTestSession("removed-origin")
			active := newTestSession("remaining-active")
			attachRecordingClient(m, origin)
			m.sessions = []*ServerSession{origin, active}
			m.activeSessionIndex = 1

			txID := [4]byte{7}
			originTask := &Task{ID: "removed-" + test.name, Status: TaskPending}
			activeTask := &Task{ID: "remaining-" + test.name, Status: TaskPending}
			m.taskManager.Add(originTask)
			m.taskManager.Add(activeTask)
			test.pendingMap(origin)[txID] = originTask.ID
			test.pendingMap(active)[txID] = activeTask.ID
			m.taskProgress[originTask.ID] = progress.New()
			m.taskProgress[activeTask.ID] = progress.New()

			m.removeSession(0)

			if len(m.sessions) != 1 || m.sessions[0] != active || m.activeSession() != active {
				t.Fatalf("remaining sessions = %#v, active index %d", m.sessions, m.activeSessionIndex)
			}
			if len(test.pendingMap(origin)) != 0 {
				t.Fatalf("removed session retained pending state: %#v", test.pendingMap(origin))
			}
			if originTask.Status != TaskFailed || !errors.Is(originTask.Error, errTransferSessionDisconnected) || originTask.EndTime.IsZero() {
				t.Fatalf("removed session task = %#v", originTask)
			}
			if _, ok := m.taskProgress[originTask.ID]; ok {
				t.Fatal("removed session task retained progress state")
			}
			if got := test.pendingMap(active)[txID]; got != activeTask.ID || activeTask.Status != TaskPending || !activeTask.EndTime.IsZero() {
				t.Fatalf("remaining session changed: pending=%q task=%#v", got, activeTask)
			}
			if _, ok := m.taskProgress[activeTask.ID]; !ok {
				t.Fatal("remaining session task lost progress state")
			}
		})
	}
}

func TestTransferRepliesFailMalformedOriginConnections(t *testing.T) {
	malformedOrigins := []struct {
		name  string
		apply func(*Model, *ServerSession)
	}{
		{
			name:  "nil client",
			apply: func(*Model, *ServerSession) {},
		},
		{
			name: "nil connection",
			apply: func(m *Model, session *ServerSession) {
				session.hlClient = hotline.NewClient(m.prefs.Username, m.logger)
			},
		},
		{
			name: "nil remote address",
			apply: func(m *Model, session *ServerSession) {
				conn := attachRecordingClient(m, session)
				session.hlClient.Connection = &transferAddressConn{Conn: conn}
			},
		},
		{
			name: "invalid remote address",
			apply: func(m *Model, session *ServerSession) {
				attachTransferAddressClient(m, session, "not-a-host-port")
			},
		},
	}
	transfers := []struct {
		name       string
		pendingMap func(*ServerSession) map[[4]byte]string
		reply      func([4]byte) tea.Msg
	}{
		{
			name:       "download",
			pendingMap: func(session *ServerSession) map[[4]byte]string { return session.pendingDownloads },
			reply:      func(txID [4]byte) tea.Msg { return downloadReplyMsg{txID: txID} },
		},
		{
			name:       "upload",
			pendingMap: func(session *ServerSession) map[[4]byte]string { return session.pendingUploads },
			reply:      func(txID [4]byte) tea.Msg { return uploadReplyMsg{txID: txID} },
		},
	}

	for _, transfer := range transfers {
		for _, malformed := range malformedOrigins {
			t.Run(transfer.name+"/"+malformed.name, func(t *testing.T) {
				m := newTestModel(t)
				origin := newTestSession("malformed-origin")
				active := newTestSession("healthy-active")
				attachTransferAddressClient(m, active, "active.test:6500")
				malformed.apply(m, origin)
				m.sessions = []*ServerSession{origin, active}
				m.activeSessionIndex = 1

				txID := [4]byte{6}
				originTask := &Task{ID: "malformed-origin-task", Status: TaskPending}
				activeTask := &Task{ID: "healthy-active-task", Status: TaskPending}
				m.taskManager.Add(originTask)
				m.taskManager.Add(activeTask)
				transfer.pendingMap(origin)[txID] = originTask.ID
				transfer.pendingMap(active)[txID] = activeTask.ID
				m.taskProgress[originTask.ID] = progress.New()
				m.taskProgress[activeTask.ID] = progress.New()

				if _, cmd := m.Update(SessionMsg{SessionID: origin.ID, Msg: transfer.reply(txID)}); cmd != nil {
					t.Fatal("malformed origin reply returned a worker command")
				}
				if len(transfer.pendingMap(origin)) != 0 {
					t.Fatalf("malformed origin retained pending state: %#v", transfer.pendingMap(origin))
				}
				if originTask.Status != TaskFailed || originTask.Error == nil ||
					!strings.Contains(originTask.Error.Error(), "file transfer session") || originTask.EndTime.IsZero() {
					t.Fatalf("malformed origin task = %#v", originTask)
				}
				if _, ok := m.taskProgress[originTask.ID]; ok {
					t.Fatal("malformed origin task retained progress state")
				}
				if got := transfer.pendingMap(active)[txID]; got != activeTask.ID || activeTask.Status != TaskPending || !activeTask.EndTime.IsZero() {
					t.Fatalf("healthy active session changed: pending=%q task=%#v", got, activeTask)
				}
				if _, ok := m.taskProgress[activeTask.ID]; !ok {
					t.Fatal("healthy active task lost progress state")
				}
			})
		}
	}
}

func TestReserveTransferTransactionAvoidsPendingCollisions(t *testing.T) {
	session := newTestSession("collisions")
	base := uint32(41)
	first := [4]byte{}
	second := [4]byte{}
	binary.BigEndian.PutUint32(first[:], base)
	binary.BigEndian.PutUint32(second[:], base+1)
	session.pendingDownloads[first] = "existing-download"
	session.pendingUploads[second] = "existing-upload"

	transaction := hotline.Transaction{ID: first}
	reserved, err := reserveTransferTransaction(session, transaction, "new-download", false)
	if err != nil {
		t.Fatalf("reserveTransferTransaction() error = %v", err)
	}
	wantID := [4]byte{}
	binary.BigEndian.PutUint32(wantID[:], base+2)
	if reserved.ID != wantID || session.pendingDownloads[wantID] != "new-download" {
		t.Fatalf("reserved transaction ID = %v, pending = %#v; want %v", reserved.ID, session.pendingDownloads, wantID)
	}
	if session.pendingDownloads[first] != "existing-download" || session.pendingUploads[second] != "existing-upload" {
		t.Fatalf("existing reservations changed: downloads=%#v uploads=%#v", session.pendingDownloads, session.pendingUploads)
	}
}

func TestReserveTransferTransactionHasBoundedFailure(t *testing.T) {
	session := newTestSession("full-collision-window")
	base := uint32(100)
	for offset := uint32(0); offset < maxTransferTransactionIDProbes; offset++ {
		id := [4]byte{}
		binary.BigEndian.PutUint32(id[:], base+offset)
		if offset%2 == 0 {
			session.pendingDownloads[id] = "download"
		} else {
			session.pendingUploads[id] = "upload"
		}
	}
	startID := [4]byte{}
	binary.BigEndian.PutUint32(startID[:], base)

	if _, err := reserveTransferTransaction(session, hotline.Transaction{ID: startID}, "unreserved", true); err == nil {
		t.Fatal("reserveTransferTransaction() succeeded through a full collision window")
	}
	for _, pending := range []map[[4]byte]string{session.pendingDownloads, session.pendingUploads} {
		for _, taskID := range pending {
			if taskID == "unreserved" {
				t.Fatal("failed reservation mutated pending state")
			}
		}
	}
}

func TestPerformFileTransferCloseFailuresRemoveOwnedArtifacts(t *testing.T) {
	wantCloseErr := errors.New("injected close failure")
	tests := []struct {
		name      string
		forkCount uint16
		resource  []byte
		failOpen  int
		wantError string
		wantOpens int
	}{
		{
			name:      "data file",
			forkCount: 2,
			failOpen:  1,
			wantError: "close downloaded file failed",
			wantOpens: 1,
		},
		{
			name:      "resource file",
			forkCount: 3,
			resource:  []byte("resource fork"),
			failOpen:  2,
			wantError: "close resource fork file failed",
			wantOpens: 2,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := validDownloadResponse(t, test.forkCount, []byte("data fork"), test.resource)
			conn := newScriptedTransferConn(response)
			m := newTestModel(t)
			m.networkDial = func(context.Context, string, string) (net.Conn, error) {
				return conn, nil
			}

			openCalls := 0
			opener := func(path string, flag int, mode os.FileMode) (downloadOutput, error) {
				openCalls++
				file, err := os.OpenFile(path, flag, mode)
				if err != nil {
					return nil, err
				}
				if openCalls == test.failOpen {
					return &failingCloseFile{File: file, err: wantCloseErr}, nil
				}
				return file, nil
			}

			downloadDir := t.TempDir()
			msg := m.performFileTransferWithOpener(
				"example.test:5500",
				downloadDir,
				"download",
				"file.bin",
				[4]byte{},
				0,
				opener,
			)

			status, ok := msg.(taskStatusMsg)
			if !ok || status.status != TaskFailed || !errors.Is(status.err, wantCloseErr) || !strings.Contains(status.err.Error(), test.wantError) {
				t.Fatalf("transfer status = %#v, want %q wrapping close failure", msg, test.wantError)
			}
			if openCalls != test.wantOpens {
				t.Fatalf("output open calls = %d, want %d", openCalls, test.wantOpens)
			}
			for _, path := range []string{
				filepath.Join(downloadDir, "file.bin"),
				filepath.Join(downloadDir, "._file.bin"),
			} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("failed download artifact %q remains: %v", path, err)
				}
			}
			if !conn.closed {
				t.Fatal("transfer connection was not closed")
			}
		})
	}
}

func TestSerializeInfoForkPropagatesReaderFailure(t *testing.T) {
	wantErr := errors.New("injected information fork read failure")
	data, err := serializeInfoFork(errorReader{err: wantErr}, [4]byte{})
	if data != nil || !errors.Is(err, wantErr) {
		t.Fatalf("serializeInfoFork() = (%x, %v), want nil data wrapping injected error", data, err)
	}
}

type failingCloseFile struct {
	*os.File
	err error
}

func (f *failingCloseFile) Close() error {
	closeErr := f.File.Close()
	return errors.Join(f.err, closeErr)
}

type errorReader struct {
	err error
}

func (r errorReader) Read([]byte) (int, error) { return 0, r.err }

type scriptedTransferConn struct {
	reader *bytes.Reader
	writes bytes.Buffer
	closed bool
}

type transferAddressConn struct {
	net.Conn
	remote net.Addr
}

func (c *transferAddressConn) RemoteAddr() net.Addr { return c.remote }

func attachTransferAddressClient(m *Model, session *ServerSession, address string) {
	conn := attachRecordingClient(m, session)
	session.hlClient.Connection = &transferAddressConn{Conn: conn, remote: transferTestAddr(address)}
}

func newScriptedTransferConn(response []byte) *scriptedTransferConn {
	return &scriptedTransferConn{reader: bytes.NewReader(response)}
}

func (c *scriptedTransferConn) Read(p []byte) (int, error)       { return c.reader.Read(p) }
func (c *scriptedTransferConn) Write(p []byte) (int, error)      { return c.writes.Write(p) }
func (c *scriptedTransferConn) Close() error                     { c.closed = true; return nil }
func (c *scriptedTransferConn) LocalAddr() net.Addr              { return transferTestAddr("local") }
func (c *scriptedTransferConn) RemoteAddr() net.Addr             { return transferTestAddr("remote") }
func (c *scriptedTransferConn) SetDeadline(time.Time) error      { return nil }
func (c *scriptedTransferConn) SetReadDeadline(time.Time) error  { return nil }
func (c *scriptedTransferConn) SetWriteDeadline(time.Time) error { return nil }

type transferTestAddr string

func (a transferTestAddr) Network() string { return "test" }
func (a transferTestAddr) String() string  { return string(a) }

func validDownloadResponse(t *testing.T, forkCount uint16, data, resource []byte) []byte {
	t.Helper()
	var response bytes.Buffer
	if _, err := response.Write(testFFOHeader(forkCount)); err != nil {
		t.Fatalf("write FFO header: %v", err)
	}
	if err := writeTestFork(&response, "INFO", []byte("metadata")); err != nil {
		t.Fatalf("write info fork: %v", err)
	}
	if err := writeTestFork(&response, "DATA", data); err != nil {
		t.Fatalf("write data fork: %v", err)
	}
	if forkCount == 3 {
		if err := writeTestFork(&response, "MACR", resource); err != nil {
			t.Fatalf("write resource fork: %v", err)
		}
	}
	return response.Bytes()
}

var _ io.Reader = errorReader{}
var _ net.Conn = (*scriptedTransferConn)(nil)
