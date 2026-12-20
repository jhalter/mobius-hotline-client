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

// Write appends log output. Logged values can hold raw server text, so
// bytes that are not valid UTF-8 are decoded as Mac Roman (see
// decodeHotlineText) rather than reaching the logs screen. Escape sequences
// are kept: the logger writes its own colors, and it escapes control
// characters in logged values itself.
func (db *DebugBuffer) Write(p []byte) (int, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if _, err := db.content.WriteString(decodeHotlineText(p)); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (db *DebugBuffer) String() string {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return db.content.String()
}
