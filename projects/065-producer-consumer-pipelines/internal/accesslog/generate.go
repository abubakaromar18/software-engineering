package accesslog

import (
	"math/rand/v2"
	"time"
)

// Generator produces deterministic synthetic log lines for demos and tests,
// so the project needs no external data. A fraction of lines is deliberately
// corrupted to exercise the parse stage's skip path.
type Generator struct {
	rng           *rand.Rand
	now           time.Time
	MalformedRate float64 // probability that a line is garbage
}

var (
	genPaths    = []string{"/", "/api/orders", "/api/orders/42", "/api/users", "/api/cart", "/healthz", "/static/app.js"}
	genMethods  = []string{"GET", "GET", "GET", "POST", "PUT", "DELETE"}
	genStatuses = []int{200, 200, 200, 200, 201, 204, 304, 400, 404, 500, 503}
)

// NewGenerator returns a Generator seeded with seed, starting at start.
func NewGenerator(seed uint64, start time.Time) *Generator {
	return &Generator{
		rng:           rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)),
		now:           start.UTC(),
		MalformedRate: 0.02,
	}
}

// Next returns the next log line.
func (g *Generator) Next() string {
	g.now = g.now.Add(time.Duration(g.rng.IntN(500)) * time.Millisecond)
	if g.rng.Float64() < g.MalformedRate {
		return "corrupted line ### " + g.now.Format(time.Kitchen)
	}
	// Long-tailed latency: mostly fast, occasionally very slow.
	latency := time.Duration(5+g.rng.ExpFloat64()*40) * time.Millisecond
	return Format(Entry{
		Time:    g.now,
		Method:  genMethods[g.rng.IntN(len(genMethods))],
		Path:    genPaths[g.rng.IntN(len(genPaths))],
		Status:  genStatuses[g.rng.IntN(len(genStatuses))],
		Latency: latency,
	})
}
