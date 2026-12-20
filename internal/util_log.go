package internal

import (
	"context"
	"encoding/binary"
	"log/slog"
)

// uint32Value is a 4-byte protocol number, such as a file transfer reference
// number or a transaction ID, as the integer it is, for logging; the [4]byte
// would otherwise log as "[118 230 86 89]".
func uint32Value(b [4]byte) uint32 {
	return binary.BigEndian.Uint32(b[:])
}

// transactionLogHandler is the log handler given to hotline.Client. The
// client logs each transaction with its type code as raw bytes under
// "type", such as type="[0 200]", next to a message that already names the
// transaction; that attribute is dropped. A "type" that is not raw bytes,
// such as the name the client logs for an unhandled transaction, is kept.
type transactionLogHandler struct {
	slog.Handler
}

func newTransactionLogger(logger *slog.Logger) *slog.Logger {
	return slog.New(transactionLogHandler{logger.Handler()})
}

func (h transactionLogHandler) Handle(ctx context.Context, record slog.Record) error {
	kept := slog.NewRecord(record.Time, record.Level, record.Message, record.PC)
	record.Attrs(func(attr slog.Attr) bool {
		if !isRawTransactionType(attr) {
			kept.AddAttrs(attr)
		}
		return true
	})
	return h.Handler.Handle(ctx, kept)
}

func (h transactionLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return transactionLogHandler{h.Handler.WithAttrs(attrs)}
}

func (h transactionLogHandler) WithGroup(name string) slog.Handler {
	return transactionLogHandler{h.Handler.WithGroup(name)}
}

func isRawTransactionType(attr slog.Attr) bool {
	if attr.Key != "type" || attr.Value.Kind() != slog.KindAny {
		return false
	}
	_, isBytes := attr.Value.Any().([]byte)
	return isBytes
}
