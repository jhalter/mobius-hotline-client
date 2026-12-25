package internal

import (
	"context"
	"encoding"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

const (
	flattenedFileHeaderSize    = 24
	flattenedForkHeaderSize    = 16
	maxFlattenedTransferSize   = uint64(1<<32 - 1)
	maxInformationForkSize     = uint32(1 << 20) // Metadata should stay well below 1 MiB.
	appleDoubleHeaderSize      = 26
	appleDoubleEntrySize       = 12
	appleDoubleMagic           = uint32(0x00051607)
	appleDoubleVersion1        = uint32(0x00010000)
	appleDoubleVersion2        = uint32(0x00020000)
	appleDoubleResourceEntryID = uint32(2)
	maxAppleDoubleEntryCount   = uint16(64)
	fileTransferDialTimeout    = 10 * time.Second
)

type appleDoubleResourceDescriptor struct {
	offset int64
	size   int64
}

type downloadOutput interface {
	io.Writer
	io.Closer
}

type downloadOutputOpener func(string, int, os.FileMode) (downloadOutput, error)

func openDownloadOutput(path string, flag int, mode os.FileMode) (downloadOutput, error) {
	return os.OpenFile(path, flag, mode)
}

func dialFileTransfer(address string, dialContext dialContextFunc) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), fileTransferDialTimeout)
	defer cancel()
	return dialContext(ctx, "tcp", address)
}

func fileTransferAddress(serverAddr string) (string, error) {
	host, portText, err := net.SplitHostPort(serverAddr)
	if err != nil {
		return "", fmt.Errorf("split host and port: %w", err)
	}
	if strings.TrimSpace(host) == "" {
		return "", fmt.Errorf("host is empty")
	}
	if strings.TrimSpace(host) != host || strings.ContainsAny(host, "\x00\r\n\t ") {
		return "", fmt.Errorf("host %q contains whitespace or control characters", host)
	}

	port, err := strconv.ParseUint(portText, 10, 16)
	if err != nil {
		return "", fmt.Errorf("invalid port %q: %w", portText, err)
	}
	if port == 0 || port >= 65535 {
		return "", fmt.Errorf("server port %d cannot derive a valid transfer port", port)
	}
	return net.JoinHostPort(host, strconv.FormatUint(port+1, 10)), nil
}

func parseFlattenedFileHeader(header []byte) (uint16, error) {
	if len(header) != flattenedFileHeaderSize {
		return 0, fmt.Errorf("FFO header is %d bytes, want %d", len(header), flattenedFileHeaderSize)
	}
	forkCount := binary.BigEndian.Uint16(header[22:24])
	if forkCount != 2 && forkCount != 3 {
		return 0, fmt.Errorf("unsupported FFO fork count %d, want 2 or 3", forkCount)
	}
	return forkCount, nil
}

func parseFlattenedForkHeader(header []byte, expectedType string, advertisedSize uint32) (uint32, error) {
	if len(header) != flattenedForkHeaderSize {
		return 0, fmt.Errorf("%s fork header is %d bytes, want %d", expectedType, len(header), flattenedForkHeaderSize)
	}
	gotType := string(header[:4])
	if gotType != expectedType {
		return 0, fmt.Errorf("unexpected fork type %q, want %q", gotType, expectedType)
	}

	size := binary.BigEndian.Uint32(header[12:16])
	if expectedType == "INFO" && size > maxInformationForkSize {
		return 0, fmt.Errorf("INFO fork size %d exceeds limit %d", size, maxInformationForkSize)
	}
	if advertisedSize > 0 && size > advertisedSize {
		return 0, fmt.Errorf("%s fork size %d exceeds advertised transfer size %d", expectedType, size, advertisedSize)
	}
	return size, nil
}

func addFlattenedForkSize(total uint64, forkSize uint32) (uint64, error) {
	forkTotal := uint64(flattenedForkHeaderSize) + uint64(forkSize)
	if total > maxFlattenedTransferSize || forkTotal > maxFlattenedTransferSize-total {
		return 0, fmt.Errorf("flattened file size exceeds protocol limit %d", maxFlattenedTransferSize)
	}
	return total + forkTotal, nil
}

func addAdvertisedForkPayload(total uint64, forkSize, advertisedSize uint32) (uint64, error) {
	next := total + uint64(forkSize)
	if next > maxFlattenedTransferSize {
		return 0, fmt.Errorf("declared fork payload exceeds protocol limit %d", maxFlattenedTransferSize)
	}
	if advertisedSize > 0 && next > uint64(advertisedSize) {
		return 0, fmt.Errorf("declared fork payload %d exceeds advertised transfer size %d", next, advertisedSize)
	}
	return next, nil
}

