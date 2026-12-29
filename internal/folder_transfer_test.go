package internal

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jhalter/hotline"
	"github.com/jhalter/hotline/hotlinetest"
)

func readFolderHandshake(conn net.Conn, refNum [4]byte) error {
	handshake := make([]byte, 16)
	if _, err := io.ReadFull(conn, handshake); err != nil {
		return err
	}
	want := append([]byte("HTXF"), refNum[:]...)
	want = append(want, 0, 0, 0, 0, 0, 1, 0, 0)
	if !bytes.Equal(handshake, want) {
		return errors.New("unexpected folder handshake")
	}
	return nil
}

func writeTestFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir for %s: %v", name, err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
}

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(got) != want {
		t.Fatalf("%s = %q, want %q", path, got, want)
	}
}

func testItemHeader(itemType uint16, segments ...string) []byte {
	body := binary.BigEndian.AppendUint16(nil, itemType)
	body = binary.BigEndian.AppendUint16(body, uint16(len(segments)))
	for _, segment := range segments {
		body = append(body, 0, 0, byte(len(segment)))
		body = append(body, segment...)
	}
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(body))), body...)
}

// TestFolderDownloadFromServer runs the client against the reference folder download server.
func TestFolderDownloadFromServer(t *testing.T) {
	serverRoot := filepath.Join(t.TempDir(), "Shared")
	writeTestFiles(t, serverRoot, map[string]string{
		"readme.txt":          "top level",
		"docs/guide.txt":      "nested guide",
		"docs/deep/notes.txt": "deeply nested",
		"empty.txt":           "",
	})
	if err := os.Mkdir(filepath.Join(serverRoot, "hollow"), 0o755); err != nil {
		t.Fatalf("mkdir hollow: %v", err)
	}
	itemCount, err := hotlinetest.FolderItemCount(serverRoot)
	if err != nil {
		t.Fatalf("FolderItemCount: %v", err)
	}
	refNum := [4]byte{9, 8, 7, 6}

	serverAddr, serverDone := startTransferServer(t, func(conn net.Conn) error {
		if err := readFolderHandshake(conn, refNum); err != nil {
			return err
		}
		return hotlinetest.ServeFolderDownload(conn, serverRoot)
	})

	m := newTestModel(t)
	collector := &messageCollector{}
	m.messageSink = collector.send
	downloadDir := filepath.Join(t.TempDir(), "downloads")
	// An existing folder of the same name must not be merged into.
	if err := os.MkdirAll(filepath.Join(downloadDir, "Shared"), 0o755); err != nil {
		t.Fatalf("mkdir conflict: %v", err)
	}

	msg := m.performFolderDownloadWithEffects(serverAddr, downloadDir, "folder-1", "Shared", refNum, itemCount, downloadFormat{}, openDownloadOutput, m.resolvedDialContext())
	status := msg.(taskStatusMsg)
	root := filepath.Join(downloadDir, "Shared (1)")
	if status.status != TaskCompleted || status.err != nil || status.path != root {
		t.Fatalf("folder download status = %#v", status)
	}
	assertServerDone(t, serverDone)

	assertFileContent(t, filepath.Join(root, "readme.txt"), "top level")
	assertFileContent(t, filepath.Join(root, "docs", "guide.txt"), "nested guide")
	assertFileContent(t, filepath.Join(root, "docs", "deep", "notes.txt"), "deeply nested")
	assertFileContent(t, filepath.Join(root, "empty.txt"), "")
	if info, err := os.Stat(filepath.Join(root, "hollow")); err != nil || !info.IsDir() {
		t.Fatalf("empty folder was not created: %v", err)
	}

	messages := collector.all()
	final := messages[len(messages)-1].(taskProgressMsg)
	wantBytes := int64(len("top level") + len("nested guide") + len("deeply nested"))
	if final.taskID != "folder-1" || final.items != 7 || final.bytes != wantBytes {
		t.Fatalf("final progress = %#v, want 7 items and %d bytes", final, wantBytes)
	}
}

