package accesslog

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestParseValid(t *testing.T) {
	e, err := Parse("2026-12-27T12:00:00Z POST /api/orders 201 42ms")
	if err != nil {
		t.Fatal(err)
	}
	want := Entry{
		Time:    time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC),
		Method:  "POST",
		Path:    "/api/orders",
		Status:  201,
		Latency: 42 * time.Millisecond,
	}
	if e != want {
		t.Fatalf("got %+v, want %+v", e, want)
	}
}

func TestParseRejectsMalformed(t *testing.T) {
	cases := map[string]string{
		"too few fields": "2026-12-27T12:00:00Z GET /",
		"bad timestamp":  "yesterday GET / 200 1ms",
		"bad method":     "2026-12-27T12:00:00Z FETCH / 200 1ms",
		"relative path":  "2026-12-27T12:00:00Z GET api 200 1ms",
		"status range":   "2026-12-27T12:00:00Z GET / 700 1ms",
		"status nan":     "2026-12-27T12:00:00Z GET / ok 1ms",
		"no unit":        "2026-12-27T12:00:00Z GET / 200 15",
		"negative":       "2026-12-27T12:00:00Z GET / 200 -3ms",
		"empty":          "",
	}
	for name, line := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(line); !errors.Is(err, ErrMalformed) {
				t.Fatalf("Parse(%q) err = %v, want ErrMalformed", line, err)
			}
		})
	}
}

func TestFormatRoundTrips(t *testing.T) {
	g := NewGenerator(7, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	g.MalformedRate = 0
	for range 200 {
		line := g.Next()
		e, err := Parse(line)
		if err != nil {
			t.Fatalf("generated line %q failed to parse: %v", line, err)
		}
		if Format(e) != line {
			t.Fatalf("round trip mismatch: %q vs %q", Format(e), line)
		}
	}
}

func TestGeneratorIsDeterministic(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	a, b := NewGenerator(42, start), NewGenerator(42, start)
	for range 100 {
		if x, y := a.Next(), b.Next(); x != y {
			t.Fatalf("same seed diverged: %q vs %q", x, y)
		}
	}
}

func TestReportAggregates(t *testing.T) {
	r := NewReport()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 1; i <= 100; i++ {
		status := 200
		if i%10 == 0 {
			status = 500
		}
		path := "/a"
		if i%4 == 0 {
			path = "/b"
		}
		r.Add(Entry{Time: base.Add(time.Duration(i) * time.Second), Method: "GET", Path: path,
			Status: status, Latency: time.Duration(i) * time.Millisecond})
	}
	if r.Total != 100 || r.StatusClass["2xx"] != 90 || r.StatusClass["5xx"] != 10 {
		t.Fatalf("counts wrong: %+v", r.StatusClass)
	}
	if got := r.Percentile(50); got != 50*time.Millisecond {
		t.Fatalf("p50 = %v", got)
	}
	if got := r.Percentile(99); got != 99*time.Millisecond {
		t.Fatalf("p99 = %v", got)
	}
	if got := r.Percentile(100); got != 100*time.Millisecond {
		t.Fatalf("p100 = %v", got)
	}
	top := r.TopPaths(5)
	if len(top) != 2 || top[0] != (PathCount{"/a", 75}) || top[1] != (PathCount{"/b", 25}) {
		t.Fatalf("top = %v", top)
	}
	if !r.First.Equal(base.Add(time.Second)) || !r.Last.Equal(base.Add(100*time.Second)) {
		t.Fatalf("window = %v..%v", r.First, r.Last)
	}

	var sb strings.Builder
	if _, err := r.WriteTo(&sb); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"requests: 100", "2xx=90", "5xx=10", "p95=95ms", "/a"} {
		if !strings.Contains(sb.String(), want) {
			t.Errorf("report missing %q:\n%s", want, sb.String())
		}
	}
}

func TestEmptyReport(t *testing.T) {
	r := NewReport()
	if r.Percentile(95) != 0 || len(r.TopPaths(3)) != 0 {
		t.Fatal("empty report should have zero values")
	}
}
