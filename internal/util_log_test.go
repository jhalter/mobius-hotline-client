package internal

import (
	"bytes"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"

	"github.com/jhalter/mobius/hotline"
)

func TestTransactionLoggerDropsRawTypeBytes(t *testing.T) {
	var out bytes.Buffer
	client := hotline.NewClient("tester", newTransactionLogger(slog.New(slog.NewTextHandler(&out, nil))))
	local, remote := net.Pipe()
	defer func() { _ = local.Close() }()
	go func() { _, _ = io.Copy(io.Discard, remote) }()
	client.Connection = local

	if err := client.Send(hotline.NewTransaction(hotline.TranGetFileNameList, [2]byte{})); err != nil {
		t.Fatal(err)
	}
	logged := out.String()
	if strings.Contains(logged, "type=") {
		t.Fatalf("log still has the raw type: %q", logged)
	}
	if !strings.Contains(logged, "IsReply=0") || !strings.Contains(logged, "sentBytes=") {
		t.Fatalf("log lost its other fields: %q", logged)
	}
}

func TestTransactionLoggerKeepsOtherTypeValues(t *testing.T) {
	var out bytes.Buffer
	logger := newTransactionLogger(slog.New(slog.NewTextHandler(&out, nil))).With("session", "a")
	logger.Info("Unhandled transaction", "type", "Get file list", "id", 200)
	if logged := out.String(); !strings.Contains(logged, `type="Get file list"`) || !strings.Contains(logged, "session=a") {
		t.Fatalf("log = %q", logged)
	}
}

func TestUint32ValueIsTheBigEndianInteger(t *testing.T) {
	if got := uint32Value([4]byte{118, 230, 86, 89}); got != 1994806873 {
		t.Fatalf("uint32Value = %d", got)
	}
}
