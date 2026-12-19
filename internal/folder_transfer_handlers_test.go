package internal

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/bubbles/v2/list"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/mobius/hotline"
)

func TestFilesScreenDownloadsSelectedFolderWithCtrlD(t *testing.T) {
	m := newTestModel(t)
	screen := NewFilesScreen(m)
	screen.SetFilePath([]string{"Top"})
	screen.list.SetItems([]list.Item{
		fileItem{name: "<- Back", isFolder: true},
		fileItem{name: "Album", isFolder: true},
		fileItem{name: "song.mp3"},
	})

	if _, cmd := screen.Update(ctrlKey('d')); cmd != nil {
		t.Fatal("ctrl+d on the back entry started a download")
	}
	screen.list.Select(1)
	_, cmd := screen.Update(ctrlKey('d'))
	got := runCommandAs[FilesDownloadMsg](t, cmd)
	if got.FileName != "Album" || !got.IsFolder || len(got.FilePath) != 1 || got.FilePath[0] != "Top" {
		t.Fatalf("folder download request = %#v", got)
	}
	screen.list.Select(2)
	_, cmd = screen.Update(ctrlKey('d'))
	if got := runCommandAs[FilesDownloadMsg](t, cmd); got.FileName != "song.mp3" || got.IsFolder {
		t.Fatalf("file download request = %#v", got)
	}
}

func TestFolderDownloadRequestAndReplyStartTransfer(t *testing.T) {
	m := newTestModel(t)
	session := activateTestSessionScreen(m, "folder-download", ScreenFiles)
	conn := attachRecordingClient(m, session)

	cmd := m.handleFilesDownloadMsg(FilesDownloadMsg{FileName: "Album", FilePath: []string{"Music"}, IsFolder: true})
	result := runOutboxAs[transferRequestResultMsg](t, m, session, cmd)
	if result.err != nil {
		t.Fatalf("send error = %v", result.err)
	}
	sent := conn.transactions(t)
	if len(sent) != 1 || sent[0].Type != hotline.TranDownloadFldr ||
		string(sent[0].GetField(hotline.FieldFileName).Data) != "Album" ||
		!bytes.Equal(sent[0].GetField(hotline.FieldFilePath).Data, hotline.EncodeFilePath("Music")) {
		t.Fatalf("sent transactions = %#v", sent)
	}
	task := m.taskManager.Get(result.taskID)
	if task == nil || !task.IsFolder || task.Status != TaskPending {
		t.Fatalf("task = %#v", task)
	}

	// The reply is parsed by the transaction handler and routed by session.
	collector := &messageCollector{}
	m.messageSink = collector.send
	reply := &hotline.Transaction{ID: result.txID, Fields: []hotline.Field{
		hotline.NewField(hotline.FieldRefNum, []byte{1, 2, 3, 4}),
		hotline.NewField(hotline.FieldTransferSize, []byte{0, 0, 4, 0}),
		hotline.NewField(hotline.FieldFolderItemCount, []byte{0, 5}),
	}}
	if _, err := m.makeSessionHandler(session.ID, m.HandleDownloadFolder)(context.Background(), nil, reply); err != nil {
		t.Fatalf("HandleDownloadFolder() error = %v", err)
	}
	scoped := onlyScopedMessage(t, collector.all(), session.ID)
	want := folderDownloadReplyMsg{txID: result.txID, refNum: [4]byte{1, 2, 3, 4}, transferSize: 1024, itemCount: 5}
	if scoped != want {
		t.Fatalf("reply message = %#v, want %#v", scoped, want)
	}

	_, cmd = m.Update(SessionMsg{SessionID: session.ID, Msg: scoped})
	if cmd == nil {
		t.Fatal("folder download reply did not start a transfer")
	}
	if task.Status != TaskActive || task.TotalBytes != 1024 || task.TotalItems != 5 || len(session.pendingDownloads) != 0 {
		t.Fatalf("task after reply = %#v, pending = %v", task, session.pendingDownloads)
	}

	if _, err := m.HandleDownloadFolder(context.Background(), nil, &hotline.Transaction{}); err == nil {
		t.Fatal("HandleDownloadFolder() accepted a reply without required fields")
	}
}

func TestRejectedFolderTransfersFailTheirTasks(t *testing.T) {
	for _, upload := range []bool{false, true} {
		m := newTestModel(t)
		session := activateTestSessionScreen(m, "rejected", ScreenServerUI)
		collector := &messageCollector{}
		m.messageSink = collector.send
		task := &Task{ID: "rejected-task", Status: TaskPending, IsFolder: true}
		m.taskManager.Add(task)
		txID := [4]byte{0, 0, 0, 7}
		handler := m.HandleDownloadFolder
		if upload {
			session.pendingUploads[txID] = task.ID
			handler = m.HandleUploadFolder
		} else {
			session.pendingDownloads[txID] = task.ID
		}

		reply := &hotline.Transaction{ID: txID, ErrorCode: [4]byte{0, 0, 0, 1}, Fields: []hotline.Field{
			hotline.NewField(hotline.FieldError, []byte("You are not allowed to transfer folders.")),
		}}
		if _, err := m.makeSessionHandler(session.ID, handler)(context.Background(), nil, reply); err != nil {
			t.Fatalf("handler error = %v", err)
		}
		scoped := onlyScopedMessage(t, collector.all(), session.ID)
		_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: scoped})

		if task.Status != TaskFailed || task.Error == nil || !strings.Contains(task.Error.Error(), "not allowed") {
			t.Fatalf("upload=%v: task = %#v", upload, task)
		}
		if len(session.pendingDownloads)+len(session.pendingUploads) != 0 {
			t.Fatalf("upload=%v: pending transfers were not cleared", upload)
		}
	}
}

