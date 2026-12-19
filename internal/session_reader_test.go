package internal

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"net"
	"testing"

	"github.com/jhalter/mobius/hotline"
)

func TestReadSessionTransactionsHandlesTransactionsOver64KiB(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()

	client := hotline.NewClient("tester", slog.New(slog.NewTextHandler(io.Discard, nil)))
	client.Connection = clientConn

	var received []hotline.Transaction
	client.HandleFunc(hotline.TranChatMsg, func(_ context.Context, _ *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
		received = append(received, *t)
		return nil, nil
	})

	// Two near-maximum fields put the transaction well past the 64 KiB token
	// limit of hotline.Client.HandleTransactions.
	first := bytes.Repeat([]byte("a"), 50_000)
	second := bytes.Repeat([]byte("b"), 50_000)
	go func() {
		defer serverConn.Close()
		for _, data := range [][]byte{first, []byte("short")} {
			tran := hotline.NewTransaction(hotline.TranChatMsg, [2]byte{},
				hotline.NewField(hotline.FieldData, data),
				hotline.NewField(hotline.FieldUserName, second),
			)
			if _, err := io.Copy(serverConn, &tran); err != nil {
				return
			}
		}
	}()

	err := readSessionTransactions(context.Background(), client)
	if !errors.Is(err, io.EOF) {
		t.Fatalf("readSessionTransactions error = %v, want io.EOF after the server closes", err)
	}
	if len(received) != 2 {
		t.Fatalf("handled %d transactions, want 2", len(received))
	}
	if got := received[0].GetField(hotline.FieldData).Data; !bytes.Equal(got, first) {
		t.Fatalf("first transaction data has %d bytes, want %d", len(got), len(first))
	}
	if got := string(received[1].GetField(hotline.FieldData).Data); got != "short" {
		t.Fatalf("second transaction data = %q, want %q", got, "short")
	}
}

func TestReadTransactionRejectsBadSizes(t *testing.T) {
	header := func(bodySize uint32) []byte {
		h := make([]byte, transactionHeaderLen)
		binary.BigEndian.PutUint32(h[12:16], bodySize)
		return h
	}

	tests := []struct {
		name    string
		input   []byte
		wantErr error
	}{
		{name: "empty stream", input: nil, wantErr: io.EOF},
		{name: "partial header", input: header(2)[:10], wantErr: io.ErrUnexpectedEOF},
		{name: "truncated body", input: append(header(10), 0, 1, 2), wantErr: io.ErrUnexpectedEOF},
		{name: "body missing field count", input: header(1)},
		{name: "body over limit", input: header(maxTransactionSize + 1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw, err := readTransaction(bytes.NewReader(tt.input))
			if err == nil {
				t.Fatalf("readTransaction returned %d bytes, want an error", len(raw))
			}
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Fatalf("readTransaction error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}
