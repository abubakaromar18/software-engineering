package ordering

// Integration events are part of the module's public contract, just like its
// methods. Subscribers import this package; ordering never imports them.

// OrderPlaced is published after an order is stored with its stock reserved.
type OrderPlaced struct{ Order Order }

func (OrderPlaced) EventName() string { return "ordering.order_placed" }

// OrderCancelled is published after an order is cancelled and its stock released.
type OrderCancelled struct{ Order Order }

func (OrderCancelled) EventName() string { return "ordering.order_cancelled" }
