package internal

import (
	"sync"
	"testing"
)

func TestDebugBufferSupportsConcurrentWritesAndReads(t *testing.T) {
	var buffer DebugBuffer
	var wg sync.WaitGroup

	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				if _, err := buffer.Write([]byte("x")); err != nil {
					t.Errorf("Write() error = %v", err)
				}
				_ = buffer.String()
			}
		}()
	}
	wg.Wait()

	if got, want := len(buffer.String()), 20*25; got != want {
		t.Fatalf("buffer length = %d, want %d", got, want)
	}
}

func TestDebugBufferKeepsLogsValidUTF8(t *testing.T) {
	var db DebugBuffer
	n, err := db.Write([]byte("name=It\xd5s\n"))
	if err != nil || n != len("name=It\xd5s\n") {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if got := db.String(); got != "name=It’s\n" {
		t.Fatalf("buffer = %q", got)
	}
}
