package internal

import (
	"testing"
)

func TestUint32ValueIsTheBigEndianInteger(t *testing.T) {
	if got := uint32Value([4]byte{118, 230, 86, 89}); got != 1994806873 {
		t.Fatalf("uint32Value = %d", got)
	}
}