func calculateUploadTransferSize(fileSize int64, infoForkSize int, resourceForkSize int64) (uint32, error) {
	if fileSize < 0 {
		return 0, fmt.Errorf("negative data fork size %d", fileSize)
	}
	if infoForkSize < flattenedForkHeaderSize {
		return 0, fmt.Errorf("information fork is %d bytes, want at least %d", infoForkSize, flattenedForkHeaderSize)
	}
	if infoForkSize-flattenedForkHeaderSize > int(maxInformationForkSize) {
		return 0, fmt.Errorf("information fork payload %d exceeds limit %d", infoForkSize-flattenedForkHeaderSize, maxInformationForkSize)
	}
	if resourceForkSize < 0 {
		return 0, fmt.Errorf("negative resource fork size %d", resourceForkSize)
	}

	total := uint64(flattenedFileHeaderSize)
	components := []uint64{uint64(infoForkSize), flattenedForkHeaderSize, uint64(fileSize)}
	if resourceForkSize > 0 {
		components = append(components, flattenedForkHeaderSize, uint64(resourceForkSize))
	}
	for _, component := range components {
		if component > maxFlattenedTransferSize-total {
			return 0, fmt.Errorf("upload transfer size exceeds protocol limit %d", maxFlattenedTransferSize)
		}
		total += component
	}
	return uint32(total), nil
}

// sendTransferHeader starts a transfer connection, sending h and then any
// opening bytes in the same write.
func sendTransferHeader(w io.Writer, h hotline.TransferHeader, opening ...byte) error {
	b, err := h.MarshalBinary()
	if err != nil {
		return err
	}
	return writeFull(w, append(b, opening...))
}

func writeFull(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if n < 0 || n > len(data) {
			return fmt.Errorf("invalid write count %d for %d bytes", n, len(data))
		}
		data = data[n:]
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrNoProgress
		}
	}
	return nil
}

func parseAppleDoubleResourceFork(r io.ReaderAt, fileSize int64) (appleDoubleResourceDescriptor, bool, error) {
	if fileSize < appleDoubleHeaderSize {
		return appleDoubleResourceDescriptor{}, false, fmt.Errorf("AppleDouble file is %d bytes, want at least %d", fileSize, appleDoubleHeaderSize)
	}

	header := make([]byte, appleDoubleHeaderSize)
	if _, err := r.ReadAt(header, 0); err != nil {
		return appleDoubleResourceDescriptor{}, false, fmt.Errorf("read AppleDouble header: %w", err)
	}
	if magic := binary.BigEndian.Uint32(header[0:4]); magic != appleDoubleMagic {
		return appleDoubleResourceDescriptor{}, false, fmt.Errorf("invalid AppleDouble magic %#08x", magic)
	}
	version := binary.BigEndian.Uint32(header[4:8])
	if version != appleDoubleVersion1 && version != appleDoubleVersion2 {
		return appleDoubleResourceDescriptor{}, false, fmt.Errorf("unsupported AppleDouble version %#08x", version)
	}

	entryCount := binary.BigEndian.Uint16(header[24:26])
	if entryCount > maxAppleDoubleEntryCount {
		return appleDoubleResourceDescriptor{}, false, fmt.Errorf("AppleDouble entry count %d exceeds limit %d", entryCount, maxAppleDoubleEntryCount)
	}
	descriptorBytes := int64(entryCount) * appleDoubleEntrySize
	descriptorEnd := int64(appleDoubleHeaderSize) + descriptorBytes
	if descriptorEnd > fileSize {
		return appleDoubleResourceDescriptor{}, false, fmt.Errorf("AppleDouble descriptors end at %d beyond file size %d", descriptorEnd, fileSize)
	}

	descriptors := make([]byte, descriptorBytes)
	if descriptorBytes > 0 {
		if _, err := r.ReadAt(descriptors, appleDoubleHeaderSize); err != nil {
			return appleDoubleResourceDescriptor{}, false, fmt.Errorf("read AppleDouble descriptors: %w", err)
		}
	}
	for offset := 0; offset < len(descriptors); offset += appleDoubleEntrySize {
		entry := descriptors[offset : offset+appleDoubleEntrySize]
		if binary.BigEndian.Uint32(entry[0:4]) != appleDoubleResourceEntryID {
			continue
		}
		resourceOffset := int64(binary.BigEndian.Uint32(entry[4:8]))
		resourceSize := int64(binary.BigEndian.Uint32(entry[8:12]))
		if resourceOffset < descriptorEnd {
			return appleDoubleResourceDescriptor{}, false, fmt.Errorf("AppleDouble resource offset %d overlaps header ending at %d", resourceOffset, descriptorEnd)
		}
		if resourceOffset > fileSize || resourceSize > fileSize-resourceOffset {
			return appleDoubleResourceDescriptor{}, false, fmt.Errorf("AppleDouble resource range [%d,%d) exceeds file size %d", resourceOffset, resourceOffset+resourceSize, fileSize)
		}
		return appleDoubleResourceDescriptor{offset: resourceOffset, size: resourceSize}, true, nil
	}

	return appleDoubleResourceDescriptor{}, false, nil
}