func TestFolderDownloadRejectsUnsafeAndTruncatedItems(t *testing.T) {
	tests := []struct {
		name      string
		response  []byte
		wantError string
	}{
		{name: "parent traversal", response: testItemHeader(0, "..", "escape.txt"), wantError: "unsafe name"},
		{name: "path in name", response: testItemHeader(0, "a/../../b"), wantError: "unsafe name"},
		{name: "empty path", response: testItemHeader(1), wantError: "empty path"},
		{name: "truncated path", response: []byte{0, 6, 0, 0, 0, 1, 0, 0}, wantError: "truncated"},
		{name: "short header", response: []byte{0, 2, 0, 0}, wantError: "at least 4"},
		{name: "server hangs up early", response: nil, wantError: "item 1 of 2"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := newTestModel(t)
			m.messageSink = (&messageCollector{}).send
			conn := newScriptedTransferConn(test.response)
			root := filepath.Join(t.TempDir(), "root")
			if err := os.Mkdir(root, 0o755); err != nil {
				t.Fatalf("mkdir root: %v", err)
			}

			err := m.receiveFolderItems(conn, root, "task", 2, downloadFormat{}, openDownloadOutput)
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("receiveFolderItems() error = %v, want %q", err, test.wantError)
			}
			entries, readErr := os.ReadDir(filepath.Dir(root))
			if readErr != nil || len(entries) != 1 {
				t.Fatalf("entries beside root = %v (%v), want only root", entries, readErr)
			}
			if inside, _ := os.ReadDir(root); len(inside) != 0 {
				t.Fatalf("rejected item created %v", inside)
			}
		})
	}
}

func TestFolderDownloadKeepsCompletedItemsAndRemovesPartialFile(t *testing.T) {
	var response bytes.Buffer
	response.Write(testItemHeader(0, "done.txt"))
	response.Write([]byte{0, 0, 1, 0})
	response.Write(validDownloadResponse(t, 2, []byte("complete"), nil))
	response.Write(testItemHeader(0, "partial.txt"))
	response.Write([]byte{0, 0, 1, 0})
	response.Write(testFFOHeader(2))
	_ = writeTestFork(&response, "INFO", nil)
	_ = writeTestForkPrefix(&response, "DATA", 50, []byte("cut off"))

	m := newTestModel(t)
	m.messageSink = (&messageCollector{}).send
	root := t.TempDir()
	conn := newScriptedTransferConn(response.Bytes())

	err := m.receiveFolderItems(conn, root, "task", 2, downloadFormat{}, openDownloadOutput)
	if err == nil || !strings.Contains(err.Error(), `download "partial.txt"`) {
		t.Fatalf("receiveFolderItems() error = %v", err)
	}
	assertFileContent(t, filepath.Join(root, "done.txt"), "complete")
	if _, statErr := os.Stat(filepath.Join(root, "partial.txt")); !os.IsNotExist(statErr) {
		t.Fatalf("partial file was left behind: %v", statErr)
	}
	// send, next, send
	if got, want := conn.writes.Bytes(), []byte{0, 1, 0, 3, 0, 1}; !bytes.Equal(got, want) {
		t.Fatalf("client actions = %v, want %v", got, want)
	}
}

