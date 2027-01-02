package main

import (
	"strings"
	"testing"
)

func TestScenariosRunToConvergence(t *testing.T) {
	for _, args := range [][]string{
		{"-scenario=partition"},
		{"-scenario=chaos", "-ticks=600", "-seed=3"},
		{"-scenario=partition", "-nodes=3", "-v"},
	} {
		var out strings.Builder
		if err := run(args, &out); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out.String())
		}
		if !strings.Contains(out.String(), "all replicas identical") {
			t.Errorf("%v: missing success line:\n%s", args, out.String())
		}
	}
}

func TestRejectsUnknownScenario(t *testing.T) {
	var out strings.Builder
	if err := run([]string{"-scenario=nope"}, &out); err == nil {
		t.Fatal("expected an error")
	}
}
