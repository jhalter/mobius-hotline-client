package internal

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveDownloadPath(t *testing.T) {
	dir := t.TempDir()

	got, err := resolveDownloadPath(dir, "archive.tar.gz", true)
	if err != nil {
		t.Fatalf("resolveDownloadPath() error = %v", err)
	}
	want := filepath.Join(dir, "archive.tar.gz")
	if got != want {
		t.Fatalf("resolveDownloadPath() = %q, want %q", got, want)
	}

	if err := os.WriteFile(want, []byte("one"), 0o600); err != nil {
		t.Fatalf("write conflict file: %v", err)
	}
	second := filepath.Join(dir, "archive.tar (1).gz")
	if err := os.WriteFile(second, []byte("two"), 0o600); err != nil {
		t.Fatalf("write second conflict file: %v", err)
	}

	got, err = resolveDownloadPath(dir, "archive.tar.gz", true)
	if err != nil {
		t.Fatalf("resolveDownloadPath() with conflicts error = %v", err)
	}
	want = filepath.Join(dir, "archive.tar (2).gz")
	if got != want {
		t.Fatalf("resolveDownloadPath() with conflicts = %q, want %q", got, want)
	}
}

func TestResolveDownloadPathAvoidsOrphanedSidecar(t *testing.T) {
	dir := t.TempDir()
	// A sidecar left behind after its data file was moved away.
	if err := os.WriteFile(filepath.Join(dir, "._About This Area"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "._About This Area (1)"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}

	got, err := resolveDownloadPath(dir, "About This Area", true)
	if err != nil {
		t.Fatalf("resolveDownloadPath() error = %v", err)
	}
	if want := filepath.Join(dir, "About This Area (2)"); got != want {
		t.Fatalf("resolveDownloadPath() = %q, want %q", got, want)
	}

	// Without sidecars in play the orphan is no obstacle.
	got, err = resolveDownloadPath(dir, "About This Area", false)
	if err != nil {
		t.Fatalf("resolveDownloadPath() without sidecars error = %v", err)
	}
	if want := filepath.Join(dir, "About This Area"); got != want {
		t.Fatalf("resolveDownloadPath() without sidecars = %q, want %q", got, want)
	}
}

func TestResolveDownloadPathRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	for _, fileName := range []string{"", ".", "..", "../escape", "sub/file", `sub\file`, filepath.Join(string(filepath.Separator), "tmp", "escape")} {
		t.Run(fileName, func(t *testing.T) {
			if path, err := resolveDownloadPath(dir, fileName, true); err == nil {
				t.Fatalf("resolveDownloadPath(%q) = %q, want error", fileName, path)
			}
		})
	}
}

func TestProgressCopiesExactSizeAndEmitsFinalProgress(t *testing.T) {
	tests := []struct {
		name string
		copy func(*Model, io.Writer, io.Reader, int64, string) error
	}{
		{name: "download", copy: (*Model).copyWithProgress},
		{name: "upload", copy: (*Model).copyWithProgressUpload},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newTestModel(t)
			collector := &messageCollector{}
			m.messageSink = collector.send
			var dst bytes.Buffer

			if err := tt.copy(m, &dst, bytes.NewBufferString("payload-extra"), 7, "task-1"); err != nil {
				t.Fatalf("copy error = %v", err)
			}
			if got := dst.String(); got != "payload" {
				t.Fatalf("copied %q, want payload", got)
			}
			messages := collector.all()
			progress, ok := onlyMessage(t, messages).(taskProgressMsg)
			if !ok {
				t.Fatalf("emitted %T, want taskProgressMsg", messages[0])
			}
			if progress.taskID != "task-1" || progress.bytes != 7 {
				t.Fatalf("progress = %#v, want task-1 at 7 bytes", progress)
			}
		})
	}
}