func TestScanUploadFolderOrdersParentsFirstAndSkipsHiddenEntries(t *testing.T) {
	root := t.TempDir()
	writeTestFiles(t, root, map[string]string{
		"b.txt":            "bb",
		"a/inner.txt":      "inner",
		"a/._inner.txt":    "sidecar",
		".hidden/file.txt": "hidden",
		".DS_Store":        "junk",
	})
	if err := os.Mkdir(filepath.Join(root, "empty"), 0o755); err != nil {
		t.Fatalf("mkdir empty: %v", err)
	}
	if err := os.Symlink(filepath.Join(root, "b.txt"), filepath.Join(root, "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	items, total, err := newTestModel(t).scanUploadFolder(root, false, sendMacRoman)
	if err != nil {
		t.Fatalf("scanUploadFolder() error = %v", err)
	}
	want := []folderUploadItem{
		{relPath: "a", isDir: true},
		{relPath: "a/inner.txt", size: 5},
		{relPath: "b.txt", size: 2},
		{relPath: "empty", isDir: true},
	}
	if !reflect.DeepEqual(items, want) || total != 7 {
		t.Fatalf("scanUploadFolder() = %#v, total %d", items, total)
	}

	if _, _, err := newTestModel(t).scanUploadFolder(filepath.Join(root, "missing"), false, sendMacRoman); err == nil {
		t.Fatal("scanUploadFolder() accepted a missing folder")
	}
}

// TestFolderUploadToServer runs the client against the reference folder upload server.
func TestFolderUploadToServer(t *testing.T) {
	localRoot := filepath.Join(t.TempDir(), "Album")
	writeTestFiles(t, localRoot, map[string]string{
		"cover.txt":         "cover art",
		"tracks/one.txt":    "first track",
		"tracks/two.txt":    "second track, resumed",
		"tracks/exists.txt": "local copy",
		".DS_Store":         "junk",
	})
	if err := os.Mkdir(filepath.Join(localRoot, "bonus"), 0o755); err != nil {
		t.Fatalf("mkdir bonus: %v", err)
	}
	if err := os.WriteFile(filepath.Join(localRoot, "._cover.txt"), testAppleDoubleResource([]byte("rsrc")), 0o600); err != nil {
		t.Fatalf("write sidecar: %v", err)
	}

	// The server already holds one file in full and the start of another.
	serverRoot := filepath.Join(t.TempDir(), "Album")
	writeTestFiles(t, serverRoot, map[string]string{
		"tracks/exists.txt":         "server copy",
		"tracks/two.txt.incomplete": "second track",
	})

	items, _, err := newTestModel(t).scanUploadFolder(localRoot, false, sendMacRoman)
	if err != nil {
		t.Fatalf("scanUploadFolder() error = %v", err)
	}
	refNum := [4]byte{1, 2, 3, 4}

	serverAddr, serverDone := startTransferServer(t, func(conn net.Conn) error {
		if err := readFolderHandshake(conn, refNum); err != nil {
			return err
		}
		return hotlinetest.ReceiveFolderUpload(conn, serverRoot, len(items))
	})

	m := newTestModel(t)
	collector := &messageCollector{}
	m.messageSink = collector.send
	msg := m.performFolderUploadWithDial(serverAddr, "upload-1", localRoot, items, refNum, sendMacRoman, m.resolvedDialContext(), false, 0)
	status := msg.(taskStatusMsg)
	if status.status != TaskCompleted || status.err != nil {
		t.Fatalf("folder upload status = %#v", status)
	}
	assertServerDone(t, serverDone)

	assertFileContent(t, filepath.Join(serverRoot, "cover.txt"), "cover art")
	assertFileContent(t, filepath.Join(serverRoot, "tracks", "one.txt"), "first track")
	assertFileContent(t, filepath.Join(serverRoot, "tracks", "two.txt"), "second track, resumed")
	assertFileContent(t, filepath.Join(serverRoot, "tracks", "exists.txt"), "server copy")
	if info, err := os.Stat(filepath.Join(serverRoot, "bonus")); err != nil || !info.IsDir() {
		t.Fatalf("empty folder was not created on the server: %v", err)
	}
	if _, err := os.Stat(filepath.Join(serverRoot, ".DS_Store")); !os.IsNotExist(err) {
		t.Fatalf("hidden file was uploaded: %v", err)
	}

	messages := collector.all()
	final := messages[len(messages)-1].(taskProgressMsg)
	var wantBytes int64
	for _, item := range items {
		wantBytes += item.size
	}
	if final.items != len(items) || final.bytes != wantBytes {
		t.Fatalf("final progress = %#v, want %d items and %d bytes", final, len(items), wantBytes)
	}
}

func TestFolderUploadRejectsUnexpectedServerActions(t *testing.T) {
	localRoot := t.TempDir()
	writeTestFiles(t, localRoot, map[string]string{"file.txt": "data"})
	fileItems := []folderUploadItem{{relPath: "file.txt", size: 4}}
	moreItems := append(fileItems[:1:1], folderUploadItem{relPath: "more", isDir: true})
	tests := []struct {
		name      string
		items     []folderUploadItem
		response  []byte
		wantError string
	}{
		{name: "bad opening", items: fileItems, response: []byte{0, 1}, wantError: "opening folder action"},
		{name: "no opening", items: fileItems, response: nil, wantError: "read server request failed"},
		{name: "unknown action", items: fileItems, response: []byte{0, 3, 0, 9}, wantError: "unexpected folder action 9"},
		{name: "send for folder", items: []folderUploadItem{{relPath: "dir", isDir: true}}, response: []byte{0, 3, 0, 1}, wantError: "for folder"},
		{name: "missing acknowledgement", items: moreItems, response: []byte{0, 3, 0, 1}, wantError: "after \"file.txt\" failed"},
		{name: "half an acknowledgement", items: fileItems, response: []byte{0, 3, 0, 1, 0}, wantError: "after \"file.txt\" failed"},
		{name: "malformed resume data", items: fileItems, response: []byte{0, 3, 0, 2, 0, 2, 0, 0}, wantError: "malformed resume data"},
		{name: "resume beyond file", items: fileItems, response: append([]byte{0, 3, 0, 2}, testResumeData(99)...), wantError: "resume offset 99"},
		{name: "vanished file", items: []folderUploadItem{{relPath: "gone.txt"}}, response: []byte{0, 3, 0, 1}, wantError: "open file failed"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := newTestModel(t)
			m.messageSink = (&messageCollector{}).send
			err := m.sendFolderItems(newScriptedTransferConn(test.response), localRoot, "task", test.items, sendMacRoman, false)
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("sendFolderItems() error = %v, want %q", err, test.wantError)
			}
		})
	}
}

