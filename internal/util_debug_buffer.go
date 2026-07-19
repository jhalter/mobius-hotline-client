package internal

import (
	"strings"
	"sync"
)

// DebugBuffer wraps a buffer for logging
type DebugBuffer struct {
	mu      sync.RWMutex
	content strings.Builder
}

func (db *DebugBuffer) Write(p []byte) (int, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	return db.content.Write(p)
}

func (db *DebugBuffer) String() string {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return db.content.String()
}
