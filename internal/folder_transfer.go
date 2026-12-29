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
	"github.com/jhalter/hotline"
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
	folderItemTypeFile   = uint16(0)
	folderItemTypeFolder = uint16(1)

	maxFolderItemCount        = math.MaxUint16
	maxFolderItemNameLength   = 255
	folderResumeHeaderSize    = 42
	folderResumeForkEntrySize = 16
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

func readFolderAction(r io.Reader) (hotline.FolderAction, error) {
	action := make([]byte, 2)
	if _, err := io.ReadFull(r, action); err != nil {
		return 0, err
	}
	return hotline.FolderAction(binary.BigEndian.Uint16(action)), nil
}

func writeFolderAction(w io.Writer, action hotline.FolderAction) error {
	return writeFull(w, action.Bytes())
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
		name, err := localFileName(rest[3 : 3+nameLength])
		if err != nil {
			return folderDownloadItem{}, err
		}
		item.segments = append(item.segments, name)
		rest = rest[3+nameLength:]
	}
	if len(rest) != 0 {
		return folderDownloadItem{}, fmt.Errorf("item header has %d trailing bytes", len(rest))
	}
	// Each name is a single one, so this can't fail. Check the result too, as
	// it decides where the server's data is written.
	if path := filepath.Join(item.segments...); !filepath.IsLocal(path) {
		return folderDownloadItem{}, fmt.Errorf("unsafe path %q", path)
	}
	return item, nil
}

func (m *Model) performFolderDownloadWithEffects(serverAddr, downloadDir, taskID, folderName string, refNum [4]byte, itemCount int, format downloadFormat, openOutput downloadOutputOpener, dialContext dialContextFunc) tea.Msg {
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
	header := hotline.TransferHeader{RefNum: refNum, Type: hotline.TransferTypeFolder}
	if err := format.sendHeader(conn, header, hotline.FolderActionNextFile.Bytes()...); err != nil {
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
	if err := m.receiveFolderItems(conn, rootPath, taskID, itemCount, format, openOutput); err != nil {
		m.logger.Error("Folder download failed", "err", err)
		return failedTaskStatus(taskID, rootPath, err)
	}

	m.logger.Info("Folder download completed", "path", rootPath)
	return taskStatusMsg{taskID: taskID, status: TaskCompleted, path: rootPath}
}

// receiveFolderItems downloads itemCount items into rootPath. Items that were
// fully received before a failure are kept.
func (m *Model) receiveFolderItems(conn io.ReadWriter, rootPath, taskID string, itemCount int, format downloadFormat, openOutput downloadOutputOpener) error {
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
			if err := writeFolderAction(conn, hotline.FolderActionSendFile); err != nil {
				return fmt.Errorf("request %q failed: %w", displayPath, err)
			}
			sizeBytes := make([]byte, 4)
			if _, err := io.ReadFull(conn, sizeBytes); err != nil {
				return fmt.Errorf("read size of %q failed: %w", displayPath, err)
			}
			// In large-file mode the item length is advisory (zero above
			// 4 GiB). Only the fork headers delimit the object.
			itemFormat := downloadFormat{large: format.large}
			if format.large {
				left := format.size - progress.baseBytes
				itemFormat.folderItem = true
				itemFormat.contentSize = &left
			} else {
				itemFormat.size = int64(binary.BigEndian.Uint32(sizeBytes))
			}
			written, err := m.receiveFlattenedFile(conn, localPath, itemFormat, openOutput, progress)
			if err != nil {
				return fmt.Errorf("download %q: %w", displayPath, err)
			}
			progress.baseBytes += written
		default:
			m.logger.Warn("Skipping folder item of unknown type", "path", displayPath, "type", item.itemType)
		}

		// Ask for the next item. The server may already have hung up after
		// sending the final one, so a failure there is not an error.
		if err := writeFolderAction(conn, hotline.FolderActionNextFile); err != nil && !last {
			return fmt.Errorf("request item after %q failed: %w", displayPath, err)
		}
		progress.items = index + 1
		m.send(progress.message(0))
	}
	if format.large && progress.baseBytes != format.size {
		return fmt.Errorf("folder contained %d bytes, expected %d", progress.baseBytes, format.size)
	}
	return nil
}

