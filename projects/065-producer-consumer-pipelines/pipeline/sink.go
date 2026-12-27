package pipeline

import "context"

// ForEach attaches a terminal stage that calls fn for every item in a single
// goroutine, so fn may mutate state without locking. Errors from fn fail the
// pipeline. Call Wait afterwards to learn the outcome.
func ForEach[T any](p *Pipeline, name string, in <-chan T, fn func(ctx context.Context, v T) error) {
	st := p.register(name)
	p.Go(func(ctx context.Context) error {
		for {
			v, ok := recv(ctx, in)
			if !ok {
				return nil
			}
			st.in.Add(1)
			if err := fn(ctx, v); err != nil {
				return stageError(name, err)
			}
			st.out.Add(1)
		}
	})
}

// Collect drains in on the calling goroutine, waits for the pipeline and
// returns everything received together with Wait's error. On error the
// partial results gathered so far are returned as well.
func Collect[T any](p *Pipeline, in <-chan T) ([]T, error) {
	var out []T
	for {
		v, ok := recv(p.ctx, in)
		if !ok {
			break
		}
		out = append(out, v)
	}
	return out, p.Wait()
}
