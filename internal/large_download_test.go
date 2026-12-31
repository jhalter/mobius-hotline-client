package internal

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jhalter/hotline"
	"github.com/jhalter/hotline/hotlinetest"
)

func TestLargeDownloadNegotiationAndSizes(t *testing.T) {
	m := newTestModel(t)
	collector := &messageCollector{}
	m.messageSink = collector.send
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client, server := net.Pipe()
	defer func() { _ = server.Close() }()
	loggedIn := make(chan *hotline.Transaction, 1)
	go func() {
		tx, _ := hotlinetest.ServeLogin(server, hotline.LargeFiles.Field())
		loggedIn <- tx
	}()
	result := m.connectServer(ctx, testConnectRequest("example.test:5500", false), func(context.Context, string, string) (net.Conn, error) { return client, nil })
	if result.err != nil {
		t.Fatal(result.err)
	}
	defer result.session.Disconnect()
	c := result.session.hlClient
	if login := <-loggedIn; login == nil || !hotline.LoginCapabilities(login).Has(hotline.LargeFiles) || !largeFiles(c) {
		t.Fatal("missing offer or confirmation")
	}

	const n = 1<<32 + 123
	legacy := hotline.NewField(hotline.FieldTransferSize, []byte{255, 255, 255, 255})
	tx := hotline.NewTransaction(hotline.TranDownloadFile, legacy,
		hotline.NewField(hotline.FieldRefNum, []byte{1, 2, 3, 4}),
		hotline.NewSizeField(hotline.FieldTransferSize64, n+80),
		hotline.NewSizeField(hotline.FieldFileSize64, n))
	if _, err := m.HandleDownloadFile(ctx, c, &tx); err != nil {
		t.Fatal(err)
	}
	got := collector.all()[0].(SessionMsg).Msg.(downloadReplyMsg)
	if got.transferSize != n+80 || got.fileSize != n || !got.largeFiles {
		t.Fatalf("download reply: %+v", got)
	}
	if _, err := m.HandleDownloadFile(ctx, nil, &tx); err != nil {
		t.Fatal(err)
	}
	classic := collector.all()[1].(SessionMsg).Msg.(downloadReplyMsg)
	if classic.transferSize != math.MaxUint32 || classic.largeFiles {
		t.Fatalf("classic reply: %+v", classic)
	}
	tx.Fields = append(tx.Fields, hotline.NewSizeField(hotline.FieldFolderItemCount64, 70000))
	if _, err := m.HandleDownloadFolder(ctx, c, &tx); err != nil {
		t.Fatal(err)
	}
	folder := collector.all()[2].(SessionMsg).Msg.(folderDownloadReplyMsg)
	if folder.transferSize != n+80 || folder.itemCount != 70000 || !folder.largeFiles {
		t.Fatalf("folder reply: %+v", folder)
	}

	entry := func(name string) hotline.Field {
		b, err := (hotline.FileNameWithInfo{Name: []byte(name), Size: 9, Type: "TEXT"}).MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		return hotline.NewField(hotline.FieldFileNameWithInfo, b)
	}
	list := hotline.NewTransaction(hotline.TranGetFileNameList, entry("big"), hotline.NewSizeField(hotline.FieldFileSize64, n), entry("small"))
	if _, err := m.HandleGetFileNameList(ctx, c, &list); err != nil {
		t.Fatal(err)
	}
	files := collector.all()[3].(SessionMsg).Msg.(filesMsg)
	screen := NewFilesScreen(m)
	screen.setFiles(files.files, files.sizes)
	if items := screen.list.Items(); len(items) != 2 || items[0].(fileItem).size != n || items[1].(fileItem).size != 9 {
		t.Fatalf("file sizes: %+v", items)
	}

	for _, bad := range [][]byte{{1}, binary.BigEndian.AppendUint64(nil, math.MaxUint64)} {
		tx.Fields = append(tx.Fields, hotline.NewField(hotline.FieldTransferSize64, bad))
		if _, err := m.HandleDownloadFile(ctx, c, &tx); err == nil {
			t.Fatal("accepted an invalid companion")
		}
	}
}

func TestLargeDownloadForks(t *testing.T) {
	header := testForkHeader("DATA", 3)
	binary.BigEndian.PutUint32(header[4:], 1)
	large := downloadFormat{large: true, size: 1<<32 + 3 + 24 + 16 + 16}
	n, err := large.forkSize(header, "DATA")
	if err != nil || n != 1<<32+3 {
		t.Fatalf("large length %d, %v", n, err)
	}
	if n, err := (downloadFormat{}).forkSize(header, "DATA"); err != nil || n != 3 {
		t.Fatalf("legacy length %d, %v", n, err)
	}
	if _, err := large.checkForks(0, n-1, 2, true); err == nil {
		t.Fatal("accepted an incomplete object")
	}
	if _, err := large.checkForks(math.MaxInt64, 1, 2, true); err == nil {
		t.Fatal("accepted overflow")
	}

	// Only the low word's worth arrives. Never report a successful 3-byte file.
	var stream bytes.Buffer
	stream.Write(testFFOHeader(2))
	stream.Write(testForkHeader("INFO", 0))
	stream.Write(header)
	stream.WriteString("abc")
	path := filepath.Join(t.TempDir(), "truncated")
	m := newTestModel(t)
	if _, err := m.receiveFlattenedFile(&stream, path, large, openDownloadOutput, transferProgress{}); err == nil {
		t.Fatal("accepted truncated data")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("partial file left behind")
	}
}

func TestLargeFolderAdvisoryItemLengths(t *testing.T) {
	var data bytes.Buffer
	for i, name := range []string{"one", "two"} {
		data.Write(testItemHeader(0, name))
		data.Write(binary.BigEndian.AppendUint32(nil, uint32(i)))
		data.Write(validDownloadResponse(t, 2, []byte(name), nil))
	}
	m := newTestModel(t)
	root := t.TempDir()
	if err := m.receiveFolderItems(newScriptedTransferConn(data.Bytes()), root, "task", 2, downloadFormat{large: true, size: 6}, openDownloadOutput); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"one", "two"} {
		assertFileContent(t, filepath.Join(root, name), name)
	}
}

func TestLargeContentValidation(t *testing.T) {
	m := newTestModel(t)
	object := validDownloadResponse(t, 3, []byte("hello"), []byte("rsrc"))
	if _, err := m.receiveFlattenedFile(bytes.NewReader(object), filepath.Join(t.TempDir(), "x"), downloadFormat{large: true}, openDownloadOutput, transferProgress{}); err == nil {
		t.Fatal("accepted a zero transfer size")
	}
	var b bytes.Buffer
	b.Write(testItemHeader(0, "a"))
	b.Write(make([]byte, 4))
	b.Write(object)
	for _, size := range []int64{0, 1, 5, 9, 1<<32 + 9} {
		err := m.receiveFolderItems(newScriptedTransferConn(b.Bytes()), t.TempDir(), "task", 1, downloadFormat{large: true, size: size}, openDownloadOutput)
		if (err == nil) != (size == 9) {
			t.Fatalf("folder total %d: %v", size, err)
		}
	}
}