func openAppleDoubleResourceFork(path string) (*os.File, int64, error) {
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("open AppleDouble file: %w", err)
	}
	closeOnError := func(err error) (*os.File, int64, error) {
		_ = file.Close()
		return nil, 0, err
	}

	info, err := file.Stat()
	if err != nil {
		return closeOnError(fmt.Errorf("stat AppleDouble file: %w", err))
	}
	if info.IsDir() {
		return closeOnError(fmt.Errorf("AppleDouble path is a directory"))
	}
	descriptor, found, err := parseAppleDoubleResourceFork(file, info.Size())
	if err != nil {
		return closeOnError(err)
	}
	if !found || descriptor.size == 0 {
		_ = file.Close()
		return nil, 0, nil
	}
	if _, err := file.Seek(descriptor.offset, io.SeekStart); err != nil {
		return closeOnError(fmt.Errorf("seek to AppleDouble resource fork: %w", err))
	}
	return file, descriptor.size, nil
}

func (m *Model) performFileTransfer(serverAddr, downloadDir, taskID, fileName string, refNum [4]byte, transferSize uint32) tea.Msg {
	return m.performFileTransferWithEffects(serverAddr, downloadDir, taskID, fileName, refNum, transferSize, openDownloadOutput, m.resolvedDialContext())
}

func (m *Model) performFileTransferWithOpener(serverAddr, downloadDir, taskID, fileName string, refNum [4]byte, transferSize uint32, openOutput downloadOutputOpener) tea.Msg {
	return m.performFileTransferWithEffects(serverAddr, downloadDir, taskID, fileName, refNum, transferSize, openOutput, m.resolvedDialContext())
}

func (m *Model) performFileTransferWithEffects(serverAddr, downloadDir, taskID, fileName string, refNum [4]byte, transferSize uint32, openOutput downloadOutputOpener, dialContext dialContextFunc) tea.Msg {
	localPath, err := resolveDownloadPath(downloadDir, fileName, !m.nativeResourceForks)
	if err != nil {
		return failedTaskStatus(taskID, "", fmt.Errorf("invalid download path: %w", err))
	}

	ftAddr, err := fileTransferAddress(serverAddr)
	if err != nil {
		return failedTaskStatus(taskID, localPath, fmt.Errorf("invalid server address: %w", err))
	}

	m.logger.Info("Connecting to file transfer server", "addr", ftAddr, "refNum", uint32Value(refNum))

	conn, err := dialFileTransfer(ftAddr, dialContext)
	if err != nil {
		m.logger.Error("File transfer connection failed", "err", err)
		return failedTaskStatus(taskID, "", fmt.Errorf("connection failed: %w", err))
	}
	defer func() {
		_ = conn.Close()
	}()

	// Send HTXF handshake
	m.logger.Info("Sending HTXF handshake", "refNum", uint32Value(refNum), "transferSize", transferSize)
	if err := sendTransferHeader(conn, hotline.TransferHeader{RefNum: refNum, DataSize: transferSize}); err != nil {
		m.logger.Error("Handshake failed", "err", err)
		return failedTaskStatus(taskID, "", fmt.Errorf("handshake failed: %w", err))
	}

	m.logger.Info("Downloading to", "path", localPath)

	if _, err := m.receiveFlattenedFile(conn, localPath, transferSize, openOutput, transferProgress{taskID: taskID}); err != nil {
		return failedTaskStatus(taskID, localPath, err)
	}

	m.logger.Info("File download completed", "path", localPath)
	return taskStatusMsg{taskID: taskID, status: TaskCompleted, path: localPath}
}

