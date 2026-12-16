package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSession(t *testing.T) {
	db := filepath.Join(t.TempDir(), "db")
	var big strings.Builder
	for i := range 2500 {
		fmt.Fprintf(&big, "n%04d\t%d\n", i, i)
	}
	steps := []struct {
		args       string
		stdin      string
		status     int
		out        string
		errContent string
	}{
		{args: "get DB a", status: exitError, errContent: "no database"},
		{args: "put DB a 1"},
		{args: "get DB a", out: "1\n"},
		{args: "get DB b", status: exitNotFound},
		{args: "load DB", stdin: "b\t2\nc\tx\ty\nd\t", out: "loaded 3 lines\n"},
		{args: "scan DB", out: "a\t1\nb\t2\nc\tx\ty\nd\t\n"},
		{args: "scan -from b -to d -keys DB", out: "b\nc\n"},
		{args: "scan -limit 1 DB", out: "a\t1\n"},
		{args: "scan -prefix b -from a DB", status: exitError, errContent: "cannot be combined"},
		{args: "del DB b"},
		{args: "get DB b", status: exitNotFound},
		{args: "load DB", stdin: "no tab\n", status: exitError, errContent: "line 1 has no tab"},
		{args: "load DB", stdin: big.String(), out: "loaded 2500 lines\n"},
		{args: "scan -prefix n249 -keys -limit 2 DB", out: "n2490\nn2491\n"},
		{args: "compact DB"},
		{args: "verify DB", out: "ok\n"},
		{args: "", status: exitError, errContent: "usage:"},
		{args: "frobnicate DB", status: exitError, errContent: "usage:"},
		{args: "put DB onlykey", status: exitError, errContent: "usage:"},
		{args: "get -x DB a", status: exitError, errContent: "usage:"},
	}
	for _, s := range steps {
		args := strings.Fields(strings.ReplaceAll(s.args, "DB", db))
		var stdout, stderr bytes.Buffer
		status := run(args, strings.NewReader(s.stdin), &stdout, &stderr)
		if status != s.status || stdout.String() != s.out || !strings.Contains(stderr.String(), s.errContent) {
			t.Errorf("%s: status %d, stdout %q, stderr %q", s.args, status, stdout.String(), stderr.String())
		}
	}

	var stdout bytes.Buffer
	if run([]string{"stats", db}, nil, &stdout, os.Stderr) != exitOK || !strings.Contains(stdout.String(), "2503") {
		t.Errorf("stats after compaction: %s", stdout.String())
	}
}
