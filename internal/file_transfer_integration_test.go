package internal

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPerformFileTransferDownloadsDataAndResourceForks(t *testing.T) {
	dataFork := []byte("hotline payload")
	resourceFork := []byte("classic resource fork")
	refNum := [4]byte{0x12, 0x34, 0x56, 0x78}

	serverAddr, serverDone := startTransferServer(t, func(conn net.Conn) error {
		handshake := make([]byte, 16)
		if _, err := io.ReadFull(conn, handshake); err != nil {
			return err
		}
		if string(handshake[:4]) != "HTXF" {
			return errors.New("missing HTXF handshake")
		}
		if !bytes.Equal(handshake[4:8], refNum[:]) {
			return errors.New("incorrect transfer reference")
		}
		if binary.BigEndian.Uint32(handshake[8:12]) != 1234 {
			return errors.New("incorrect advertised transfer size")
		}

		ffoHeader := make([]byte, 24)
		binary.BigEndian.PutUint16(ffoHeader[22:24], 3)
		if _, err := conn.Write(ffoHeader); err != nil {
			return err
		}
		if err := writeTestFork(conn, "INFO", []byte("metadata")); err != nil {
			return err
		}
		if err := writeTestFork(conn, "DATA", dataFork); err != nil {
			return err
		}
		return writeTestFork(conn, "MACR", resourceFork)
	})

	m := newTestModel(t)
	collector := &messageCollector{}
	m.messageSink = collector.send
	downloadDir := t.TempDir()
	msg := m.performFileTransfer(serverAddr, downloadDir, "download-1", "archive.bin", refNum, 1234)

	status, ok := msg.(taskStatusMsg)
	if !ok {
		t.Fatalf("performFileTransfer() returned %T, want taskStatusMsg", msg)
	}
	if status.status != TaskCompleted || status.err != nil {
		t.Fatalf("download status = %#v, want completed", status)
	}
	assertServerDone(t, serverDone)

	gotData, err := os.ReadFile(filepath.Join(downloadDir, "archive.bin"))
	if err != nil {
		t.Fatalf("read downloaded file: %v", err)
	}
	if !bytes.Equal(gotData, dataFork) {
		t.Fatalf("downloaded data = %q, want %q", gotData, dataFork)
	}
	gotResource, err := os.ReadFile(filepath.Join(downloadDir, "._archive.bin"))
	if err != nil {
		t.Fatalf("read AppleDouble file: %v", err)
	}
	if len(gotResource) != 82+len(resourceFork) {
		t.Fatalf("AppleDouble size = %d, want %d", len(gotResource), 82+len(resourceFork))
	}
	if !bytes.Equal(gotResource[82:], resourceFork) {
		t.Fatalf("resource data = %q, want %q", gotResource[82:], resourceFork)
	}

	messages := collector.all()
	if len(messages) < 2 {
		t.Fatalf("expected progress for both forks, got %d messages", len(messages))
	}
	progress, ok := messages[len(messages)-1].(taskProgressMsg)
	if !ok || progress.taskID != "download-1" || progress.bytes != int64(len(dataFork)+len(resourceFork)) {
		t.Fatalf("final progress = %#v", progress)
	}
}