// receiveFlattenedFile reads one flattened file object from conn and stores its
// data fork at localPath (and any resource fork on the file itself or, without
// native forks, in an AppleDouble sidecar).
// transferSize is the size the server advertised for the object; zero disables
// the advertised-size checks. It returns the number of data fork bytes written.
// Files created for an object that fails part-way are removed.
func (m *Model) receiveFlattenedFile(conn io.Reader, localPath string, transferSize uint32, openOutput downloadOutputOpener, progress transferProgress) (int64, error) {
	// Read FlattenedFileObject header (22 bytes for the main header)
	ffoHeader := make([]byte, flattenedFileHeaderSize)
	if _, err := io.ReadFull(conn, ffoHeader); err != nil {
		m.logger.Error("Failed to read FFO header", "err", err)
		return 0, fmt.Errorf("read FFO header failed: %w", err)
	}

	// Parse fork count from FlatFileHeader
	forkCount, err := parseFlattenedFileHeader(ffoHeader)
	if err != nil {
		return 0, fmt.Errorf("invalid FFO header: %w", err)
	}
	m.logger.Info("FFO header", "forkCount", forkCount)
	declaredSize := uint64(flattenedFileHeaderSize)
	var declaredPayload uint64

	// Read information fork header (16 bytes)
	infoForkHeader := make([]byte, flattenedForkHeaderSize)
	if _, err := io.ReadFull(conn, infoForkHeader); err != nil {
		m.logger.Error("Failed to read info fork header", "err", err)
		return 0, fmt.Errorf("read info fork header failed: %w", err)
	}

	infoForkSize, err := parseFlattenedForkHeader(infoForkHeader, "INFO", transferSize)
	if err != nil {
		return 0, fmt.Errorf("invalid info fork header: %w", err)
	}
	declaredSize, err = addFlattenedForkSize(declaredSize, infoForkSize)
	if err != nil {
		return 0, fmt.Errorf("invalid info fork size: %w", err)
	}
	declaredPayload, err = addAdvertisedForkPayload(declaredPayload, infoForkSize, transferSize)
	if err != nil {
		return 0, fmt.Errorf("invalid info fork size: %w", err)
	}
	m.logger.Info("Info fork", "size", infoForkSize)

	// Read and discard information fork data
	if _, err := io.CopyN(io.Discard, conn, int64(infoForkSize)); err != nil {
		m.logger.Error("Failed to read info fork", "err", err)
		return 0, fmt.Errorf("read info fork failed: %w", err)
	}

	// Read data fork header
	dataForkHeader := make([]byte, flattenedForkHeaderSize)
	if _, err := io.ReadFull(conn, dataForkHeader); err != nil {
		m.logger.Error("Failed to read data fork header", "err", err)
		return 0, fmt.Errorf("read data fork header failed: %w", err)
	}

	dataForkSize, err := parseFlattenedForkHeader(dataForkHeader, "DATA", transferSize)
	if err != nil {
		return 0, fmt.Errorf("invalid data fork header: %w", err)
	}
	declaredSize, err = addFlattenedForkSize(declaredSize, dataForkSize)
	if err != nil {
		return 0, fmt.Errorf("invalid data fork size: %w", err)
	}
	declaredPayload, err = addAdvertisedForkPayload(declaredPayload, dataForkSize, transferSize)
	if err != nil {
		return 0, fmt.Errorf("invalid data fork size: %w", err)
	}
	m.logger.Info("Data fork", "size", dataForkSize)

	// Do not create local files until the server's required protocol headers
	// have been validated.
	if err := os.MkdirAll(filepath.Dir(localPath), 0755); err != nil {
		m.logger.Error("Failed to create directory", "err", err)
		return 0, fmt.Errorf("mkdir failed: %w", err)
	}
	file, err := openOutput(localPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		m.logger.Error("Failed to create file", "err", err)
		return 0, fmt.Errorf("create file failed: %w", err)
	}
	downloadComplete := false
	fileClosed := false
	resourcePath := ""
	resourceCreated := false
	defer func() {
		if !fileClosed {
			if err := file.Close(); err != nil {
				m.logger.Error("Closing incomplete downloaded file failed", "path", localPath, "err", err)
			}
		}
		if !downloadComplete {
			if err := os.Remove(localPath); err != nil && !os.IsNotExist(err) {
				m.logger.Error("Removing incomplete downloaded file failed", "path", localPath, "err", err)
			}
			if resourceCreated {
				if err := os.Remove(resourcePath); err != nil && !os.IsNotExist(err) {
					m.logger.Error("Removing incomplete resource fork file failed", "path", resourcePath, "err", err)
				}
			}
		}
	}()

	// Stream data fork to file with progress tracking
	if err := m.copyWithTaskProgress(file, conn, int64(dataForkSize), progress); err != nil {
		m.logger.Error("Data transfer failed", "err", err)
		return 0, fmt.Errorf("data transfer failed: %w", err)
	}
	if err := file.Close(); err != nil {
		m.logger.Error("Closing downloaded file failed", "err", err)
		return 0, fmt.Errorf("close downloaded file failed: %w", err)
	}
	fileClosed = true

	// Handle resource fork if present
	if forkCount == 3 {
		m.logger.Info("Resource fork present, reading...")

		// Read resource fork header
		resForkHeader := make([]byte, flattenedForkHeaderSize)
		if _, err := io.ReadFull(conn, resForkHeader); err != nil {
			m.logger.Error("read resource fork header failed", "err", err)
			return 0, fmt.Errorf("read resource fork header failed: %w", err)
		}

		resForkSize, parseErr := parseFlattenedForkHeader(resForkHeader, "MACR", transferSize)
		if parseErr != nil {
			return 0, fmt.Errorf("invalid resource fork header: %w", parseErr)
		}
		declaredSize, parseErr = addFlattenedForkSize(declaredSize, resForkSize)
		if parseErr != nil {
			return 0, fmt.Errorf("invalid resource fork size: %w", parseErr)
		}
		declaredPayload, parseErr = addAdvertisedForkPayload(declaredPayload, resForkSize, transferSize)
		if parseErr != nil {
			return 0, fmt.Errorf("invalid resource fork size: %w", parseErr)
		}
		m.logger.Info("Resource fork", "size", resForkSize)

		// An empty resource fork is no resource fork: save nothing for it.
		if resForkSize == 0 {
			downloadComplete = true
			return int64(dataForkSize), nil
		}

		// Save the resource fork on the file itself where the platform has
		// one, and in an AppleDouble sidecar elsewhere.
		resourcePath = appleDoubleSidecarPath(localPath)
		if m.nativeResourceForks {
			resourcePath = nativeResourceForkPath(localPath)
		}
		resFile, err := openOutput(resourcePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			m.logger.Error("create resource fork file failed", "err", err)
			return 0, fmt.Errorf("create resource fork file failed: %w", err)
		}
		// A native fork goes away with the data file; only a sidecar needs
		// removing separately.
		resourceCreated = !m.nativeResourceForks
		resourceFileClosed := false
		defer func() {
			if !resourceFileClosed {
				if err := resFile.Close(); err != nil {
					m.logger.Error("Closing incomplete resource fork file failed", "path", resourcePath, "err", err)
				}
			}
		}()

		if !m.nativeResourceForks {
			if err := m.writeAppleDoubleHeader(resFile, resForkSize); err != nil {
				m.logger.Error("write AppleDouble header failed", "err", err)
				return 0, fmt.Errorf("write AppleDouble header failed: %w", err)
			}
		}

		// Copy resource fork data
		if _, err := io.CopyN(resFile, conn, int64(resForkSize)); err != nil {
			m.logger.Error("resource fork transfer failed", "err", err)
			return 0, fmt.Errorf("resource fork transfer failed: %w", err)
		}
		if err := resFile.Close(); err != nil {
			m.logger.Error("Closing resource fork file failed", "err", err)
			return 0, fmt.Errorf("close resource fork file failed: %w", err)
		}
		resourceFileClosed = true

		m.logger.Info("Resource fork saved", "path", resourcePath)
	}

	downloadComplete = true
	return int64(dataForkSize), nil
}

