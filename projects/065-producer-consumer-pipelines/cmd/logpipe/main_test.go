package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunWithSampleFile(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := run([]string{"-input", "../../testdata/sample.log", "-workers", "2"}, &out, &errOut); err != nil {
		t.Fatalf("run: %v\nstderr: %s", err, errOut.String())
	}
	for _, want := range []string{"requests: 8", "5xx=1", "parse", "exclude"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, out.String())
		}
	}
}

func TestRunStrictFails(t *testing.T) {
	var out, errOut bytes.Buffer
	err := run([]string{"-input", "../../testdata/sample.log", "-strict"}, &out, &errOut)
	if err == nil || !strings.Contains(err.Error(), "malformed") {
		t.Fatalf("err = %v, want malformed-line error", err)
	}
}

func TestRunRejectsBadFlags(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := run([]string{"-workers", "0"}, &out, &errOut); err == nil {
		t.Fatal("expected invalid config error")
	}
	if err := run([]string{"-input", "does-not-exist.log"}, &out, &errOut); err == nil {
		t.Fatal("expected missing file error")
	}
}
