package internal

import (
	"encoding/binary"
)

// uint32Value is a 4-byte protocol number, such as a file transfer reference
// number or a transaction ID, as the integer it is, for logging; the [4]byte
// would otherwise log as "[118 230 86 89]".
func uint32Value(b [4]byte) uint32 {
	return binary.BigEndian.Uint32(b[:])
}
