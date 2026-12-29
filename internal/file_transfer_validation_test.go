package internal

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileTransferAddressValidation(t *testing.T) {
	valid := []struct {
		input string
		want  string
	}{
		{input: "example.com:5500", want: "example.com:5501"},
		{input: "127.0.0.1:1", want: "127.0.0.1:2"},
		{input: "[2001:db8::1]:5500", want: "[2001:db8::1]:5501"},
	}
	for _, tt := range valid {
		t.Run(tt.input, func(t *testing.T) {
			got, err := fileTransferAddress(tt.input)
			if err != nil || got != tt.want {
				t.Fatalf("fileTransferAddress(%q) = (%q, %v), want %q", tt.input, got, err, tt.want)
			}
		})
	}

	for _, input := range []string{
		"", "example.com", "example.com:", ":5500", "example.com:http",
		"example.com:-1", "example.com:0", "example.com:65535", "example.com:65536",
		"2001:db8::1:5500", " example.com:5500", "example .com:5500", "example.com\t:5500",
	} {
		t.Run("invalid "+input, func(t *testing.T) {
			if got, err := fileTransferAddress(input); err == nil {
				t.Fatalf("fileTransferAddress(%q) = %q, want error", input, got)
			}
		})
	}
}

func TestFileTransferWorkersRejectInvalidServerAddressesBeforeDial(t *testing.T) {
	m := newTestModel(t)
	download := m.performFileTransfer("not-an-address", t.TempDir(), "download", "file.bin", [4]byte{}, 0)
	if status := download.(taskStatusMsg); status.status != TaskFailed || status.err == nil || !strings.Contains(status.err.Error(), "invalid server address") {
		t.Fatalf("download status = %#v", status)
	}

	localPath := filepath.Join(t.TempDir(), "upload.bin")
	if err := os.WriteFile(localPath, []byte("payload"), 0o600); err != nil {
		t.Fatalf("write upload: %v", err)
	}
	upload := m.performFileUpload("example.com:65535", "upload", localPath, [4]byte{})
	if status := upload.(taskStatusMsg); status.status != TaskFailed || status.err == nil || !strings.Contains(status.err.Error(), "invalid server address") {
		t.Fatalf("upload status = %#v", status)
	}
}

func TestFlattenedFileHeaderValidation(t *testing.T) {
	for _, count := range []uint16{2, 3} {
		header := testFFOHeader(count)
		got, err := parseFlattenedFileHeader(header)
		if err != nil || got != count {
			t.Fatalf("parseFlattenedFileHeader(count=%d) = (%d, %v)", count, got, err)
		}
	}
	for _, header := range [][]byte{nil, make([]byte, 23), testFFOHeader(0), testFFOHeader(1), testFFOHeader(4), testFFOHeader(math.MaxUint16)} {
		if count, err := parseFlattenedFileHeader(header); err == nil {
			t.Fatalf("parseFlattenedFileHeader(%x) = %d, want error", header, count)
		}
	}
}

func TestFlattenedForkHeaderValidation(t *testing.T) {
	header := testForkHeader("DATA", 1024)
	if size, err := (downloadFormat{size: 2048}).forkSize(header, "DATA"); err != nil || size != 1024 {
		t.Fatalf("forkSize() = (%d, %v)", size, err)
	}

	tests := []struct {
		name       string
		header     []byte
		expected   string
		advertised uint32
	}{
		{name: "short header", header: make([]byte, 15), expected: "DATA"},
		{name: "wrong type", header: testForkHeader("MACR", 0), expected: "DATA"},
		{name: "oversized info", header: testForkHeader("INFO", maxInformationForkSize+1), expected: "INFO"},
		{name: "larger than advertised", header: testForkHeader("DATA", 11), expected: "DATA", advertised: 10},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if size, err := (downloadFormat{size: int64(tt.advertised)}).forkSize(tt.header, tt.expected); err == nil {
				t.Fatalf("forkSize() = %d, want error", size)
			}
		})
	}
}

