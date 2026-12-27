package pipeline

// Option configures a stage.
type Option func(*config)

type config struct {
	workers int // goroutines processing items concurrently (fan-out degree)
	buffer  int // capacity of the stage's output channel
}

// Workers sets how many goroutines process items concurrently. Values below
// 1 are treated as 1.
func Workers(n int) Option {
	return func(c *config) { c.workers = max(n, 1) }
}

// Buffer sets the capacity of the stage's output channel. A small bound is
// what produces backpressure: once it is full, the stage blocks until the
// downstream consumer catches up. Negative values are treated as 0
// (unbuffered).
func Buffer(n int) Option {
	return func(c *config) { c.buffer = max(n, 0) }
}

func newConfig(opts []Option) config {
	c := config{workers: 1, buffer: 0}
	for _, o := range opts {
		o(&c)
	}
	return c
}
