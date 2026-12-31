package internal

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/jhalter/hotline"
)

func TestLargeUploadResumeOrRestart(t *testing.T) {
	m := newTestModel(t)
	path := filepath.Join(t.TempDir(), "test")
	if err := os.WriteFile(path, []byte("0123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	good, err := hotline.UploadDigest(bytes.NewReader([]byte("0123")), 4, 4)
	if err != nil {
		t.Fatal(err)
	}
	bad := good
	bad[9] ^= 1
	for _, d := range []*hotline.PartialDigest{&good, &bad, nil} {
		reply := uploadReplyMsg{large: true, resume: resumeOffsets{data: 4}, digest: d}
		conn := newScriptedTransferConn(nil)
		dial := func(context.Context, string, string) (net.Conn, error) { return conn, nil }
		status := m.performFileUploadWithDial("server:5500", "task", path, reply, sendMacRoman, dial).(taskStatusMsg)
		if status.err != nil {
			t.Fatal(status.err)
		}
		wire := conn.writes.Bytes()
		offset, flags, want := 16, uint32(9), "0123456789"
		if d == &good {
			offset, flags, want = 56, 13, "456789"
			if !bytes.Equal(wire[16:56], good[:]) {
				t.Fatal("wrong echo")
			}
		}
		if binary.BigEndian.Uint32(wire[12:]) != flags || int(binary.BigEndian.Uint32(wire[8:])) != len(wire)-offset {
			t.Fatalf("incorrect upload header %x", wire[:16])
		}
		var content bytes.Buffer
		if err := hotline.ReceiveLargeFile(bytes.NewReader(wire[offset:]), hotline.ForkWriters{Data: &content}, int64(len(wire)-offset)); err != nil {
			t.Fatal(err)
		}
		if content.String() != want {
			t.Fatalf("got %q, want %q", content.String(), want)
		}
	}
}

func TestLargeUploadSizes(t *testing.T) {
	m := newTestModel(t)
	root := t.TempDir()
	path := filepath.Join(root, "large")
	const n = 1<<32 + 12
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(n); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.scanUploadFolder(root, false, sendMacRoman); err == nil {
		t.Fatal("classic upload accepted an oversized file")
	}
	items, total, err := m.scanUploadFolder(root, true, sendMacRoman)
	if err != nil || len(items) != 1 || total != n {
		t.Fatalf("items %v total %d err %v", items, total, err)
	}
	msg := m.prepareUpload("test", path, nil, "", true, sendMacRoman)().(fileUploadPreparedMsg)
	if msg.err != nil || msg.fileSize != n || msg.wireSize <= n {
		t.Fatalf("upload sizes %+v", msg)
	}
	var b bytes.Buffer
	if err := writeUploadFork(&b, hotline.ForkTypeDATA, n); err != nil {
		t.Fatal(err)
	}
	var h hotline.ForkHeader
	if err := h.UnmarshalBinary(b.Bytes()); err != nil || h.LargeSize() != n {
		t.Fatal("incorrect fork header")
	}
}

func TestLargeUploadControlFields(t *testing.T) {
	m := newTestModel(t)
	session := activateTestSessionScreen(m, "upload", ScreenFiles)
	conn := newLoginConn(&recordingConn{})
	login, err := (hotline.Transaction{IsReply: true, ID: 1, Fields: []hotline.Field{hotline.LargeFiles.Field()}}).MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	conn.script = bytes.NewReader(append([]byte(hotline.ServerHandshake), login...))
	c, err := hotline.NewClient(t.Context(), conn, hotline.Config{Capabilities: hotline.LargeFiles})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	session.hlClient = c
	session.holdUntilAgreed = true
	const size = 1<<32 + 10
	m.handleFileUploadPreparedMsg(fileUploadPreparedMsg{sessionID: session.ID, fileName: "folder", isFolder: true, fileSize: size, items: make([]folderUploadItem, 70000)})
	m.handleFileUploadPreparedMsg(fileUploadPreparedMsg{sessionID: session.ID, fileName: "file", fileSize: size, wireSize: size + 140})
	if len(session.outbox) != 2 {
		t.Fatalf("expected two requests, got %d", len(session.outbox))
	}
	for i, want := range []uint64{size, size + 140} {
		tx := session.outbox[i].tran
		if binary.BigEndian.Uint64(tx.Field(hotline.FieldTransferSize64).Data) != want || binary.BigEndian.Uint32(tx.Field(hotline.FieldTransferSize).Data) != 0xffffffff {
			t.Fatal("incorrect size pair")
		}
		if i == 0 && (binary.BigEndian.Uint16(tx.Field(hotline.FieldFolderItemCount).Data) != 65535 || binary.BigEndian.Uint64(tx.Field(hotline.FieldFolderItemCount64).Data) != 70000) {
			t.Fatal("incorrect count pair")
		}
	}
	collector := &messageCollector{}
	m.messageSink = collector.send
	tx := hotline.NewTransaction(hotline.TranUploadFile, hotline.NewField(hotline.FieldRefNum, []byte{1, 2, 3, 4}), hotline.NewSizeField(hotline.FieldOffset64, size), hotline.NewField(hotline.FieldFileResumeData, testResumeData(0xffffffff)[2:]))
	if _, err := m.HandleUploadFile(t.Context(), c, &tx); err != nil {
		t.Fatal(err)
	}
	first := collector.all()[0].(SessionMsg).Msg.(uploadReplyMsg)
	if !first.large || first.resume.data != 0 {
		t.Fatal("missing digest must trigger a full upload")
	}
	tx.Fields = append(tx.Fields, hotline.NewField(hotline.FieldPartialDigest, make([]byte, 40)))
	if _, err := m.HandleUploadFile(t.Context(), c, &tx); err != nil {
		t.Fatal(err)
	}
	second := collector.all()[1].(SessionMsg).Msg.(uploadReplyMsg)
	if !second.large || second.resume.data != size || second.digest == nil {
		t.Fatal("lost 64-bit offset or digest")
	}
}

// A failed save may reset the connection even after every byte has been sent.
func TestUploadFailsOnLateReset(t *testing.T) {
	m := newTestModel(t)
	path := filepath.Join(t.TempDir(), "test")
	if err := os.WriteFile(path, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	addr, done := startTransferServer(t, func(conn net.Conn) error {
		if _, err := io.Copy(io.Discard, conn); err != nil {
			return err
		}
		return conn.(*net.TCPConn).SetLinger(0)
	})
	status := m.performFileUploadWithDial(addr, "task", path, uploadReplyMsg{large: true}, sendMacRoman, m.resolvedDialContext()).(taskStatusMsg)
	assertServerDone(t, done)
	if status.status != TaskFailed || status.err == nil {
		t.Fatalf("upload reset after final write: %+v", status)
	}
}