func TestPerformFileTransferReportsTruncatedProtocolPhases(t *testing.T) {
	tests := []struct {
		name      string
		response  func(net.Conn) error
		wantError string
	}{
		{
			name:      "FFO header",
			response:  func(conn net.Conn) error { _, err := conn.Write(make([]byte, 5)); return err },
			wantError: "read FFO header failed",
		},
		{
			name: "info header",
			response: func(conn net.Conn) error {
				_, err := conn.Write(testFFOHeader(2))
				return err
			},
			wantError: "read info fork header failed",
		},
		{
			name: "info data",
			response: func(conn net.Conn) error {
				if _, err := conn.Write(testFFOHeader(2)); err != nil {
					return err
				}
				return writeTestForkPrefix(conn, "INFO", 5, []byte("no"))
			},
			wantError: "read info fork failed",
		},
		{
			name: "data header",
			response: func(conn net.Conn) error {
				if _, err := conn.Write(testFFOHeader(2)); err != nil {
					return err
				}
				return writeTestFork(conn, "INFO", nil)
			},
			wantError: "read data fork header failed",
		},
		{
			name: "data fork",
			response: func(conn net.Conn) error {
				if _, err := conn.Write(testFFOHeader(2)); err != nil {
					return err
				}
				if err := writeTestFork(conn, "INFO", nil); err != nil {
					return err
				}
				return writeTestForkPrefix(conn, "DATA", 5, []byte("no"))
			},
			wantError: "data transfer failed",
		},
		{
			name: "resource header",
			response: func(conn net.Conn) error {
				if _, err := conn.Write(testFFOHeader(3)); err != nil {
					return err
				}
				if err := writeTestFork(conn, "INFO", nil); err != nil {
					return err
				}
				return writeTestFork(conn, "DATA", nil)
			},
			wantError: "read resource fork header failed",
		},
		{
			name: "resource fork",
			response: func(conn net.Conn) error {
				if _, err := conn.Write(testFFOHeader(3)); err != nil {
					return err
				}
				if err := writeTestFork(conn, "INFO", nil); err != nil {
					return err
				}
				if err := writeTestFork(conn, "DATA", nil); err != nil {
					return err
				}
				return writeTestForkPrefix(conn, "MACR", 5, []byte("no"))
			},
			wantError: "resource fork transfer failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			serverAddr, serverDone := startTransferServer(t, func(conn net.Conn) error {
				handshake := make([]byte, 16)
				if _, err := io.ReadFull(conn, handshake); err != nil {
					return err
				}
				return tt.response(conn)
			})

			m := newTestModel(t)
			downloadDir := t.TempDir()
			msg := m.performFileTransfer(serverAddr, downloadDir, "download", "file.bin", [4]byte{}, 0)
			status, ok := msg.(taskStatusMsg)
			if !ok || status.status != TaskFailed || status.err == nil {
				t.Fatalf("download status = %#v, want failed task", msg)
			}
			if !strings.Contains(status.err.Error(), tt.wantError) {
				t.Fatalf("download error = %q, want %q", status.err, tt.wantError)
			}
			for _, path := range []string{
				filepath.Join(downloadDir, "file.bin"),
				filepath.Join(downloadDir, "._file.bin"),
			} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("failed download artifact %q remains: %v", path, err)
				}
			}
			assertServerDone(t, serverDone)
		})
	}
}

func TestPerformFileTransferRenamesAroundExistingResourceSidecar(t *testing.T) {
	dataFork := []byte("data")
	resourceFork := []byte("resource")
	serverAddr, serverDone := startTransferServer(t, func(conn net.Conn) error {
		handshake := make([]byte, 16)
		if _, err := io.ReadFull(conn, handshake); err != nil {
			return err
		}
		if _, err := conn.Write(testFFOHeader(3)); err != nil {
			return err
		}
		if err := writeTestFork(conn, "INFO", nil); err != nil {
			return err
		}
		if err := writeTestFork(conn, "DATA", dataFork); err != nil {
			return err
		}
		return writeTestFork(conn, "MACR", resourceFork)
	})

	downloadDir := t.TempDir()
	sidecarPath := filepath.Join(downloadDir, "._file.bin")
	marker := []byte("existing sidecar")
	if err := os.WriteFile(sidecarPath, marker, 0o600); err != nil {
		t.Fatalf("write existing sidecar: %v", err)
	}

	m := newTestModel(t)
	msg := m.performFileTransfer(serverAddr, downloadDir, "download", "file.bin", [4]byte{}, 0)
	status, ok := msg.(taskStatusMsg)
	wantPath := filepath.Join(downloadDir, "file (1).bin")
	if !ok || status.status != TaskCompleted || status.path != wantPath {
		t.Fatalf("download status = %#v, want completion at %q", msg, wantPath)
	}
	assertServerDone(t, serverDone)

	if data, err := os.ReadFile(wantPath); err != nil || !bytes.Equal(data, dataFork) {
		t.Fatalf("renamed data file = %q, %v, want %q", data, err, dataFork)
	}
	if sidecar, err := os.ReadFile(filepath.Join(downloadDir, "._file (1).bin")); err != nil || !bytes.HasSuffix(sidecar, resourceFork) {
		t.Fatalf("renamed sidecar = %q, %v, want resource fork %q", sidecar, err, resourceFork)
	}
	got, err := os.ReadFile(sidecarPath)
	if err != nil {
		t.Fatalf("read existing sidecar: %v", err)
	}
	if !bytes.Equal(got, marker) {
		t.Fatalf("existing sidecar = %q, want %q", got, marker)
	}
}

