package pipeline

import (
	"fmt"
	"sync/atomic"
)

// StageStats is a point-in-time snapshot of a stage's counters.
type StageStats struct {
	Name    string
	In      int64 // items received from upstream
	Out     int64 // items (or batches) delivered downstream
	Dropped int64 // items discarded via ErrSkip or a filter predicate
}

type stageStats struct {
	in, out, dropped atomic.Int64
}

// register creates the counters for a new stage. Stage names identify stages
// in errors and stats, so a duplicate is a programming error.
func (p *Pipeline) register(name string) *stageStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, dup := p.stats[name]; dup {
		panic(fmt.Sprintf("pipeline: duplicate stage name %q", name))
	}
	s := &stageStats{}
	p.stats[name] = s
	p.stages = append(p.stages, name)
	return s
}

// Stats returns a snapshot of every stage's counters in registration order.
// It is safe to call while the pipeline is running.
func (p *Pipeline) Stats() []StageStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]StageStats, 0, len(p.stages))
	for _, name := range p.stages {
		s := p.stats[name]
		out = append(out, StageStats{
			Name:    name,
			In:      s.in.Load(),
			Out:     s.out.Load(),
			Dropped: s.dropped.Load(),
		})
	}
	return out
}
