package internal

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
)

func TestFilesScreenDownloadsSelectedFolderWithCtrlD(t *testing.T) {
	m := newTestModel(t)
	screen := NewFilesScreen(m)
	screen.SetFilePath([]string{"Top"})
	screen.list.SetItems([]list.Item{
		fileItem{name: "Album", isFolder: true},
		fileItem{name: "song.mp3"},
	})

	_, cmd := screen.Update(ctrlKey('d'))
	got := runCommandAs[FilesDownloadMsg](t, cmd)
	if got.FileName != "Album" || !got.IsFolder || len(got.FilePath) != 1 || got.FilePath[0] != "Top" {
		t.Fatalf("folder download request = %#v", got)
	}
	screen.list.Select(1)
	_, cmd = screen.Update(ctrlKey('d'))
	if got := runCommandAs[FilesDownloadMsg](t, cmd); got.FileName != "song.mp3" || got.IsFolder {
		t.Fatalf("file download request = %#v", got)
	}
}

func TestFilesScreenBackspaceGoesUpAFolder(t *testing.T) {
	m := newTestModel(t)
	screen := NewFilesScreen(m)
	backspace := specialKey(tea.KeyBackspace)
	if _, cmd := screen.Update(backspace); cmd != nil {
		t.Fatal("backspace at the top of the files did something")
	}

	screen.SetFilePath([]string{"Top", "Sub"})
	// A file may have any name, even the one the back entry used to have.
	screen.SetFiles([]hotline.FileNameWithInfo{{Name: []byte("<- Back"), Type: "TEXT"}})
	if len(screen.list.Items()) != 1 {
		t.Fatalf("items = %#v, want only the folder's file", screen.list.Items())
	}
	_, cmd := screen.Update(backspace)
	got := runCommandAs[FilesNavigateMsg](t, cmd)
	if len(got.Path) != 1 || got.Path[0] != "Top" {
		t.Fatalf("backspace navigated to %#v, want [Top]", got.Path)
	}
	if screen.filePath[1] != "Sub" {
		t.Fatal("going up changed the screen's path before the server answered")
	}

	_, cmd = screen.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := runCommandAs[FilesDownloadMsg](t, cmd); got.FileName != "<- Back" {
		t.Fatalf("enter on a file named like the old back entry = %#v", got)
	}
}

func TestFilesScreenTitleIsABreadcrumb(t *testing.T) {
	m := newTestModel(t)
	m.width, m.height = 100, 30
	screen := NewFilesScreen(m)
	screen.SetSize(m.width, m.height)
	if got := screen.title(); got != "Files" {
		t.Fatalf("top-level title = %q", got)
	}
	screen.SetFilePath([]string{"Mac Software", "Utilities"})
	if got := screen.title(); got != "Files › Mac Software › Utilities" {
		t.Fatalf("folder title = %q", got)
	}
	view := ansi.Strip(screen.View().Content)
	if !strings.Contains(view, "╭─ Files › Mac Software › Utilities ─") {
		t.Fatalf("breadcrumb is not in the panel's top border:\n%s", view)
	}

	// A path too long for the window keeps where the user is.
	screen.SetFilePath([]string{strings.Repeat("Deep ", 30), "Here"})
	got := screen.title()
	if !strings.HasPrefix(got, "Files › …") || !strings.HasSuffix(got, " › Here") || ansi.StringWidth(got) > m.width-12 {
		t.Fatalf("long breadcrumb = %q", got)
	}
}

