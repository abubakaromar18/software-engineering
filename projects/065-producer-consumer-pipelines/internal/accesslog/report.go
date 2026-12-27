package accesslog

import (
	"cmp"
	"fmt"
	"io"
	"math"
	"slices"
	"time"
)

// Report accumulates statistics over entries. It is not safe for concurrent
// use: the pipeline funnels all entries through a single sink goroutine, which
// is cheaper and simpler than locking on every Add.
type Report struct {
	Total       int
	StatusClass map[string]int // "2xx", "4xx", ...
	PathCounts  map[string]int
	latencies   []time.Duration
	First, Last time.Time
}

// NewReport returns an empty Report.
func NewReport() *Report {
	return &Report{StatusClass: map[string]int{}, PathCounts: map[string]int{}}
}

// Add records one entry.
func (r *Report) Add(e Entry) {
	r.Total++
	r.StatusClass[fmt.Sprintf("%dxx", e.Status/100)]++
	r.PathCounts[e.Path]++
	r.latencies = append(r.latencies, e.Latency)
	if r.First.IsZero() || e.Time.Before(r.First) {
		r.First = e.Time
	}
	if e.Time.After(r.Last) {
		r.Last = e.Time
	}
}

// Percentile returns the q-th latency percentile (0 < q <= 100) using the
// nearest-rank method, or 0 if there are no entries. Exact percentiles need
// every sample in memory; see the README for the streaming alternative.
func (r *Report) Percentile(q float64) time.Duration {
	if len(r.latencies) == 0 {
		return 0
	}
	sorted := slices.Clone(r.latencies)
	slices.Sort(sorted)
	rank := int(math.Ceil(q/100*float64(len(sorted)))) - 1
	return sorted[min(max(rank, 0), len(sorted)-1)]
}

// PathCount is a path with its request count.
type PathCount struct {
	Path  string
	Count int
}

// TopPaths returns the n most requested paths, ties broken alphabetically so
// output is deterministic.
func (r *Report) TopPaths(n int) []PathCount {
	all := make([]PathCount, 0, len(r.PathCounts))
	for p, c := range r.PathCounts {
		all = append(all, PathCount{p, c})
	}
	slices.SortFunc(all, func(a, b PathCount) int {
		if c := cmp.Compare(b.Count, a.Count); c != 0 {
			return c
		}
		return cmp.Compare(a.Path, b.Path)
	})
	return all[:min(n, len(all))]
}

// WriteTo prints a human-readable summary.
func (r *Report) WriteTo(w io.Writer) (int64, error) {
	cw := &countingWriter{w: w}
	fmt.Fprintf(cw, "requests: %d\n", r.Total)
	if r.Total > 0 {
		fmt.Fprintf(cw, "window:   %s .. %s\n", r.First.Format(time.RFC3339), r.Last.Format(time.RFC3339))
	}
	classes := make([]string, 0, len(r.StatusClass))
	for c := range r.StatusClass {
		classes = append(classes, c)
	}
	slices.Sort(classes)
	fmt.Fprint(cw, "status:  ")
	for _, c := range classes {
		fmt.Fprintf(cw, " %s=%d", c, r.StatusClass[c])
	}
	fmt.Fprintln(cw)
	fmt.Fprintf(cw, "latency:  p50=%v p95=%v p99=%v\n", r.Percentile(50), r.Percentile(95), r.Percentile(99))
	fmt.Fprintln(cw, "top paths:")
	for _, pc := range r.TopPaths(5) {
		fmt.Fprintf(cw, "  %6d  %s\n", pc.Count, pc.Path)
	}
	return cw.n, cw.err
}

// countingWriter lets WriteTo satisfy io.WriterTo while using fmt helpers,
// remembering the first write error instead of checking after every line.
type countingWriter struct {
	w   io.Writer
	n   int64
	err error
}

func (c *countingWriter) Write(p []byte) (int, error) {
	if c.err != nil {
		return 0, c.err
	}
	n, err := c.w.Write(p)
	c.n += int64(n)
	c.err = err
	return n, err
}