func testResumeData(dataOffset uint32) []byte {
	resume := make([]byte, folderResumeHeaderSize+folderResumeForkEntrySize)
	copy(resume[0:4], "RFLT")
	binary.BigEndian.PutUint16(resume[40:42], 1)
	copy(resume[42:46], "DATA")
	binary.BigEndian.PutUint32(resume[46:50], dataOffset)
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(resume))), resume...)
}

func TestFolderTransferWorkersReportConnectionFailures(t *testing.T) {
	m := newTestModel(t)
	serverAddr := closedTransferServerAddr(t)
	downloadDir := t.TempDir()

	download := m.performFolderDownloadWithEffects(serverAddr, downloadDir, "down", "Folder", [4]byte{}, 1, downloadFormat{}, openDownloadOutput, m.resolvedDialContext()).(taskStatusMsg)
	if download.status != TaskFailed || !strings.Contains(download.err.Error(), "connection failed") {
		t.Fatalf("download status = %#v", download)
	}
	if entries, _ := os.ReadDir(downloadDir); len(entries) != 0 {
		t.Fatalf("failed connection created %v", entries)
	}
	unsafe := m.performFolderDownloadWithEffects(serverAddr, downloadDir, "down", "../Folder", [4]byte{}, 1, downloadFormat{}, openDownloadOutput, m.resolvedDialContext()).(taskStatusMsg)
	if unsafe.status != TaskFailed || !strings.Contains(unsafe.err.Error(), "invalid download path") {
		t.Fatalf("unsafe download status = %#v", unsafe)
	}

	upload := m.performFolderUploadWithDial(serverAddr, "up", t.TempDir(), nil, [4]byte{}, sendMacRoman, m.resolvedDialContext(), false, 0).(taskStatusMsg)
	if upload.status != TaskFailed || !strings.Contains(upload.err.Error(), "connection failed") {
		t.Fatalf("upload status = %#v", upload)
	}
}

func TestFolderUploadRejectsResumeOfMissingResourceFork(t *testing.T) {
	root := t.TempDir()
	writeTestFiles(t, root, map[string]string{"a": "data"})
	resume, err := (hotline.FileResumeData{Forks: []hotline.ForkOffset{
		{Fork: hotline.ForkTypeDATA, Offset: 4},
		{Fork: hotline.ForkTypeMACR, Offset: 7},
	}}).MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	reply := binary.BigEndian.AppendUint16([]byte{0, 3, 0, 2}, uint16(len(resume)))
	reply = append(reply, resume...)
	for _, large := range []bool{false, true} {
		m := newTestModel(t)
		conn := newScriptedTransferConn(reply)
		err := m.sendFolderItems(conn, root, "task", []folderUploadItem{{relPath: "a", size: 4}}, sendMacRoman, large)
		if err == nil || !strings.Contains(err.Error(), "resume offset 7 is outside the 0 byte resource fork") {
			t.Fatalf("large=%t error=%v", large, err)
		}
		if bytes.Contains(conn.writes.Bytes(), []byte("FILP")) {
			t.Fatal("sent a flattened object for an incompatible resume")
		}
	}
}