func failedTaskStatus(taskID, path string, err error) taskStatusMsg {
	return taskStatusMsg{taskID: taskID, status: TaskFailed, err: err, path: path}
}

// transferProgress identifies the task a copy reports progress for. Folder
// transfers copy many files under one task, so baseBytes carries the bytes
// already transferred by earlier items and items the number of finished items.
type transferProgress struct {
	taskID    string
	baseBytes int64
	items     int
}

func (p transferProgress) message(written int64) taskProgressMsg {
	return taskProgressMsg{taskID: p.taskID, bytes: p.baseBytes + written, items: p.items}
}

func (m *Model) copyWithProgress(dst io.Writer, src io.Reader, size int64, taskID string) error {
	return m.copyWithTaskProgress(dst, src, size, transferProgress{taskID: taskID})
}

// copyWithTaskProgress streams exactly size bytes and reports progress.
func (m *Model) copyWithTaskProgress(dst io.Writer, src io.Reader, size int64, progress transferProgress) error {
	buf := make([]byte, 32*1024) // 32KB buffer
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	var written int64
	for written < size {
		toRead := int64(len(buf))
		if size-written < toRead {
			toRead = size - written
		}

		n, err := src.Read(buf[:toRead])
		if n > 0 {
			writtenNow, writeErr := dst.Write(buf[:n])
			if writeErr != nil {
				return writeErr
			}
			if writtenNow != n {
				return io.ErrShortWrite
			}
			written += int64(n)

			// Send progress update
			select {
			case <-ticker.C:
				m.send(progress.message(written))
			default:
			}
		}
		if err == io.EOF {
			if written != size {
				return io.ErrUnexpectedEOF
			}
			break
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrNoProgress
		}
	}

	// Send final progress update
	m.send(progress.message(written))

	return nil
}

