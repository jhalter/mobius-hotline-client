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
