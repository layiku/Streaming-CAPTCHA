// Package audit implements an append-only admin action audit log.
package audit

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"
)

const ringSize = 1000

// Entry records one admin action.
type Entry struct {
	Timestamp time.Time      `json:"timestamp"`
	Actor     string         `json:"actor"`
	Action    string         `json:"action"`
	Target    string         `json:"target"`
	Result    string         `json:"result"`
	RemoteIP  string         `json:"remoteIP"`
	Details   map[string]any `json:"details,omitempty"`
}

// Log is an append-only in-memory + file audit log.
type Log struct {
	mu   sync.Mutex
	file *os.File
	ring [ringSize]Entry
	pos  int // next write slot
	size int // number of entries stored (capped at ringSize)
}

// New opens (or creates) the audit log at filePath.
func New(filePath string) (*Log, error) {
	f, err := os.OpenFile(filePath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("audit log open %s: %w", filePath, err)
	}
	return &Log{file: f}, nil
}

// Append writes an entry to the file and the in-memory ring.
// File write errors are reported to stderr but never returned to the caller.
func (l *Log) Append(e Entry) error {
	if e.Timestamp.IsZero() {
		e.Timestamp = time.Now().UTC()
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	// Write to file (JSON Lines).
	line, err := json.Marshal(e)
	if err == nil {
		line = append(line, '\n')
		if _, err2 := l.file.Write(line); err2 != nil {
			fmt.Fprintf(os.Stderr, "audit log write: %v\n", err2)
		}
	}

	// Store in ring buffer (newest overwrites oldest).
	l.ring[l.pos] = e
	l.pos = (l.pos + 1) % ringSize
	if l.size < ringSize {
		l.size++
	}
	return nil
}

// Recent returns up to n entries from the ring buffer, newest first.
func (l *Log) Recent(n int) []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()

	if n <= 0 || l.size == 0 {
		return nil
	}
	if n > l.size {
		n = l.size
	}
	out := make([]Entry, n)
	// Most recent entry is at (pos-1+ringSize) % ringSize.
	for i := 0; i < n; i++ {
		idx := (l.pos - 1 - i + ringSize*2) % ringSize
		out[i] = l.ring[idx]
	}
	return out
}

// Close flushes and closes the log file.
func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.file.Close()
}