// resolveDownloadPath picks where a download is stored: under the name that
// the server gave, as text, or another one when that is taken. With avoidSidecar, a name also counts as taken when its
// AppleDouble sidecar exists, so a download with a resource fork never
// collides with a sidecar left behind by an earlier one.
func resolveDownloadPath(downloadDir, fileName string, avoidSidecar bool) (string, error) {
	fileName = decodeHotlineText([]byte(fileName))
	if fileName == "" || fileName == "." || fileName == ".." ||
		filepath.IsAbs(fileName) || strings.ContainsAny(fileName, `/\`) {
		return "", fmt.Errorf("unsafe file name %q", fileName)
	}

	ext := filepath.Ext(fileName)
	nameWithoutExt := strings.TrimSuffix(fileName, ext)
	candidate := fileName
	for i := 1; ; i++ {
		taken, err := downloadNameTaken(downloadDir, candidate, avoidSidecar)
		if err != nil {
			return "", fmt.Errorf("check download path: %w", err)
		}
		if !taken {
			return filepath.Join(downloadDir, candidate), nil
		}
		candidate = fmt.Sprintf("%s (%d)%s", nameWithoutExt, i, ext)
	}
}

// appleDoubleSidecarPath is where the resource fork of the file at path is kept.
func appleDoubleSidecarPath(path string) string {
	return filepath.Join(filepath.Dir(path), "._"+filepath.Base(path))
}

// nativeResourceForkPath names the resource fork macOS keeps on the file at path.
func nativeResourceForkPath(path string) string {
	return filepath.Join(path, "..namedfork", "rsrc")
}

// openNativeResourceFork opens the resource fork stored on the file at path.
// It returns a nil file when the file has none.
func openNativeResourceFork(path string) (*os.File, int64, error) {
	file, err := os.Open(nativeResourceForkPath(path))
	if os.IsNotExist(err) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("open resource fork: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, 0, fmt.Errorf("stat resource fork: %w", err)
	}
	if info.Size() == 0 {
		_ = file.Close()
		return nil, 0, nil
	}
	return file, info.Size(), nil
}

// openLocalResourceFork opens the resource fork to upload with the file at
// localPath, positioned at its first byte. A native fork wins; a file without
// one falls back to its AppleDouble sidecar. It returns a nil file when there
// is no resource fork.
func (m *Model) openLocalResourceFork(localPath string) (*os.File, int64, error) {
	if m.nativeResourceForks {
		file, size, err := openNativeResourceFork(localPath)
		if err != nil || file != nil {
			return file, size, err
		}
	}
	file, size, err := openAppleDoubleResourceFork(appleDoubleSidecarPath(localPath))
	if err != nil {
		return nil, 0, fmt.Errorf("invalid AppleDouble resource fork: %w", err)
	}
	return file, size, nil
}

func downloadNameTaken(downloadDir, name string, avoidSidecar bool) (bool, error) {
	path := filepath.Join(downloadDir, name)
	paths := []string{path}
	if avoidSidecar {
		paths = append(paths, appleDoubleSidecarPath(path))
	}
	for _, p := range paths {
		if _, err := os.Lstat(p); err == nil {
			return true, nil
		} else if !os.IsNotExist(err) {
			return false, err
		}
	}
	return false, nil
}

// writeAppleDoubleHeader writes a minimal AppleDouble header for resource fork storage
func (m *Model) writeAppleDoubleHeader(w io.Writer, resourceForkSize uint32) error {
	// AppleDouble magic number
	if err := writeFull(w, []byte{0x00, 0x05, 0x16, 0x07}); err != nil {
		return err
	}

	// Version (0x00020000)
	if err := writeFull(w, []byte{0x00, 0x02, 0x00, 0x00}); err != nil {
		return err
	}

	// Filler (16 bytes of zeros)
	if err := writeFull(w, make([]byte, 16)); err != nil {
		return err
	}

	// Number of entries (1 for resource fork)
	if err := writeFull(w, []byte{0x00, 0x01}); err != nil {
		return err
	}

	// Entry descriptor for resource fork
	// Entry ID: 2 (resource fork)
	if err := writeFull(w, []byte{0x00, 0x00, 0x00, 0x02}); err != nil {
		return err
	}

	// Offset: 82 (size of header)
	if err := writeFull(w, []byte{0x00, 0x00, 0x00, 0x52}); err != nil {
		return err
	}

	// Length: resource fork size
	sizeBytes := make([]byte, 4)
	binary.BigEndian.PutUint32(sizeBytes, resourceForkSize)
	if err := writeFull(w, sizeBytes); err != nil {
		return err
	}

	// The entry descriptor points at byte 82, so pad the 38-byte descriptor
	// block before writing resource fork data.
	if err := writeFull(w, make([]byte, 44)); err != nil {
		return err
	}

	return nil
}

// performFileUpload handles the entire file upload process without mutating
// Model or Task. Its returned message is applied by Model.Update.
func (m *Model) performFileUpload(serverAddr, taskID, localPath string, refNum [4]byte) tea.Msg {
	return m.performFileUploadWithDial(serverAddr, taskID, localPath, refNum, resumeOffsets{}, sendMacRoman, m.resolvedDialContext())
}

// performFileUploadWithDial uploads what follows the resume offsets, which are
// zero for a whole file.
func (m *Model) performFileUploadWithDial(serverAddr, taskID, localPath string, refNum [4]byte, resume resumeOffsets, encoding textEncoding, dialContext dialContextFunc) tea.Msg {
	// Open local file
	file, err := os.Open(localPath)
	if err != nil {
		m.logger.Error("Failed to open file", "err", err)
		return failedTaskStatus(taskID, localPath, fmt.Errorf("open file failed: %w", err))
	}
	defer func() {
		_ = file.Close()
	}()

	fileInfo, err := file.Stat()
	if err != nil {
		return failedTaskStatus(taskID, localPath, fmt.Errorf("stat file failed: %w", err))
	}

	if resume.data > fileInfo.Size() {
		return failedTaskStatus(taskID, localPath, errors.New("the unfinished upload on the server is larger than this file"))
	}
	upload, err := m.prepareFlattenedUpload(file, fileInfo, localPath, resume, encoding)
	if err != nil {
		return failedTaskStatus(taskID, localPath, err)
	}
	defer upload.Close()

	// Connect to file transfer port (server port + 1)
	ftAddr, err := fileTransferAddress(serverAddr)
	if err != nil {
		return failedTaskStatus(taskID, localPath, fmt.Errorf("invalid server address: %w", err))
	}

	m.logger.Info("Connecting to file transfer server", "addr", ftAddr, "refNum", uint32Value(refNum))

	conn, err := dialFileTransfer(ftAddr, dialContext)
	if err != nil {
		m.logger.Error("File transfer connection failed", "err", err)
		return failedTaskStatus(taskID, localPath, fmt.Errorf("connection failed: %w", err))
	}
	sent := false
	defer func() {
		if !sent {
			_ = conn.Close()
		}
	}()

	// Send HTXF handshake with total transfer size
	m.logger.Info("Sending HTXF handshake", "refNum", uint32Value(refNum), "totalSize", upload.totalSize, "fileSize", fileInfo.Size(), "resumeFrom", resume.data)
	if err := sendTransferHeader(conn, hotline.TransferHeader{RefNum: refNum, DataSize: upload.totalSize}); err != nil {
		m.logger.Error("Handshake failed", "err", err)
		return failedTaskStatus(taskID, localPath, fmt.Errorf("handshake failed: %w", err))
	}

	// Send FlattenedFileObject
	if err := m.sendFlattenedUpload(conn, upload, transferProgress{taskID: taskID, baseBytes: resume.data}); err != nil {
		m.logger.Error("Upload failed", "err", err)
		return failedTaskStatus(taskID, localPath, err)
	}

	m.logger.Info("File upload completed", "file", fileInfo.Name())
	sent = true
	return taskStatusMsg{taskID: taskID, status: TaskCompleted, path: localPath, saved: closeAfterServer(conn)}
}

// uploadSaveTimeout is how long to wait for a server to close the connection
// of an upload that has been sent.
const uploadSaveTimeout = 15 * time.Second

// closeAfterServer closes the connection of a sent upload once the server has
// closed it, which the original servers do as soon as they have saved the
// file, or has had long enough. The channel is closed at the same time.
func closeAfterServer(conn net.Conn) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		// Say that no more is coming, for a server that waits for that.
		if c, ok := conn.(interface{ CloseWrite() error }); ok {
			_ = c.CloseWrite()
		}
		_ = conn.SetReadDeadline(time.Now().Add(uploadSaveTimeout))
		_, _ = io.Copy(io.Discard, conn)
		_ = conn.Close()
	}()
	return done
}

// flattenedUpload is a local file prepared for sending as a flattened file
// object. Its sizes exclude any bytes a resumed transfer skips.
type flattenedUpload struct {
	infoFork     []byte
	data         io.Reader
	dataSize     int64
	resource     *os.File // nil when no resource fork is sent
	resourceSize int64
	totalSize    uint32 // size of the whole flattened object on the wire
}

func (u *flattenedUpload) Close() {
	if u.resource != nil {
		_ = u.resource.Close()
	}
}

// prepareFlattenedUpload validates a file and any resource fork and positions
// both forks at the given resume offsets.
func (m *Model) prepareFlattenedUpload(file *os.File, fileInfo os.FileInfo, localPath string, resume resumeOffsets, encoding textEncoding) (*flattenedUpload, error) {
	dataOffset, resourceOffset := resume.data, resume.resource
	infoFork, err := m.createInfoFork(fileInfo, encoding)
	if err != nil {
		return nil, fmt.Errorf("create information fork: %w", err)
	}

	if dataOffset < 0 || dataOffset > fileInfo.Size() {
		return nil, fmt.Errorf("resume offset %d is outside the %d byte data fork", dataOffset, fileInfo.Size())
	}
	if dataOffset > 0 {
		if _, err := file.Seek(dataOffset, io.SeekStart); err != nil {
			return nil, fmt.Errorf("seek to resume offset: %w", err)
		}
	}

	// Validate and open any resource fork.
	resFile, resForkSize, err := m.openLocalResourceFork(localPath)
	if err != nil {
		return nil, fmt.Errorf("validate resource fork: %w", err)
	}
	upload := &flattenedUpload{
		infoFork:     infoFork,
		data:         file,
		dataSize:     fileInfo.Size() - dataOffset,
		resource:     resFile,
		resourceSize: resForkSize,
	}
	if resFile != nil && resourceOffset != 0 {
		if resourceOffset < 0 || resourceOffset > resForkSize {
			upload.Close()
			return nil, fmt.Errorf("resume offset %d is outside the %d byte resource fork", resourceOffset, resForkSize)
		}
		if _, err := resFile.Seek(resourceOffset, io.SeekCurrent); err != nil {
			upload.Close()
			return nil, fmt.Errorf("seek to resource fork resume offset: %w", err)
		}
		upload.resourceSize -= resourceOffset
	}
	if upload.resource != nil && upload.resourceSize == 0 {
		upload.Close()
		upload.resource = nil
	}

	upload.totalSize, err = calculateUploadTransferSize(upload.dataSize, len(infoFork), upload.resourceSize)
	if err != nil {
		upload.Close()
		return nil, fmt.Errorf("validate flattened file size: %w", err)
	}
	return upload, nil
}

// sendFlattenedUpload writes the flattened file object for a prepared upload.
func (m *Model) sendFlattenedUpload(conn io.Writer, upload *flattenedUpload, progress transferProgress) error {
	hasResourceFork := upload.resource != nil

	// FlatFileHeader (24 bytes)
	ffoHeader := make([]byte, flattenedFileHeaderSize)
	// MAGIC (4 bytes): the original servers keep nothing of a file without it
	copy(ffoHeader[0:4], "FILP")
	// VERSION (2 bytes): 0x0001
	binary.BigEndian.PutUint16(ffoHeader[4:6], 1)
	// RSVD (16 bytes): zeros
	// Fork count (2 bytes): 2 or 3 (info + data + optional resource)
	forkCount := uint16(2)
	if hasResourceFork {
		forkCount = 3
	}
	binary.BigEndian.PutUint16(ffoHeader[22:24], forkCount)

	if err := writeFull(conn, ffoHeader); err != nil {
		return fmt.Errorf("write FFO header: %w", err)
	}

	// Info fork header + data
	if err := writeFull(conn, upload.infoFork); err != nil {
		return fmt.Errorf("write info fork: %w", err)
	}

	// Data fork header (16 bytes)
	dataForkHeader := make([]byte, flattenedForkHeaderSize)
	// Fork type (4 bytes): "DATA"
	copy(dataForkHeader[0:4], "DATA")
	// Compression (2 bytes): 0 (none)
	// RSVD (2 bytes): zeros
	// RSVD (4 bytes): zeros
	// Data size (4 bytes)
	binary.BigEndian.PutUint32(dataForkHeader[12:16], uint32(upload.dataSize))

	if err := writeFull(conn, dataForkHeader); err != nil {
		return fmt.Errorf("write data fork header: %w", err)
	}

	// Stream file data with progress tracking
	if err := m.copyWithTaskProgress(conn, upload.data, upload.dataSize, progress); err != nil {
		return fmt.Errorf("data transfer: %w", err)
	}

	// Send resource fork if present
	if hasResourceFork {
		resForkHeader := make([]byte, flattenedForkHeaderSize)
		copy(resForkHeader[0:4], "MACR") // Resource fork type
		binary.BigEndian.PutUint32(resForkHeader[12:16], uint32(upload.resourceSize))

		if err := writeFull(conn, resForkHeader); err != nil {
			return fmt.Errorf("write resource fork header: %w", err)
		}

		// Copy resource fork data
		if _, err := io.CopyN(conn, upload.resource, upload.resourceSize); err != nil {
			return fmt.Errorf("resource fork transfer: %w", err)
		}

		m.logger.Info("Resource fork uploaded", "size", upload.resourceSize)
	}

	return nil
}

// createInfoFork creates a properly formatted Hotline information fork with
// file metadata including type codes, timestamps, and filename.
// Returns a complete byte slice containing both the fork header (16 bytes)
// and the serialized InfoFork data, or a serialization error.
func (m *Model) createInfoFork(fileInfo os.FileInfo, encoding textEncoding) ([]byte, error) {
	// Get file type and creator codes based on file extension
	ft := hotline.FileTypeFromFilename(fileInfo.Name())

	// Convert modification time to Hotline's 8-byte time format
	mTime := hotline.NewFileTime(fileInfo.ModTime())

	// Create the information fork using the hotline library constructor
	infoFork := hotline.NewInfoFork(string(encoding.encode(fileInfo.Name())), mTime, ft)

	return serializeInfoFork(infoFork)
}

// serializeInfoFork returns the information fork's header followed by the fork itself.
func serializeInfoFork(infoFork encoding.BinaryMarshaler) ([]byte, error) {
	infoForkData, err := infoFork.MarshalBinary()
	if err != nil {
		return nil, fmt.Errorf("serialize information fork: %w", err)
	}

	header, err := hotline.ForkHeader{
		ForkType: hotline.ForkTypeINFO,
		DataSize: uint32(len(infoForkData)),
	}.MarshalBinary()
	if err != nil {
		return nil, fmt.Errorf("serialize information fork header: %w", err)
	}

	return slices.Concat(header, infoForkData), nil
}

// copyWithProgressUpload streams data with progress tracking for uploads
func (m *Model) copyWithProgressUpload(dst io.Writer, src io.Reader, size int64, taskID string) error {
	return m.copyWithTaskProgress(dst, src, size, transferProgress{taskID: taskID})
}

// Helper function to format speed
func formatSpeed(bytesPerSec float64) string {
	if bytesPerSec < 1024 {
		return fmt.Sprintf("%.0f B/s", bytesPerSec)
	} else if bytesPerSec < 1024*1024 {
		return fmt.Sprintf("%.1f KB/s", bytesPerSec/1024)
	} else {
		return fmt.Sprintf("%.1f MB/s", bytesPerSec/(1024*1024))
	}
}