// A download with an empty resource fork, as Mobius and Hotline Server 1.9 send for a file
// without one, saves the data fork alone, with no AppleDouble sidecar.
func TestPerformFileTransferSavesNoEmptyResourceFork(t *testing.T) {
	dataFork := []byte("hotline payload")
	refNum := [4]byte{0x12, 0x34, 0x56, 0x78}

	serverAddr, serverDone := startTransferServer(t, func(conn net.Conn) error {
		if _, err := io.ReadFull(conn, make([]byte, 16)); err != nil {
			return err
		}
		ffoHeader := make([]byte, 24)
		binary.BigEndian.PutUint16(ffoHeader[22:24], 3)
		if _, err := conn.Write(ffoHeader); err != nil {
			return err
		}
		if err := writeTestFork(conn, "INFO", []byte("metadata")); err != nil {
			return err
		}
		if err := writeTestFork(conn, "DATA", dataFork); err != nil {
			return err
		}
		return writeTestFork(conn, "MACR", nil)
	})

	m := newTestModel(t)
	m.nativeResourceForks = false
	m.messageSink = (&messageCollector{}).send
	downloadDir := t.TempDir()
	msg := m.performFileTransfer(serverAddr, downloadDir, "download-1", "archive.bin", refNum, 1234)
	if status := msg.(taskStatusMsg); status.status != TaskCompleted || status.err != nil {
		t.Fatalf("download status = %#v, want completed", status)
	}
	assertServerDone(t, serverDone)

	gotData, err := os.ReadFile(filepath.Join(downloadDir, "archive.bin"))
	if err != nil || !bytes.Equal(gotData, dataFork) {
		t.Fatalf("downloaded data = %q, %v; want %q", gotData, err, dataFork)
	}
	if _, err := os.Stat(filepath.Join(downloadDir, "._archive.bin")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("AppleDouble sidecar: Stat err = %v, want none written", err)
	}
}

func TestPerformFileUploadSendsDataAndResourceForks(t *testing.T) {
	var received []byte
	serverAddr, serverDone := startTransferServer(t, func(conn net.Conn) error {
		var err error
		received, err = io.ReadAll(conn)
		return err
	})

	dir := t.TempDir()
	localPath := filepath.Join(dir, "upload.bin")
	dataFork := []byte("upload data")
	resourceFork := []byte("upload resources")
	if err := os.WriteFile(localPath, dataFork, 0o600); err != nil {
		t.Fatalf("write upload file: %v", err)
	}
	appleDouble := testAppleDoubleResource(resourceFork)
	if err := os.WriteFile(filepath.Join(dir, "._upload.bin"), appleDouble, 0o600); err != nil {
		t.Fatalf("write resource fork: %v", err)
	}

	m := newTestModel(t)
	collector := &messageCollector{}
	m.messageSink = collector.send
	refNum := [4]byte{4, 3, 2, 1}
	msg := m.performFileUpload(serverAddr, "upload-1", localPath, refNum)
	status, ok := msg.(taskStatusMsg)
	if !ok || status.status != TaskCompleted || status.err != nil {
		t.Fatalf("upload status = %#v, want completed", msg)
	}
	assertServerDone(t, serverDone)

	if len(received) < 16+24 {
		t.Fatalf("received %d bytes, want handshake and flattened object", len(received))
	}
	handshake, flattened := received[:16], received[16:]
	if string(handshake[:4]) != "HTXF" || !bytes.Equal(handshake[4:8], refNum[:]) {
		t.Fatalf("handshake = %x", handshake)
	}
	if got, want := int(binary.BigEndian.Uint32(handshake[8:12])), len(flattened); got != want {
		t.Fatalf("advertised size = %d, sent %d", got, want)
	}
	if got := binary.BigEndian.Uint16(flattened[22:24]); got != 3 {
		t.Fatalf("fork count = %d, want 3", got)
	}
	if !bytes.Contains(flattened, []byte("DATA")) || !bytes.Contains(flattened, dataFork) {
		t.Fatalf("flattened object omitted data fork")
	}
	if !bytes.Contains(flattened, []byte("MACR")) || !bytes.HasSuffix(flattened, resourceFork) {
		t.Fatalf("flattened object omitted resource fork")
	}

	messages := collector.all()
	if len(messages) != 1 {
		t.Fatalf("progress messages = %d, want 1", len(messages))
	}
	progress, ok := messages[0].(taskProgressMsg)
	if !ok || progress.taskID != "upload-1" || progress.bytes != int64(len(dataFork)) {
		t.Fatalf("progress = %#v", messages[0])
	}
}