func TestFlattenedTransferSizeArithmetic(t *testing.T) {
	got, err := calculateUploadTransferSize(100, 40, 25, false)
	want := int64(flattenedFileHeaderSize + 40 + flattenedForkHeaderSize + 100 + flattenedForkHeaderSize + 25)
	if err != nil || got != want {
		t.Fatalf("calculateUploadTransferSize() = (%d, %v), want %d", got, err, want)
	}

	for _, tt := range []struct {
		name     string
		file     int64
		info     int
		resource int64
	}{
		{name: "negative data", file: -1, info: 40},
		{name: "short info", file: 1, info: flattenedForkHeaderSize - 1},
		{name: "oversized info", file: 1, info: flattenedForkHeaderSize + int(maxInformationForkSize) + 1},
		{name: "negative resource", file: 1, info: 40, resource: -1},
		{name: "uint32 overflow", file: int64(maxFlattenedTransferSize), info: 40},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if size, err := calculateUploadTransferSize(tt.file, tt.info, tt.resource, false); err == nil {
				t.Fatalf("calculateUploadTransferSize() = %d, want error", size)
			}
		})
	}

	if _, err := (downloadFormat{}).checkForks(0, 10, 2, true); err != nil {
		t.Fatalf("checkForks(valid) error = %v", err)
	}
	if size, err := (downloadFormat{}).checkForks(maxFlattenedTransferSize, 1, 2, true); err == nil {
		t.Fatalf("checkForks(overflow) = %d, want error", size)
	}
	if size, err := (downloadFormat{size: 10}).checkForks(4, 6, 2, true); err != nil || size != 10 {
		t.Fatalf("checkForks(valid) = (%d, %v)", size, err)
	}
	if size, err := (downloadFormat{size: 10}).checkForks(5, 6, 2, true); err == nil {
		t.Fatalf("checkForks(overflow) = %d, want error", size)
	}
	if size, err := (downloadFormat{}).checkForks(maxFlattenedTransferSize, 1, 2, true); err == nil {
		t.Fatalf("checkForks(protocol overflow) = %d, want error", size)
	}
}

func TestWriteFullHandlesShortAndInvalidWriters(t *testing.T) {
	var destination bytes.Buffer
	writer := &limitedChunkWriter{writer: &destination, limit: 2}
	if err := writeFull(writer, []byte("payload")); err != nil {
		t.Fatalf("writeFull(short writes) error = %v", err)
	}
	if got := destination.String(); got != "payload" {
		t.Fatalf("writeFull(short writes) wrote %q", got)
	}

	if err := writeFull(stalledWriter{}, []byte("x")); !errors.Is(err, io.ErrNoProgress) {
		t.Fatalf("writeFull(stalled) error = %v, want %v", err, io.ErrNoProgress)
	}
	if err := writeFull(invalidCountWriter{}, []byte("x")); err == nil || !strings.Contains(err.Error(), "invalid write count") {
		t.Fatalf("writeFull(invalid count) error = %v", err)
	}
}

func TestParseAppleDoubleResourceFork(t *testing.T) {
	resource := []byte("resource")
	valid := testAppleDoubleResource(resource)
	descriptor, found, err := parseAppleDoubleResourceFork(bytes.NewReader(valid), int64(len(valid)))
	if err != nil || !found || descriptor.offset != 82 || descriptor.size != int64(len(resource)) {
		t.Fatalf("parseAppleDoubleResourceFork() = (%#v, %v, %v)", descriptor, found, err)
	}

	noResource := makeAppleDouble(1, []appleDoubleTestEntry{{id: 9, offset: 82, size: 0}}, nil)
	if _, found, err := parseAppleDoubleResourceFork(bytes.NewReader(noResource), int64(len(noResource))); err != nil || found {
		t.Fatalf("non-resource AppleDouble = (found=%v, err=%v)", found, err)
	}
	empty := makeAppleDouble(0, nil, nil)
	if _, found, err := parseAppleDoubleResourceFork(bytes.NewReader(empty), int64(len(empty))); err != nil || found {
		t.Fatalf("empty AppleDouble = (found=%v, err=%v)", found, err)
	}

	multiple := append([]byte(nil), valid...)
	binary.BigEndian.PutUint16(multiple[24:26], 2)
	copy(multiple[38:50], multiple[26:38])
	binary.BigEndian.PutUint32(multiple[26:30], 9)
	if descriptor, found, err := parseAppleDoubleResourceFork(bytes.NewReader(multiple), int64(len(multiple))); err != nil || !found || descriptor.offset != 82 {
		t.Fatalf("multi-entry AppleDouble = (%#v, %v, %v)", descriptor, found, err)
	}
}

