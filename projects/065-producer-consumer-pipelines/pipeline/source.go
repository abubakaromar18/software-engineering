package pipeline

import "context"

// Generate starts a producer stage. gen is called once in its own goroutine
// and pushes values with emit, which blocks while the output channel is full
// (backpressure) and returns false once the pipeline is cancelled, at which
// point gen should return promptly. Only Buffer is meaningful for sources.
func Generate[T any](p *Pipeline, name string, gen func(ctx context.Context, emit func(T) bool) error, opts ...Option) <-chan T {
	cfg := newConfig(opts)
	st := p.register(name)
	out := make(chan T, cfg.buffer)

	p.Go(func(ctx context.Context) error {
		defer close(out)
		emit := func(v T) bool {
			if !send(ctx, out, v) {
				return false
			}
			st.out.Add(1)
			return true
		}
		if err := gen(ctx, emit); err != nil {
			return stageError(name, err)
		}
		return nil
	})
	return out
}

// FromSlice emits every element of items, in order.
func FromSlice[T any](p *Pipeline, name string, items []T, opts ...Option) <-chan T {
	return Generate(p, name, func(_ context.Context, emit func(T) bool) error {
		for _, v := range items {
			if !emit(v) {
				return nil
			}
		}
		return nil
	}, opts...)
}
