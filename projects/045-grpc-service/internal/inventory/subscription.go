package inventory

// Subscription delivers change events to one watcher.
//
// Publishing never blocks the writer: each subscriber has a bounded buffer and
// a subscriber that lets it fill up is disconnected (its channel is closed and
// Lagged reports true). The alternative, blocking writers until the slowest
// watcher catches up, would let one stalled network client freeze every
// stock change in the warehouse.
type Subscription struct {
	id     uint64
	store  *Store
	filter map[string]bool // nil means every SKU
	ch     chan Event
	lagged bool // guarded by store.mu
	closed bool // guarded by store.mu
}

// Events is closed when the subscription ends.
func (sub *Subscription) Events() <-chan Event { return sub.ch }

// Lagged reports whether the subscription was dropped for falling behind.
// It is only meaningful after Events has been closed.
func (sub *Subscription) Lagged() bool {
	sub.store.mu.RLock()
	defer sub.store.mu.RUnlock()
	return sub.lagged
}

// Close ends the subscription. It is safe to call more than once.
func (sub *Subscription) Close() {
	sub.store.mu.Lock()
	defer sub.store.mu.Unlock()
	sub.closeLocked()
}

func (sub *Subscription) closeLocked() {
	if sub.closed {
		return
	}
	sub.closed = true
	close(sub.ch)
	delete(sub.store.subs, sub.id)
}

// Subscribe starts receiving events for the given SKUs (all SKUs when none are
// given). buffer is how many undelivered events may queue before the
// subscriber is considered lagging.
func (s *Store) Subscribe(buffer int, skus ...string) *Subscription {
	if buffer < 1 {
		buffer = 1
	}
	var filter map[string]bool
	if len(skus) > 0 {
		filter = make(map[string]bool, len(skus))
		for _, sku := range skus {
			filter[sku] = true
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	sub := &Subscription{id: s.nextID, store: s, filter: filter, ch: make(chan Event, buffer)}
	s.subs[sub.id] = sub
	return sub
}

// publishLocked fans an event out to subscribers. Caller holds s.mu for writing.
func (s *Store) publishLocked(ev Event) {
	for _, sub := range s.subs {
		if sub.filter != nil && !sub.filter[ev.SKU] {
			continue
		}
		select {
		case sub.ch <- ev:
		default:
			sub.lagged = true
			sub.closeLocked()
		}
	}
}
