package internal

import (
	"bytes"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func serveTestFlattenedFile(t *testing.T, dataFork, resourceFork []byte) (string, <-chan error) {
	t.Helper()
	return startTransferServer(t, func(conn net.Conn) error {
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
}

func TestPerformFileTransferWritesNativeResourceFork(t *testing.T) {
	dataFork := []byte("data")
	resourceFork := []byte("resource")
	serverAddr, serverDone := serveTestFlattenedFile(t, dataFork, resourceFork)

	downloadDir := t.TempDir()
	// A sidecar orphaned by an earlier download must neither block nor
	// rename this one, and is left alone.
	sidecarPath := filepath.Join(downloadDir, "._file.bin")
	marker := []byte("orphaned sidecar")
	if err := os.WriteFile(sidecarPath, marker, 0o600); err != nil {
		t.Fatalf("write orphaned sidecar: %v", err)
	}

	m := newTestModel(t)
	m.nativeResourceForks = true
	msg := m.performFileTransfer(serverAddr, downloadDir, "download", "file.bin", [4]byte{}, 0)
	status, ok := msg.(taskStatusMsg)
	localPath := filepath.Join(downloadDir, "file.bin")
	if !ok || status.status != TaskCompleted || status.path != localPath {
		t.Fatalf("download status = %#v, want completion at %q", msg, localPath)
	}
	assertServerDone(t, serverDone)

	if got, err := os.ReadFile(localPath); err != nil || !bytes.Equal(got, dataFork) {
		t.Fatalf("data fork = %q, %v, want %q", got, err, dataFork)
	}
	if got, err := os.ReadFile(nativeResourceForkPath(localPath)); err != nil || !bytes.Equal(got, resourceFork) {
		t.Fatalf("resource fork = %q, %v, want %q", got, err, resourceFork)
	}
	if got, err := os.ReadFile(sidecarPath); err != nil || !bytes.Equal(got, marker) {
		t.Fatalf("orphaned sidecar = %q, %v, want it untouched", got, err)
	}
	entries, err := os.ReadDir(downloadDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("download directory has %d entries, want the file and the orphaned sidecar", len(entries))
	}
}

func TestPerformFileTransferRemovesFileWhenNativeResourceForkFails(t *testing.T) {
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
		if err := writeTestFork(conn, "DATA", []byte("data")); err != nil {
			return err
		}
		// Promise more resource fork than is sent.
		header := make([]byte, 16)
		copy(header, "MACR")
		header[15] = 64
		_, err := conn.Write(append(header, "short"...))
		return err
	})

	downloadDir := t.TempDir()
	m := newTestModel(t)
	m.nativeResourceForks = true
	msg := m.performFileTransfer(serverAddr, downloadDir, "download", "file.bin", [4]byte{}, 0)
	if status, ok := msg.(taskStatusMsg); !ok || status.status != TaskFailed {
		t.Fatalf("download status = %#v, want failure", msg)
	}
	assertServerDone(t, serverDone)

	entries, err := os.ReadDir(downloadDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed download left %d entries behind", len(entries))
	}
}

func TestOpenLocalResourceForkPrefersNativeFork(t *testing.T) {
	dir := t.TempDir()
	localPath := filepath.Join(dir, "upload.bin")
	if err := os.WriteFile(localPath, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newTestModel(t)
	m.nativeResourceForks = true

	readFork := func() []byte {
		t.Helper()
		file, size, err := m.openLocalResourceFork(localPath)
		if err != nil {
			t.Fatalf("openLocalResourceFork() error = %v", err)
		}
		if file == nil {
			return nil
		}
		defer func() { _ = file.Close() }()
		got := make([]byte, size)
		if _, err := io.ReadFull(file, got); err != nil {
			t.Fatalf("read resource fork: %v", err)
		}
		return got
	}

	if got := readFork(); got != nil {
		t.Fatalf("file without a resource fork yielded %q", got)
	}

	// A file downloaded before native forks keeps its sidecar.
	if err := os.WriteFile(appleDoubleSidecarPath(localPath), testAppleDoubleResource([]byte("sidecar")), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readFork(); string(got) != "sidecar" {
		t.Fatalf("sidecar fallback = %q, want %q", got, "sidecar")
	}

	if err := os.WriteFile(nativeResourceForkPath(localPath), []byte("native"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readFork(); string(got) != "native" {
		t.Fatalf("resource fork = %q, want the native fork", got)
	}
}