func TestFolderUploadPreparedSendsRequestAndReplyStartsTransfer(t *testing.T) {
	m := newTestModel(t)
	session := activateTestSessionScreen(m, "folder-upload", ScreenFiles)
	conn := attachRecordingClient(m, session)
	items := []folderUploadItem{{relPath: "a", isDir: true}, {relPath: "a/b.txt", size: 10}}

	_, cmd := m.Update(fileUploadPreparedMsg{
		sessionID: session.ID,
		localPath: "/local/Album",
		filePath:  []string{"Uploads"},
		fileName:  "Album",
		fileSize:  1 << 40, // larger than the 32-bit size field
		isFolder:  true,
		items:     items,
	})
	result := runOutboxAs[transferRequestResultMsg](t, m, session, cmd)
	sent := conn.transactions(t)
	if len(sent) != 1 || sent[0].Type != hotline.TranUploadFldr ||
		string(sent[0].GetField(hotline.FieldFileName).Data) != "Album" ||
		!bytes.Equal(sent[0].GetField(hotline.FieldFolderItemCount).Data, []byte{0, 2}) ||
		!bytes.Equal(sent[0].GetField(hotline.FieldTransferSize).Data, []byte{0xff, 0xff, 0xff, 0xff}) ||
		!bytes.Equal(sent[0].GetField(hotline.FieldFilePath).Data, hotline.EncodeFilePath("Uploads")) {
		t.Fatalf("sent transactions = %#v", sent)
	}
	task := m.taskManager.Get(result.taskID)
	if task == nil || !task.IsFolder || task.TotalItems != 2 || len(task.uploadItems) != 2 {
		t.Fatalf("task = %#v", task)
	}

	collector := &messageCollector{}
	m.messageSink = collector.send
	reply := &hotline.Transaction{ID: result.txID, Fields: []hotline.Field{hotline.NewField(hotline.FieldRefNum, []byte{4, 3, 2, 1})}}
	if _, err := m.makeSessionHandler(session.ID, m.HandleUploadFolder)(context.Background(), nil, reply); err != nil {
		t.Fatalf("HandleUploadFolder() error = %v", err)
	}
	scoped := onlyScopedMessage(t, collector.all(), session.ID)
	_, cmd = m.Update(SessionMsg{SessionID: session.ID, Msg: scoped})
	if cmd == nil || task.Status != TaskActive || task.uploadItems != nil {
		t.Fatalf("folder upload reply did not start the transfer: task = %#v", task)
	}
}

func TestFilePickerUploadsFoldersOnlyWithUploadKey(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "album")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(folder, "song.txt"), []byte("la"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	m := newTestModel(t)

	// ctrl+u selects the highlighted folder and remembers where it was chosen.
	screen := NewFilePickerScreen(dir, m)
	_, _ = screen.Update(screen.Init()())
	_, cmd := screen.Update(ctrlKey('u'))
	selected := runCommandAs[FilePickerFileSelectedMsg](t, cmd)
	if selected.Path != folder || screen.GetLastLocation() != dir {
		t.Fatalf("selection = %q, last location = %q", selected.Path, screen.GetLastLocation())
	}

	// enter only opens the folder; a later ctrl+u uploads the file inside.
	screen = NewFilePickerScreen(dir, m)
	_, _ = screen.Update(screen.Init()())
	_, cmd = screen.Update(keyPress("enter"))
	if screen.filePicker.CurrentDirectory != folder {
		t.Fatalf("enter did not open the folder: %q", screen.filePicker.CurrentDirectory)
	}
	msg := cmd()
	if _, isSelection := msg.(FilePickerFileSelectedMsg); isSelection {
		t.Fatal("enter selected the folder for upload")
	}
	_, _ = screen.Update(msg)
	_, cmd = screen.Update(ctrlKey('u'))
	selected = runCommandAs[FilePickerFileSelectedMsg](t, cmd)
	if selected.Path != filepath.Join(folder, "song.txt") || screen.GetLastLocation() != folder {
		t.Fatalf("file selection = %q, last location = %q", selected.Path, screen.GetLastLocation())
	}
}

func TestTasksScreenShowsFolderItemCounts(t *testing.T) {
	m := newTestModel(t)
	m.taskManager.Add(&Task{ID: "active", FileName: "Album", Status: TaskActive, IsFolder: true, TotalItems: 9, TotalBytes: 100})
	m.taskManager.Add(&Task{ID: "done", FileName: "Docs", Status: TaskCompleted, IsFolder: true, TotalItems: 4})
	_, _ = m.Update(taskProgressMsg{taskID: "active", bytes: 50, items: 3})

	view := ansi.Strip(NewTasksScreen(m).View().Content)
	if !strings.Contains(view, "3 / 9 items") || !strings.Contains(view, "4 items") {
		t.Fatalf("tasks view omitted folder item counts: %q", view)
	}
}