func TestProgressCopiesRejectShortInputAndWrites(t *testing.T) {
	tests := []struct {
		name string
		copy func(*Model, io.Writer, io.Reader, int64, string) error
	}{
		{name: "download", copy: (*Model).copyWithProgress},
		{name: "upload", copy: (*Model).copyWithProgressUpload},
	}

	for _, tt := range tests {
		t.Run(tt.name+" unexpected EOF", func(t *testing.T) {
			m := newTestModel(t)
			err := tt.copy(m, io.Discard, bytes.NewBufferString("short"), 10, "task-1")
			if !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("copy error = %v, want %v", err, io.ErrUnexpectedEOF)
			}
		})

		t.Run(tt.name+" short write", func(t *testing.T) {
			m := newTestModel(t)
			err := tt.copy(m, shortWriter{}, bytes.NewBufferString("payload"), 7, "task-1")
			if !errors.Is(err, io.ErrShortWrite) {
				t.Fatalf("copy error = %v, want %v", err, io.ErrShortWrite)
			}
		})
	}
}

func TestProgressCopiesRejectStalledReadersAndWriteErrors(t *testing.T) {
	wantErr := errors.New("injected write failure")
	tests := []struct {
		name string
		copy func(*Model, io.Writer, io.Reader, int64, string) error
	}{
		{name: "download", copy: (*Model).copyWithProgress},
		{name: "upload", copy: (*Model).copyWithProgressUpload},
	}

	for _, tt := range tests {
		t.Run(tt.name+" stalled reader", func(t *testing.T) {
			m := newTestModel(t)
			if err := tt.copy(m, io.Discard, stalledReader{}, 1, "task-1"); !errors.Is(err, io.ErrNoProgress) {
				t.Fatalf("copy error = %v, want %v", err, io.ErrNoProgress)
			}
		})

		t.Run(tt.name+" writer error", func(t *testing.T) {
			m := newTestModel(t)
			if err := tt.copy(m, errorWriter{err: wantErr}, bytes.NewBufferString("x"), 1, "task-1"); !errors.Is(err, wantErr) {
				t.Fatalf("copy error = %v, want %v", err, wantErr)
			}
		})
	}
}

type shortWriter struct{}

func (shortWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	return len(p) - 1, nil
}

type stalledReader struct{}

func (stalledReader) Read([]byte) (int, error) { return 0, nil }

type errorWriter struct {
	err error
}

func (w errorWriter) Write([]byte) (int, error) { return 0, w.err }

func TestWriteAppleDoubleHeaderMatchesResourceOffset(t *testing.T) {
	m := newTestModel(t)
	var got bytes.Buffer
	const resourceSize = uint32(4096)

	if err := m.writeAppleDoubleHeader(&got, resourceSize); err != nil {
		t.Fatalf("writeAppleDoubleHeader() error = %v", err)
	}
	header := got.Bytes()
	if len(header) != 82 {
		t.Fatalf("header length = %d, want 82", len(header))
	}
	if binary.BigEndian.Uint32(header[0:4]) != 0x00051607 {
		t.Fatalf("magic = %#x, want %#x", binary.BigEndian.Uint32(header[0:4]), uint32(0x00051607))
	}
	if binary.BigEndian.Uint32(header[30:34]) != 82 {
		t.Fatalf("resource offset = %d, want 82", binary.BigEndian.Uint32(header[30:34]))
	}
	if binary.BigEndian.Uint32(header[34:38]) != resourceSize {
		t.Fatalf("resource size = %d, want %d", binary.BigEndian.Uint32(header[34:38]), resourceSize)
	}
}

func TestCreateInfoForkHasConsistentSize(t *testing.T) {
	m := newTestModel(t)
	path := filepath.Join(t.TempDir(), "picture.png")
	if err := os.WriteFile(path, []byte("png"), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat file: %v", err)
	}

	fork, err := m.createInfoFork(info, sendMacRoman)
	if err != nil {
		t.Fatalf("createInfoFork() error = %v", err)
	}
	if len(fork) < 16 {
		t.Fatalf("info fork length = %d, want at least 16", len(fork))
	}
	if got := string(fork[:4]); got != "INFO" {
		t.Fatalf("fork type = %q, want INFO", got)
	}
	if got, want := binary.BigEndian.Uint32(fork[12:16]), uint32(len(fork)-16); got != want {
		t.Fatalf("declared data size = %d, want %d", got, want)
	}
}

