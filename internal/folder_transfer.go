package internal

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/mobius/hotline"
)

// Folder transfers run over one HTXF connection. After the handshake the two
// sides exchange an item header per file or subfolder and a two-byte action
// telling the sender what to do with it:
//
//	download: client -> action(next); then per item:
//	          server -> header; client -> action;
//	          on "send": server -> size(4) + flattened file; client -> action(next)
//	upload:   server -> action(next); then per item:
//	          client -> header; server -> action;
//	          on "send"/"resume": client -> size(4) + flattened file; server -> action(next)
//
// An item header is size(2) type(2) path, where type is 0 for a file and 1 for
// a folder and path is a Hotline-encoded path relative to the transfer root.
const (
	folderActionSendFile   = uint16(hotline.DlFldrActionSendFile)
	folderActionResumeFile = uint16(hotline.DlFldrActionResumeFile)
	folderActionNextFile   = uint16(hotline.DlFldrActionNextFile)

	folderItemTypeFile   = uint16(0)
	folderItemTypeFolder = uint16(1)

	folderTransferHandshakeType = uint16(1)
	maxFolderItemCount          = math.MaxUint16
	maxFolderItemNameLength     = 255
	folderResumeHeaderSize      = 42
	folderResumeForkEntrySize   = 16
)

// folderUploadItem is one file or subfolder of a folder upload. relPath is
// slash-separated and relative to the uploaded folder.
type folderUploadItem struct {
	relPath string
	isDir   bool
	size    int64
}

// folderDownloadItem is a decoded item header received during a folder download.
type folderDownloadItem struct {
	itemType uint16
	segments []string
}

func folderTransferHandshake(refNum [4]byte) []byte {
	handshake := make([]byte, 16)
	copy(handshake[0:4], "HTXF")
	copy(handshake[4:8], refNum[:])
	// handshake[8:12] is the data size, which is zero for folder transfers.
	binary.BigEndian.PutUint16(handshake[12:14], folderTransferHandshakeType)
	return handshake
}

func readFolderAction(r io.Reader) (uint16, error) {
	action := make([]byte, 2)
	if _, err := io.ReadFull(r, action); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint16(action), nil
}

func writeFolderAction(w io.Writer, action uint16) error {
	return writeFull(w, binary.BigEndian.AppendUint16(nil, action))
}

// validateFolderItemName rejects names that could escape the folder they are
// created in or that the local filesystem cannot represent.
func validateFolderItemName(name string) error {
	if name == "" || name == "." || name == ".." ||
		strings.ContainsAny(name, "/\\\x00") || !filepath.IsLocal(name) {
		return fmt.Errorf("unsafe item name %q", name)
	}
	return nil
}