func TestParseAppleDoubleResourceForkRejectsMalformedFiles(t *testing.T) {
	valid := testAppleDoubleResource([]byte("resource"))
	tests := []struct {
		name string
		data []byte
		size int64
	}{
		{name: "short", data: make([]byte, appleDoubleHeaderSize-1)},
		{name: "header read failure", data: []byte("short"), size: appleDoubleHeaderSize},
		{name: "bad magic", data: mutateAppleDouble(valid, func(data []byte) { binary.BigEndian.PutUint32(data[0:4], 0) })},
		{name: "bad version", data: mutateAppleDouble(valid, func(data []byte) { binary.BigEndian.PutUint32(data[4:8], 3) })},
		{name: "too many entries", data: mutateAppleDouble(valid, func(data []byte) { binary.BigEndian.PutUint16(data[24:26], maxAppleDoubleEntryCount+1) })},
		{name: "truncated descriptors", data: mutateAppleDouble(valid[:30], func(data []byte) { binary.BigEndian.PutUint16(data[24:26], 1) })},
		{name: "descriptor read failure", data: valid[:appleDoubleHeaderSize], size: appleDoubleHeaderSize + appleDoubleEntrySize},
		{name: "overlapping resource", data: mutateAppleDouble(valid, func(data []byte) { binary.BigEndian.PutUint32(data[30:34], 30) })},
		{name: "offset past file", data: mutateAppleDouble(valid, func(data []byte) { binary.BigEndian.PutUint32(data[30:34], uint32(len(data)+1)) })},
		{name: "length past file", data: mutateAppleDouble(valid, func(data []byte) { binary.BigEndian.PutUint32(data[34:38], uint32(len(data))) })},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fileSize := tt.size
			if fileSize == 0 {
				fileSize = int64(len(tt.data))
			}
			if descriptor, found, err := parseAppleDoubleResourceFork(bytes.NewReader(tt.data), fileSize); err == nil {
				t.Fatalf("parseAppleDoubleResourceFork() = (%#v, %v), want error", descriptor, found)
			}
		})
	}
}