func TestFileTransferWorkersReportConnectionFailures(t *testing.T) {
	serverAddr := closedTransferServerAddr(t)
	m := newTestModel(t)

	download := m.performFileTransfer(serverAddr, t.TempDir(), "download", "file.bin", [4]byte{}, 0)
	downloadStatus, ok := download.(taskStatusMsg)
	if !ok || downloadStatus.status != TaskFailed || downloadStatus.err == nil || !strings.Contains(downloadStatus.err.Error(), "connection failed") {
		t.Fatalf("download status = %#v, want connection failure", download)
	}

	localPath := filepath.Join(t.TempDir(), "upload.bin")
	if err := os.WriteFile(localPath, []byte("payload"), 0o600); err != nil {
		t.Fatalf("write upload file: %v", err)
	}
	upload := m.performFileUpload(serverAddr, "upload", localPath, [4]byte{})
	uploadStatus, ok := upload.(taskStatusMsg)
	if !ok || uploadStatus.status != TaskFailed || uploadStatus.err == nil || !strings.Contains(uploadStatus.err.Error(), "connection failed") {
		t.Fatalf("upload status = %#v, want connection failure", upload)
	}
}

func TestWriteAppleDoubleHeaderPropagatesWriterErrors(t *testing.T) {
	m := newTestModel(t)
	for failAfter := 0; failAfter < 8; failAfter++ {
		t.Run(strconv.Itoa(failAfter), func(t *testing.T) {
			writer := &failAfterWrites{remaining: failAfter}
			if err := m.writeAppleDoubleHeader(writer, 12); err == nil {
				t.Fatalf("writeAppleDoubleHeader() error = nil after %d successful writes", failAfter)
			}
		})
	}
}

type failAfterWrites struct {
	remaining int
}

func (w *failAfterWrites) Write(p []byte) (int, error) {
	if w.remaining == 0 {
		return 0, errors.New("injected write failure")
	}
	w.remaining--
	return len(p), nil
}

func startTransferServer(t *testing.T, serve func(net.Conn) error) (string, <-chan error) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	transferPort := listener.Addr().(*net.TCPAddr).Port
	if transferPort <= 1 {
		listener.Close()
		t.Fatalf("transfer port = %d, cannot derive server port", transferPort)
	}

	done := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		done <- serve(conn)
	}()
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(transferPort-1)), done
}

func closedTransferServerAddr(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	transferPort := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatalf("close listener: %v", err)
	}
	if transferPort <= 1 {
		t.Fatalf("transfer port = %d, cannot derive server port", transferPort)
	}
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(transferPort-1))
}

func assertServerDone(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("transfer server: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for transfer server")
	}
}

func testFFOHeader(forkCount uint16) []byte {
	header := make([]byte, 24)
	binary.BigEndian.PutUint16(header[22:24], forkCount)
	return header
}

func writeTestFork(w io.Writer, forkType string, data []byte) error {
	return writeTestForkPrefix(w, forkType, uint32(len(data)), data)
}

func writeTestForkPrefix(w io.Writer, forkType string, declaredSize uint32, data []byte) error {
	header := make([]byte, 16)
	copy(header[:4], forkType)
	binary.BigEndian.PutUint32(header[12:16], declaredSize)
	if _, err := w.Write(header); err != nil {
		return err
	}
	_, err := w.Write(data)
	return err
}

func testAppleDoubleResource(data []byte) []byte {
	result := make([]byte, 82+len(data))
	binary.BigEndian.PutUint32(result[0:4], appleDoubleMagic)
	binary.BigEndian.PutUint32(result[4:8], appleDoubleVersion2)
	binary.BigEndian.PutUint16(result[24:26], 1)
	binary.BigEndian.PutUint32(result[26:30], appleDoubleResourceEntryID)
	binary.BigEndian.PutUint32(result[30:34], 82)
	binary.BigEndian.PutUint32(result[34:38], uint32(len(data)))
	copy(result[82:], data)
	return result
}
