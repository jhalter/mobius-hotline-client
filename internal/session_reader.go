package internal

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"

	"github.com/jhalter/mobius/hotline"
)

const (
	// transactionHeaderLen is the fixed part of a transaction before its
	// fields: flags, is-reply, type, ID, error code, total and data sizes.
	transactionHeaderLen = 20

	// maxTransactionSize caps the body a server may announce. It is far above
	// any real reply (a file list of tens of thousands of entries is a few
	// MiB) and keeps a hostile size field from forcing a huge allocation.
	maxTransactionSize = 16 << 20
)

// readSessionTransactions reads transactions from the client's connection and
// dispatches each one to the client's handlers until the connection fails.
//
// It replaces hotline.Client.HandleTransactions, which reads with a
// bufio.Scanner at its default 64 KiB token limit and so drops the
// connection on any larger transaction, such as a long file list or message
// board.
func readSessionTransactions(ctx context.Context, client *hotline.Client) error {
	reader := bufio.NewReader(client.Connection)
	for {
		raw, err := readTransaction(reader)
		if err != nil {
			return err
		}

		var t hotline.Transaction
		if _, err := t.Write(raw); err != nil {
			return fmt.Errorf("parse transaction: %w", err)
		}

		if err := client.HandleTransaction(ctx, &t); err != nil {
			client.Logger.Error("Error handling transaction", "err", err)
		}
	}
}

// readTransaction returns the bytes of the next whole transaction from r.
func readTransaction(r io.Reader) ([]byte, error) {
	header := make([]byte, transactionHeaderLen)
	if _, err := io.ReadFull(r, header); err != nil {
		return nil, err
	}

	bodySize := binary.BigEndian.Uint32(header[12:16])
	if bodySize < 2 {
		return nil, fmt.Errorf("transaction body of %d bytes is too small for its field count", bodySize)
	}
	if bodySize > maxTransactionSize {
		return nil, fmt.Errorf("transaction body of %d bytes exceeds the %d byte limit", bodySize, maxTransactionSize)
	}

	raw := make([]byte, transactionHeaderLen+int(bodySize))
	copy(raw, header)
	if _, err := io.ReadFull(r, raw[transactionHeaderLen:]); err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return nil, err
	}
	return raw, nil
}
