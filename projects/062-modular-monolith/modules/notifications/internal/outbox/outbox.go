// Package outbox records every notification the module attempted, together
// with its delivery outcome, so failures are visible and can be retried.
package outbox

import (
	"sync"
	"time"
)

type Status string

const (
	StatusSent   Status = "sent"
	StatusFailed Status = "failed"
)

type Entry struct {
	Seq       int
	Recipient string
	Subject   string
	Body      string
	Status    Status
	Error     string
	At        time.Time
}

// Log is an append-only, concurrency-safe outbox.
type Log struct {
	mu      sync.RWMutex
	entries []Entry
}

func (l *Log) Append(e Entry) Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	e.Seq = len(l.entries) + 1
	l.entries = append(l.entries, e)
	return e
}

// Entries returns a snapshot, oldest first.
func (l *Log) Entries() []Entry {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return append([]Entry(nil), l.entries...)
}
