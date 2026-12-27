// Package pipeline provides small, composable building blocks for
// producer-consumer pipelines in Go: bounded channels between stages,
// fan-out/fan-in worker pools, order-preserving parallel maps, batching and
// merging, all tied to a single context so that one failure (or a caller's
// cancellation) stops every goroutine promptly and without leaks.
//
// A Pipeline owns the goroutines of every stage attached to it. Stages are
// plain generic functions that take an input channel and return an output
// channel, so they compose like ordinary function calls:
//
//	p := pipeline.New(ctx)
//	nums := pipeline.FromSlice(p, "source", []int{1, 2, 3})
//	sq := pipeline.Map(p, "square", nums, square, pipeline.Workers(4))
//	out, err := pipeline.Collect(p, sq)
//
// Every stage obeys the same three rules, which together make the whole graph
// cancellation-safe:
//
//  1. A stage closes its output channel when, and only when, it has finished
//     sending (input exhausted, error, or cancellation).
//  2. Every blocking send or receive also selects on ctx.Done().
//  3. A stage that fails returns an error; the Pipeline records the first one
//     and cancels the shared context, which unblocks everyone else.
package pipeline

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
)

// ErrSkip may be returned by a stage function to drop the current item
// without failing the pipeline. Dropped items are counted in StageStats.
var ErrSkip = errors.New("pipeline: skip item")

// PanicError is the error recorded when a stage function panics. The panic is
// contained so that a single bad item cannot crash the host process.
type PanicError struct {
	Value any
	Stack []byte
}

func (e *PanicError) Error() string { return fmt.Sprintf("pipeline: panic: %v", e.Value) }

// Pipeline is a group of cooperating stage goroutines sharing one context.
// The zero value is not usable; create one with New.
type Pipeline struct {
	ctx    context.Context
	cancel context.CancelCauseFunc
	wg     sync.WaitGroup

	mu     sync.Mutex
	stats  map[string]*stageStats
	stages []string // registration order, for stable Stats output
}

// New returns a Pipeline whose context is derived from parent. Cancelling
// parent stops the pipeline; Wait then reports the parent's cancellation.
func New(parent context.Context) *Pipeline {
	ctx, cancel := context.WithCancelCause(parent)
	return &Pipeline{ctx: ctx, cancel: cancel, stats: make(map[string]*stageStats)}
}

// Context returns the pipeline's context. It is cancelled on the first stage
// error, on parent cancellation, or once Wait returns.
func (p *Pipeline) Context() context.Context { return p.ctx }

// Go runs fn in a goroutine owned by the pipeline. A non-nil error (or a
// panic) cancels the pipeline's context with that error as the cause. Stage
// implementations use Go; callers may use it for custom stages too.
func (p *Pipeline) Go(fn func(ctx context.Context) error) {
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		defer func() {
			if r := recover(); r != nil {
				p.cancel(&PanicError{Value: r, Stack: debug.Stack()})
			}
		}()
		if err := fn(p.ctx); err != nil {
			p.cancel(err) // only the first cause is retained
		}
	}()
}

// Wait blocks until every goroutine started on the pipeline has returned,
// then releases the context. It returns the first stage error, the parent
// context's cancellation cause if the pipeline was cut short from outside, or
// nil if all stages ran to completion.
//
// Wait must be called exactly once, after the terminal stage has been
// attached, otherwise goroutines blocked on an unread output channel would
// never exit.
func (p *Pipeline) Wait() error {
	p.wg.Wait()
	err := context.Cause(p.ctx)
	p.cancel(nil)
	return err
}

// send delivers v on ch unless ctx is cancelled first. It reports whether the
// value was delivered. This is the single primitive that gives every stage
// both backpressure (blocking on a full bounded channel) and cancellability.
func send[T any](ctx context.Context, ch chan<- T, v T) bool {
	select {
	case ch <- v:
		return true
	case <-ctx.Done():
		return false
	}
}

// recv receives from ch unless ctx is cancelled first. ok is false when the
// channel is closed or the context is done.
func recv[T any](ctx context.Context, ch <-chan T) (v T, ok bool) {
	select {
	case v, ok = <-ch:
		return v, ok
	case <-ctx.Done():
		return v, false
	}
}

// stageError annotates err with the stage name, preserving errors.Is/As.
func stageError(name string, err error) error {
	return fmt.Errorf("stage %q: %w", name, err)
}