func TestFolderDownloadRequestAndReplyStartTransfer(t *testing.T) {
	m := newTestModel(t)
	session := activateTestSessionScreen(m, "folder-download", ScreenFiles)
	conn := attachRecordingClient(m, session)

	cmd := m.handleFilesDownloadMsg(FilesDownloadMsg{FileName: "Album", FilePath: []string{"Music"}, IsFolder: true})
	result := runOutboxAs[transferRequestResultMsg](t, m, session, batched(t, cmd, 1))
	if result.err != nil {
		t.Fatalf("send error = %v", result.err)
	}
	sent := conn.transactions(t)
	if len(sent) != 1 || sent[0].Type != hotline.TranDownloadFldr ||
		string(sent[0].Field(hotline.FieldFileName).Data) != "Album" ||
		!bytes.Equal(sent[0].Field(hotline.FieldFilePath).Data, mustFilePath(t, "Music")) {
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

func TestRejectedTransfersFailTheirTasks(t *testing.T) {
	for name, tc := range map[string]struct {
		upload, folder bool
	}{
		"folder download": {folder: true},
		"folder upload":   {folder: true, upload: true},
		"file upload":     {upload: true},
	} {
		upload := tc.upload
		m := newTestModel(t)
		session := activateTestSessionScreen(m, "rejected", ScreenServerUI)
		collector := &messageCollector{}
		m.messageSink = collector.send
		task := &Task{ID: "rejected-task", Status: TaskPending, IsFolder: tc.folder}
		m.taskManager.Add(task)
		txID := uint32(7)
		handler := m.HandleDownloadFolder
		if upload {
			session.pendingUploads[txID] = task.ID
			handler = m.HandleUploadFolder
			if !tc.folder {
				handler = m.HandleUploadFile
			}
		} else {
			session.pendingDownloads[txID] = task.ID
		}

		reply := &hotline.Transaction{ID: txID, ErrorCode: 1, Fields: []hotline.Field{
			hotline.NewField(hotline.FieldError, []byte("You are not allowed to transfer folders.")),
		}}
		if _, err := m.makeSessionHandler(session.ID, handler)(context.Background(), nil, reply); err != nil {
			t.Fatalf("handler error = %v", err)
		}
		scoped := onlyScopedMessage(t, collector.all(), session.ID)
		_, _ = m.Update(SessionMsg{SessionID: session.ID, Msg: scoped})

		if task.Status != TaskFailed || task.Error == nil || !strings.Contains(task.Error.Error(), "not allowed") {
			t.Fatalf("%s: task = %#v", name, task)
		}
		if len(session.pendingDownloads)+len(session.pendingUploads) != 0 {
			t.Fatalf("%s: pending transfers were not cleared", name)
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
	result := runOutboxAs[transferRequestResultMsg](t, m, session, batched(t, cmd, 1))
	sent := conn.transactions(t)
	if len(sent) != 1 || sent[0].Type != hotline.TranUploadFldr ||
		string(sent[0].Field(hotline.FieldFileName).Data) != "Album" ||
		!bytes.Equal(sent[0].Field(hotline.FieldFolderItemCount).Data, []byte{0, 2}) ||
		!bytes.Equal(sent[0].Field(hotline.FieldTransferSize).Data, []byte{0xff, 0xff, 0xff, 0xff}) ||
		!bytes.Equal(sent[0].Field(hotline.FieldFilePath).Data, mustFilePath(t, "Uploads")) {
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

func TestFilesCursorStartsAtTheTopOrOnTheFolderLeft(t *testing.T) {
	m := newTestModel(t)
	screen := NewFilesScreen(m)
	folder := func(name string) hotline.FileNameWithInfo {
		return hotline.FileNameWithInfo{Name: []byte(name), Type: "fldr"}
	}
	selected := func() string { return screen.list.SelectedItem().(fileItem).name }

	screen.SetFiles([]hotline.FileNameWithInfo{folder("A"), folder("B"), folder("C")})
	screen.list.Select(2)
	// The same folder listed again keeps the cursor.
	screen.SetFilePath(nil)
	screen.SetFiles([]hotline.FileNameWithInfo{folder("A"), folder("B"), folder("C")})
	if got := selected(); got != "C" {
		t.Fatalf("relisting the folder moved the cursor to %q", got)
	}

	// Opening C starts at its top, not on the row C was on.
	screen.SetFilePath([]string{"C"})
	screen.SetFiles([]hotline.FileNameWithInfo{folder("x"), folder("y"), folder("z")})
	if got := selected(); got != "x" {
		t.Fatalf("a new folder's cursor is on %q, want the top", got)
	}

	// Going back up puts the cursor on C.
	screen.SetFilePath(nil)
	screen.SetFiles([]hotline.FileNameWithInfo{folder("A"), folder("B"), folder("C")})
	if got := selected(); got != "C" {
		t.Fatalf("after going up the cursor is on %q, want the folder left", got)
	}
}