// scanUploadFolder lists the contents of root for a folder upload, parents
// before children, and returns the combined size of the files. Hidden entries
// (including AppleDouble sidecars, which travel as resource forks) and
// anything that is not a regular file or folder are left out.
func (m *Model) scanUploadFolder(root string, large bool, encoding textEncoding) ([]folderUploadItem, int64, error) {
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
			if !large && uint64(info.Size()) > maxFlattenedTransferSize {
				return fmt.Errorf("%q is too large to upload", relPath)
			}
			item.size = info.Size()
			if large {
				item.size, _, err = m.uploadSizes(path, info, encoding)
				if err != nil {
					return err
				}
			}
			if item.size > math.MaxInt64-totalSize {
				return errors.New("folder exceeds transfer limit")
			}
			totalSize += item.size
		}
		if !large && len(items) == maxFolderItemCount {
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

// resumeOffsets is how much of each of a file's forks a server already has,
// which is where an upload of the rest starts.
type resumeOffsets struct {
	data, resource int64
}

// readFolderResumeOffsets reads the resume data a server sends when it already
// holds part of a file, returning the offsets to continue each fork from.
func readFolderResumeOffsets(r io.Reader) (resumeOffsets, error) {
	sizeBytes := make([]byte, 2)
	if _, err := io.ReadFull(r, sizeBytes); err != nil {
		return resumeOffsets{}, err
	}
	resume := make([]byte, binary.BigEndian.Uint16(sizeBytes))
	if _, err := io.ReadFull(r, resume); err != nil {
		return resumeOffsets{}, err
	}
	return parseResumeData(resume)
}

// parseResumeData reads a server's resume data.
func parseResumeData(resume []byte) (resumeOffsets, error) {
	var offsets resumeOffsets
	if len(resume) < folderResumeHeaderSize || string(resume[0:4]) != "RFLT" {
		return offsets, errors.New("malformed resume data")
	}
	forkCount := int(binary.BigEndian.Uint16(resume[40:42]))
	entries := resume[folderResumeHeaderSize:]
	if len(entries) < forkCount*folderResumeForkEntrySize {
		return offsets, errors.New("truncated resume data")
	}
	for index := range forkCount {
		entry := entries[index*folderResumeForkEntrySize:]
		offset := int64(binary.BigEndian.Uint32(entry[4:8]))
		switch string(entry[0:4]) {
		case "DATA":
			offsets.data = offset
		case "MACR":
			offsets.resource = offset
		}
	}
	return offsets, nil
}

func (m *Model) performFolderUploadWithDial(serverAddr, taskID, localRoot string, items []folderUploadItem, refNum [4]byte, encoding textEncoding, dialContext dialContextFunc, large bool, total int64) tea.Msg {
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

	if large {
		err = writeFull(conn, hotline.LargeUploadHeader(refNum, uint64(total), false, nil))
	} else {
		err = sendTransferHeader(conn, hotline.TransferHeader{RefNum: refNum, Type: hotline.TransferTypeFolder})
	}
	if err != nil {
		m.logger.Error("Handshake failed", "err", err)
		return failedTaskStatus(taskID, localRoot, fmt.Errorf("handshake failed: %w", err))
	}

	if err := m.sendFolderItems(conn, localRoot, taskID, items, encoding, large); err != nil {
		m.logger.Error("Folder upload failed", "err", err)
		return failedTaskStatus(taskID, localRoot, err)
	}

	m.logger.Info("Folder upload completed", "path", localRoot, "items", len(items))
	return taskStatusMsg{taskID: taskID, status: TaskCompleted, path: localRoot}
}

func (m *Model) sendFolderItems(conn io.ReadWriter, localRoot, taskID string, items []folderUploadItem, encoding textEncoding, large bool) error {
	// The server opens by asking for the first item.
	action, err := readFolderAction(conn)
	if err != nil {
		return fmt.Errorf("read server request failed: %w", err)
	}
	if action != hotline.FolderActionNextFile {
		return fmt.Errorf("unexpected opening folder action %d", action)
	}

	progress := transferProgress{taskID: taskID}
	for index, item := range items {
		header := hotline.FolderItemHeader{IsFolder: item.isDir}
		for _, name := range strings.Split(item.relPath, "/") {
			header.Path = append(header.Path, string(encoding.encode(toServerName(name))))
		}
		headerBytes, err := header.MarshalBinary()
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
		case action == hotline.FolderActionNextFile:
			// Folder created, or the server already has this file.
		case item.isDir:
			return fmt.Errorf("unexpected folder action %d for folder %q", action, item.relPath)
		case action == hotline.FolderActionSendFile || action == hotline.FolderActionResumeFile:
			if err := m.sendFolderFile(conn, localRoot, item, action == hotline.FolderActionResumeFile, encoding, progress, large); err != nil {
				return fmt.Errorf("upload %q: %w", item.relPath, err)
			}
			next, err := readFolderAction(conn)
			if errors.Is(err, io.EOF) && index == len(items)-1 {
				// Hotline 1.9.1 closes the connection after the last file
				// instead of asking for another.
				next, err = hotline.FolderActionNextFile, nil
			}
			if err != nil {
				return fmt.Errorf("read server request after %q failed: %w", item.relPath, err)
			}
			if next != hotline.FolderActionNextFile {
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

func (m *Model) sendFolderFile(conn io.ReadWriter, localRoot string, item folderUploadItem, resume bool, encoding textEncoding, progress transferProgress, large bool) error {
	var offsets resumeOffsets
	if resume {
		var err error
		offsets, err = readFolderResumeOffsets(conn)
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

	upload, err := m.prepareFlattenedUpload(file, fileInfo, localPath, offsets, encoding, large)
	if err != nil {
		return err
	}
	defer upload.Close()

	var advisory uint32
	if upload.totalSize <= math.MaxUint32 {
		advisory = uint32(upload.totalSize)
	}
	if err := writeFull(conn, binary.BigEndian.AppendUint32(nil, advisory)); err != nil {
		return fmt.Errorf("send file size failed: %w", err)
	}
	progress.baseBytes += offsets.data
	if large {
		progress.baseBytes += offsets.resource
	}
	return m.sendFlattenedUpload(conn, upload, progress)
}