func readFolderItemHeader(r io.Reader) (folderDownloadItem, error) {
	sizeBytes := make([]byte, 2)
	if _, err := io.ReadFull(r, sizeBytes); err != nil {
		return folderDownloadItem{}, err
	}
	size := int(binary.BigEndian.Uint16(sizeBytes))
	if size < 4 {
		return folderDownloadItem{}, fmt.Errorf("item header is %d bytes, want at least 4", size)
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(r, body); err != nil {
		return folderDownloadItem{}, err
	}

	item := folderDownloadItem{itemType: binary.BigEndian.Uint16(body[0:2])}
	segmentCount := int(binary.BigEndian.Uint16(body[2:4]))
	if segmentCount == 0 {
		return folderDownloadItem{}, errors.New("item header has an empty path")
	}
	rest := body[4:]
	for range segmentCount {
		if len(rest) < 3 {
			return folderDownloadItem{}, errors.New("item path is truncated")
		}
		nameLength := int(rest[2])
		if len(rest) < 3+nameLength {
			return folderDownloadItem{}, errors.New("item path is truncated")
		}
		name := string(rest[3 : 3+nameLength])
		if err := validateFolderItemName(name); err != nil {
			return folderDownloadItem{}, err
		}
		item.segments = append(item.segments, name)
		rest = rest[3+nameLength:]
	}
	if len(rest) != 0 {
		return folderDownloadItem{}, fmt.Errorf("item header has %d trailing bytes", len(rest))
	}
	return item, nil
}

func (m *Model) performFolderDownloadWithEffects(serverAddr, downloadDir, taskID, folderName string, refNum [4]byte, itemCount int, openOutput downloadOutputOpener, dialContext dialContextFunc) tea.Msg {
	rootPath, err := resolveDownloadPath(downloadDir, folderName, !m.nativeResourceForks)
	if err != nil {
		return failedTaskStatus(taskID, "", fmt.Errorf("invalid download path: %w", err))
	}

	ftAddr, err := fileTransferAddress(serverAddr)
	if err != nil {
		return failedTaskStatus(taskID, rootPath, fmt.Errorf("invalid server address: %w", err))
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

	// The handshake is followed by the request for the first item.
	opening := binary.BigEndian.AppendUint16(folderTransferHandshake(refNum), folderActionNextFile)
	if err := writeFull(conn, opening); err != nil {
		m.logger.Error("Handshake failed", "err", err)
		return failedTaskStatus(taskID, "", fmt.Errorf("handshake failed: %w", err))
	}

	if err := os.MkdirAll(downloadDir, 0755); err != nil {
		return failedTaskStatus(taskID, rootPath, fmt.Errorf("mkdir failed: %w", err))
	}
	// Mkdir (not MkdirAll) so a folder that appeared since the path was
	// resolved is never merged into.
	if err := os.Mkdir(rootPath, 0755); err != nil {
		return failedTaskStatus(taskID, rootPath, fmt.Errorf("mkdir failed: %w", err))
	}

	m.logger.Info("Downloading folder to", "path", rootPath, "items", itemCount)
	if err := m.receiveFolderItems(conn, rootPath, taskID, itemCount, openOutput); err != nil {
		m.logger.Error("Folder download failed", "err", err)
		return failedTaskStatus(taskID, rootPath, err)
	}

	m.logger.Info("Folder download completed", "path", rootPath)
	return taskStatusMsg{taskID: taskID, status: TaskCompleted, path: rootPath}
}

// receiveFolderItems downloads itemCount items into rootPath. Items that were
// fully received before a failure are kept.
func (m *Model) receiveFolderItems(conn io.ReadWriter, rootPath, taskID string, itemCount int, openOutput downloadOutputOpener) error {
	progress := transferProgress{taskID: taskID}
	for index := range itemCount {
		last := index == itemCount-1
		item, err := readFolderItemHeader(conn)
		if err != nil {
			return fmt.Errorf("read header for item %d of %d failed: %w", index+1, itemCount, err)
		}
		displayPath := strings.Join(item.segments, "/")
		localPath := filepath.Join(append([]string{rootPath}, item.segments...)...)

		switch item.itemType {
		case folderItemTypeFolder:
			if err := os.MkdirAll(localPath, 0755); err != nil {
				return fmt.Errorf("create folder %q failed: %w", displayPath, err)
			}
		case folderItemTypeFile:
			if err := writeFolderAction(conn, folderActionSendFile); err != nil {
				return fmt.Errorf("request %q failed: %w", displayPath, err)
			}
			sizeBytes := make([]byte, 4)
			if _, err := io.ReadFull(conn, sizeBytes); err != nil {
				return fmt.Errorf("read size of %q failed: %w", displayPath, err)
			}
			written, err := m.receiveFlattenedFile(conn, localPath, binary.BigEndian.Uint32(sizeBytes), openOutput, progress)
			if err != nil {
				return fmt.Errorf("download %q: %w", displayPath, err)
			}
			progress.baseBytes += written
		default:
			m.logger.Warn("Skipping folder item of unknown type", "path", displayPath, "type", item.itemType)
		}

		// Ask for the next item. The server may already have hung up after
		// sending the final one, so a failure there is not an error.
		if err := writeFolderAction(conn, folderActionNextFile); err != nil && !last {
			return fmt.Errorf("request item after %q failed: %w", displayPath, err)
		}
		progress.items = index + 1
		m.send(progress.message(0))
	}
	return nil
}

// scanUploadFolder lists the contents of root for a folder upload, parents
// before children, and returns the combined size of the files. Hidden entries
// (including AppleDouble sidecars, which travel as resource forks) and
// anything that is not a regular file or folder are left out.
func scanUploadFolder(root string) ([]folderUploadItem, int64, error) {
	var items []folderUploadItem
	var totalSize int64
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.IsDir() && !entry.Type().IsRegular() {
			return nil
		}
		relPath, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if len(name) > maxFolderItemNameLength {
			return fmt.Errorf("name of %q is longer than %d bytes", relPath, maxFolderItemNameLength)
		}
		item := folderUploadItem{relPath: filepath.ToSlash(relPath), isDir: entry.IsDir()}
		if !item.isDir {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if uint64(info.Size()) > maxFlattenedTransferSize {
				return fmt.Errorf("%q is too large to upload", relPath)
			}
			item.size = info.Size()
			totalSize += item.size
		}
		if len(items) == maxFolderItemCount {
			return fmt.Errorf("folder has more than %d items", maxFolderItemCount)
		}
		items = append(items, item)
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return items, totalSize, nil
}

// readFolderResumeOffsets reads the resume data a server sends when it already
// holds part of a file, returning the offsets to continue each fork from.
func readFolderResumeOffsets(r io.Reader) (dataOffset, resourceOffset int64, err error) {
	sizeBytes := make([]byte, 2)
	if _, err := io.ReadFull(r, sizeBytes); err != nil {
		return 0, 0, err
	}
	resume := make([]byte, binary.BigEndian.Uint16(sizeBytes))
	if _, err := io.ReadFull(r, resume); err != nil {
		return 0, 0, err
	}
	if len(resume) < folderResumeHeaderSize || string(resume[0:4]) != "RFLT" {
		return 0, 0, errors.New("malformed resume data")
	}
	forkCount := int(binary.BigEndian.Uint16(resume[40:42]))
	entries := resume[folderResumeHeaderSize:]
	if len(entries) < forkCount*folderResumeForkEntrySize {
		return 0, 0, errors.New("truncated resume data")
	}
	for index := range forkCount {
		entry := entries[index*folderResumeForkEntrySize:]
		offset := int64(binary.BigEndian.Uint32(entry[4:8]))
		switch string(entry[0:4]) {
		case "DATA":
			dataOffset = offset
		case "MACR":
			resourceOffset = offset
		}
	}
	return dataOffset, resourceOffset, nil
}

func (m *Model) performFolderUploadWithDial(serverAddr, taskID, localRoot string, items []folderUploadItem, refNum [4]byte, dialContext dialContextFunc) tea.Msg {
	ftAddr, err := fileTransferAddress(serverAddr)
	if err != nil {
		return failedTaskStatus(taskID, localRoot, fmt.Errorf("invalid server address: %w", err))
	}

	m.logger.Info("Connecting to file transfer server", "addr", ftAddr, "refNum", uint32Value(refNum))
	conn, err := dialFileTransfer(ftAddr, dialContext)
	if err != nil {
		m.logger.Error("File transfer connection failed", "err", err)
		return failedTaskStatus(taskID, localRoot, fmt.Errorf("connection failed: %w", err))
	}
	defer func() {
		_ = conn.Close()
	}()

	if err := writeFull(conn, folderTransferHandshake(refNum)); err != nil {
		m.logger.Error("Handshake failed", "err", err)
		return failedTaskStatus(taskID, localRoot, fmt.Errorf("handshake failed: %w", err))
	}

	if err := m.sendFolderItems(conn, localRoot, taskID, items); err != nil {
		m.logger.Error("Folder upload failed", "err", err)
		return failedTaskStatus(taskID, localRoot, err)
	}

	m.logger.Info("Folder upload completed", "path", localRoot, "items", len(items))
	return taskStatusMsg{taskID: taskID, status: TaskCompleted, path: localRoot}
}

func (m *Model) sendFolderItems(conn io.ReadWriter, localRoot, taskID string, items []folderUploadItem) error {
	// The server opens by asking for the first item.
	action, err := readFolderAction(conn)
	if err != nil {
		return fmt.Errorf("read server request failed: %w", err)
	}
	if action != folderActionNextFile {
		return fmt.Errorf("unexpected opening folder action %d", action)
	}

	progress := transferProgress{taskID: taskID}
	for index, item := range items {
		header := hotline.NewFileHeader(item.relPath, item.isDir)
		headerBytes, err := io.ReadAll(&header)
		if err != nil {
			return fmt.Errorf("encode header for %q: %w", item.relPath, err)
		}
		if err := writeFull(conn, headerBytes); err != nil {
			return fmt.Errorf("send header for %q failed: %w", item.relPath, err)
		}
		action, err := readFolderAction(conn)
		if err != nil {
			return fmt.Errorf("read server request for %q failed: %w", item.relPath, err)
		}

		switch {
		case action == folderActionNextFile:
			// Folder created, or the server already has this file.
		case item.isDir:
			return fmt.Errorf("unexpected folder action %d for folder %q", action, item.relPath)
		case action == folderActionSendFile || action == folderActionResumeFile:
			if err := m.sendFolderFile(conn, localRoot, item, action == folderActionResumeFile, progress); err != nil {
				return fmt.Errorf("upload %q: %w", item.relPath, err)
			}
			next, err := readFolderAction(conn)
			if err != nil {
				return fmt.Errorf("read server request after %q failed: %w", item.relPath, err)
			}
			if next != folderActionNextFile {
				return fmt.Errorf("unexpected folder action %d after %q", next, item.relPath)
			}
		default:
			return fmt.Errorf("unexpected folder action %d for %q", action, item.relPath)
		}

		progress.baseBytes += item.size
		progress.items = index + 1
		m.send(progress.message(0))
	}
	return nil
}

func (m *Model) sendFolderFile(conn io.ReadWriter, localRoot string, item folderUploadItem, resume bool, progress transferProgress) error {
	var dataOffset, resourceOffset int64
	if resume {
		var err error
		dataOffset, resourceOffset, err = readFolderResumeOffsets(conn)
		if err != nil {
			return fmt.Errorf("read resume data failed: %w", err)
		}
	}

	localPath := filepath.Join(localRoot, filepath.FromSlash(item.relPath))
	file, err := os.Open(localPath)
	if err != nil {
		return fmt.Errorf("open file failed: %w", err)
	}
	defer func() {
		_ = file.Close()
	}()
	fileInfo, err := file.Stat()
	if err != nil {
		return fmt.Errorf("stat file failed: %w", err)
	}
	if !fileInfo.Mode().IsRegular() {
		return errors.New("no longer a regular file")
	}

	upload, err := m.prepareFlattenedUpload(file, fileInfo, localPath, dataOffset, resourceOffset)
	if err != nil {
		return err
	}
	defer upload.Close()

	if err := writeFull(conn, binary.BigEndian.AppendUint32(nil, upload.totalSize)); err != nil {
		return fmt.Errorf("send file size failed: %w", err)
	}
	progress.baseBytes += dataOffset
	return m.sendFlattenedUpload(conn, upload, progress)
}