func TestOpenAppleDoubleResourceFork(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	if file, size, err := openAppleDoubleResourceFork(missing); err != nil || file != nil || size != 0 {
		t.Fatalf("missing sidecar = (%v, %d, %v)", file, size, err)
	}

	resource := []byte("fork data")
	validPath := filepath.Join(dir, "valid")
	if err := os.WriteFile(validPath, testAppleDoubleResource(resource), 0o600); err != nil {
		t.Fatalf("write AppleDouble: %v", err)
	}
	file, size, err := openAppleDoubleResourceFork(validPath)
	if err != nil {
		t.Fatalf("openAppleDoubleResourceFork() error = %v", err)
	}
	defer file.Close()
	got := make([]byte, size)
	if _, err := file.Read(got); err != nil {
		t.Fatalf("read resource: %v", err)
	}
	if !bytes.Equal(got, resource) {
		t.Fatalf("resource = %q, want %q", got, resource)
	}

	invalidPath := filepath.Join(dir, "invalid")
	if err := os.WriteFile(invalidPath, []byte("short"), 0o600); err != nil {
		t.Fatalf("write invalid AppleDouble: %v", err)
	}
	if _, _, err := openAppleDoubleResourceFork(invalidPath); err == nil {
		t.Fatal("openAppleDoubleResourceFork(short) accepted malformed file")
	}
	zeroPath := filepath.Join(dir, "zero-resource")
	if err := os.WriteFile(zeroPath, testAppleDoubleResource(nil), 0o600); err != nil {
		t.Fatalf("write zero-resource AppleDouble: %v", err)
	}
	if file, size, err := openAppleDoubleResourceFork(zeroPath); err != nil || file != nil || size != 0 {
		t.Fatalf("zero-resource AppleDouble = (%v, %d, %v)", file, size, err)
	}
	directoryPath := filepath.Join(dir, "directory")
	if err := os.Mkdir(directoryPath, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if _, _, err := openAppleDoubleResourceFork(directoryPath); err == nil {
		t.Fatal("openAppleDoubleResourceFork(directory) accepted directory")
	}
}

func TestPerformFileUploadRejectsMalformedAppleDoubleBeforeDial(t *testing.T) {
	dir := t.TempDir()
	localPath := filepath.Join(dir, "upload.bin")
	if err := os.WriteFile(localPath, []byte("payload"), 0o600); err != nil {
		t.Fatalf("write upload: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "._upload.bin"), []byte("not AppleDouble"), 0o600); err != nil {
		t.Fatalf("write sidecar: %v", err)
	}

	msg := newTestModel(t).performFileUpload("127.0.0.1:1", "upload", localPath, [4]byte{})
	status := msg.(taskStatusMsg)
	if status.status != TaskFailed || status.err == nil || !strings.Contains(status.err.Error(), "invalid AppleDouble resource fork") {
		t.Fatalf("upload status = %#v", status)
	}
}

func TestPerformFileTransferRejectsInvalidForkMetadata(t *testing.T) {
	tests := []struct {
		name         string
		transferSize uint32
		response     func(net.Conn) error
		want         string
	}{
		{
			name: "fork count",
			response: func(conn net.Conn) error {
				_, err := conn.Write(testFFOHeader(4))
				return err
			},
			want: "invalid FFO header",
		},
		{
			name: "info type",
			response: func(conn net.Conn) error {
				if _, err := conn.Write(testFFOHeader(2)); err != nil {
					return err
				}
				_, err := conn.Write(testForkHeader("DATA", 0))
				return err
			},
			want: "invalid info fork header",
		},
		{
			name: "data type",
			response: func(conn net.Conn) error {
				if _, err := conn.Write(testFFOHeader(2)); err != nil {
					return err
				}
				if _, err := conn.Write(testForkHeader("INFO", 0)); err != nil {
					return err
				}
				_, err := conn.Write(testForkHeader("MACR", 0))
				return err
			},
			want: "invalid data fork header",
		},
		{
			name: "resource type",
			response: func(conn net.Conn) error {
				if _, err := conn.Write(testFFOHeader(3)); err != nil {
					return err
				}
				if _, err := conn.Write(testForkHeader("INFO", 0)); err != nil {
					return err
				}
				if _, err := conn.Write(testForkHeader("DATA", 0)); err != nil {
					return err
				}
				_, err := conn.Write(testForkHeader("DATA", 0))
				return err
			},
			want: "invalid resource fork header",
		},
		{
			name:         "larger than advertised",
			transferSize: 4,
			response: func(conn net.Conn) error {
				if _, err := conn.Write(testFFOHeader(2)); err != nil {
					return err
				}
				_, err := conn.Write(testForkHeader("INFO", 5))
				return err
			},
			want: "exceeds advertised transfer size",
		},
		{
			name:         "combined forks larger than advertised",
			transferSize: 10,
			response: func(conn net.Conn) error {
				if _, err := conn.Write(testFFOHeader(2)); err != nil {
					return err
				}
				if err := writeTestFork(conn, "INFO", []byte("123456")); err != nil {
					return err
				}
				_, err := conn.Write(testForkHeader("DATA", 5))
				return err
			},
			want: "declared fork payload 11 exceeds advertised transfer size 10",
		},
		{
			name: "information fork limit",
			response: func(conn net.Conn) error {
				if _, err := conn.Write(testFFOHeader(2)); err != nil {
					return err
				}
				_, err := conn.Write(testForkHeader("INFO", maxInformationForkSize+1))
				return err
			},
			want: "exceeds limit",
		},
		{
			name: "flattened size overflow",
			response: func(conn net.Conn) error {
				if _, err := conn.Write(testFFOHeader(2)); err != nil {
					return err
				}
				if _, err := conn.Write(testForkHeader("INFO", 0)); err != nil {
					return err
				}
				_, err := conn.Write(testForkHeader("DATA", math.MaxUint32))
				return err
			},
			want: "exceeds protocol limit",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			serverAddr, done := startTransferServer(t, func(conn net.Conn) error {
				handshake := make([]byte, 16)
				if _, err := io.ReadFull(conn, handshake); err != nil {
					return err
				}
				return tt.response(conn)
			})
			downloadDir := t.TempDir()
			msg := newTestModel(t).performFileTransfer(serverAddr, downloadDir, "download", "file.bin", [4]byte{}, tt.transferSize)
			status := msg.(taskStatusMsg)
			if status.status != TaskFailed || status.err == nil || !strings.Contains(status.err.Error(), tt.want) {
				t.Fatalf("download status = %#v, want error containing %q", status, tt.want)
			}
			if _, err := os.Stat(filepath.Join(downloadDir, "file.bin")); !os.IsNotExist(err) {
				t.Fatalf("invalid protocol created a local file: %v", err)
			}
			assertServerDone(t, done)
		})
	}
}

func FuzzParseAppleDoubleResourceFork(f *testing.F) {
	f.Add([]byte{})
	f.Add(testAppleDoubleResource([]byte("resource")))
	f.Add(makeAppleDouble(1, []appleDoubleTestEntry{{id: appleDoubleResourceEntryID, offset: 30, size: 1}}, nil))

	f.Fuzz(func(t *testing.T, data []byte) {
		_, _, _ = parseAppleDoubleResourceFork(bytes.NewReader(data), int64(len(data)))
	})
}

func FuzzFlattenedProtocolHeaders(f *testing.F) {
	f.Add(testFFOHeader(2), testForkHeader("INFO", 0))
	f.Add([]byte{}, []byte{})

	f.Fuzz(func(t *testing.T, ffo, fork []byte) {
		_, _ = parseFlattenedFileHeader(ffo)
		_, _ = (downloadFormat{size: 1024}).forkSize(fork, "INFO")
	})
}

type appleDoubleTestEntry struct {
	id     uint32
	offset uint32
	size   uint32
}

type limitedChunkWriter struct {
	writer io.Writer
	limit  int
}

func (w *limitedChunkWriter) Write(data []byte) (int, error) {
	if len(data) > w.limit {
		data = data[:w.limit]
	}
	return w.writer.Write(data)
}

type stalledWriter struct{}

func (stalledWriter) Write([]byte) (int, error) { return 0, nil }

type invalidCountWriter struct{}

func (invalidCountWriter) Write(data []byte) (int, error) { return len(data) + 1, nil }

func makeAppleDouble(entryCount uint16, entries []appleDoubleTestEntry, payload []byte) []byte {
	headerSize := appleDoubleHeaderSize + len(entries)*appleDoubleEntrySize
	result := make([]byte, headerSize+len(payload))
	binary.BigEndian.PutUint32(result[0:4], appleDoubleMagic)
	binary.BigEndian.PutUint32(result[4:8], appleDoubleVersion2)
	binary.BigEndian.PutUint16(result[24:26], entryCount)
	for index, entry := range entries {
		offset := appleDoubleHeaderSize + index*appleDoubleEntrySize
		binary.BigEndian.PutUint32(result[offset:offset+4], entry.id)
		binary.BigEndian.PutUint32(result[offset+4:offset+8], entry.offset)
		binary.BigEndian.PutUint32(result[offset+8:offset+12], entry.size)
	}
	copy(result[headerSize:], payload)
	return result
}

func mutateAppleDouble(data []byte, mutate func([]byte)) []byte {
	clone := append([]byte(nil), data...)
	mutate(clone)
	return clone
}

func testForkHeader(forkType string, size uint32) []byte {
	header := make([]byte, flattenedForkHeaderSize)
	copy(header[:4], forkType)
	binary.BigEndian.PutUint32(header[12:16], size)
	return header
}
