// Package accesslog parses and aggregates a simple HTTP access-log format:
//
//	<RFC3339 timestamp> <METHOD> <path> <status> <latency>ms
//
// for example:
//
//	2026-12-27T12:00:00Z GET /api/orders 200 42ms
//
// It is pure domain logic with no concurrency, which keeps it trivially
// testable; the pipeline package supplies the concurrency around it.
package accesslog

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Entry is one parsed request.
type Entry struct {
	Time    time.Time
	Method  string
	Path    string
	Status  int
	Latency time.Duration
}

// ErrMalformed is wrapped by every parse failure.
var ErrMalformed = errors.New("malformed log line")

var validMethods = map[string]bool{
	"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true, "HEAD": true, "OPTIONS": true,
}

// Parse converts one log line into an Entry.
func Parse(line string) (Entry, error) {
	fields := strings.Fields(line)
	if len(fields) != 5 {
		return Entry{}, fmt.Errorf("%w: want 5 fields, got %d", ErrMalformed, len(fields))
	}
	ts, err := time.Parse(time.RFC3339, fields[0])
	if err != nil {
		return Entry{}, fmt.Errorf("%w: timestamp: %v", ErrMalformed, err)
	}
	method := fields[1]
	if !validMethods[method] {
		return Entry{}, fmt.Errorf("%w: unknown method %q", ErrMalformed, method)
	}
	path := fields[2]
	if !strings.HasPrefix(path, "/") {
		return Entry{}, fmt.Errorf("%w: path %q must start with /", ErrMalformed, path)
	}
	status, err := strconv.Atoi(fields[3])
	if err != nil || status < 100 || status > 599 {
		return Entry{}, fmt.Errorf("%w: status %q", ErrMalformed, fields[3])
	}
	ms, ok := strings.CutSuffix(fields[4], "ms")
	if !ok {
		return Entry{}, fmt.Errorf("%w: latency %q must end in ms", ErrMalformed, fields[4])
	}
	latency, err := strconv.Atoi(ms)
	if err != nil || latency < 0 {
		return Entry{}, fmt.Errorf("%w: latency %q", ErrMalformed, fields[4])
	}
	return Entry{
		Time:    ts,
		Method:  method,
		Path:    path,
		Status:  status,
		Latency: time.Duration(latency) * time.Millisecond,
	}, nil
}

// Format renders an Entry in the log format accepted by Parse.
func Format(e Entry) string {
	return fmt.Sprintf("%s %s %s %d %dms",
		e.Time.UTC().Format(time.RFC3339), e.Method, e.Path, e.Status, e.Latency.Milliseconds())
}