func TestSendFlattenedFileObjectSerializesDataFork(t *testing.T) {
	m := newTestModel(t)
	collector := &messageCollector{}
	m.messageSink = collector.send
	path := filepath.Join(t.TempDir(), "payload.txt")
	payload := []byte("hello flattened file")
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatalf("write payload: %v", err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("open payload: %v", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		t.Fatalf("stat payload: %v", err)
	}
	conn := &recordingConn{}

	upload, err := m.prepareFlattenedUpload(file, info, path, resumeOffsets{}, sendMacRoman)
	if err != nil {
		t.Fatalf("prepareFlattenedUpload() error = %v", err)
	}
	defer upload.Close()
	if err := m.sendFlattenedUpload(conn, upload, transferProgress{taskID: "task-1"}); err != nil {
		t.Fatalf("sendFlattenedUpload() error = %v", err)
	}
	conn.mu.Lock()
	serialized := append([]byte(nil), conn.buffer.Bytes()...)
	conn.mu.Unlock()
	if len(serialized) <= 40 || binary.BigEndian.Uint16(serialized[22:24]) != 2 {
		t.Fatalf("flattened object header = %v", serialized)
	}
	if !bytes.Contains(serialized, []byte("INFO")) || !bytes.Contains(serialized, []byte("DATA")) || !bytes.HasSuffix(serialized, payload) {
		t.Fatalf("flattened object omitted expected forks or payload")
	}
	progress := onlyMessage(t, collector.all()).(taskProgressMsg)
	if progress.taskID != "task-1" || progress.bytes != int64(len(payload)) {
		t.Fatalf("progress = %#v", progress)
	}
}

func TestFileTransferWorkersReportPreflightFailures(t *testing.T) {
	m := newTestModel(t)

	download := m.performFileTransfer("server:5500", t.TempDir(), "download", "../escape", [4]byte{}, 0)
	downloadStatus, ok := download.(taskStatusMsg)
	if !ok || downloadStatus.status != TaskFailed || downloadStatus.err == nil || !strings.Contains(downloadStatus.err.Error(), "invalid download path") {
		t.Fatalf("download status = %#v", download)
	}

	upload := m.performFileUpload("server:5500", "upload", filepath.Join(t.TempDir(), "missing"), [4]byte{})
	uploadStatus, ok := upload.(taskStatusMsg)
	if !ok || uploadStatus.status != TaskFailed || uploadStatus.err == nil || !strings.Contains(uploadStatus.err.Error(), "open file failed") {
		t.Fatalf("upload status = %#v", upload)
	}

	wantErr := errors.New("failed")
	failed := failedTaskStatus("task", "/tmp/file", wantErr)
	if failed.taskID != "task" || failed.status != TaskFailed || failed.path != "/tmp/file" || !errors.Is(failed.err, wantErr) {
		t.Fatalf("failedTaskStatus() = %#v", failed)
	}
}

func TestFormatSpeed(t *testing.T) {
	tests := []struct {
		bytesPerSecond float64
		want           string
	}{
		{bytesPerSecond: 512, want: "512 B/s"},
		{bytesPerSecond: 1536, want: "1.5 KB/s"},
		{bytesPerSecond: 2 * 1024 * 1024, want: "2.0 MB/s"},
	}

	for _, tt := range tests {
		if got := formatSpeed(tt.bytesPerSecond); got != tt.want {
			t.Errorf("formatSpeed(%v) = %q, want %q", tt.bytesPerSecond, got, tt.want)
		}
	}
}
