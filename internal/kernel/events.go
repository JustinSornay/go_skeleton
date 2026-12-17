package kernel

import (
	"context"
	"fmt"
	"sync"
)

// Event is a fact a module publishes for the other modules ("project.deleted").
// Event types are declared in the publishing module's contract package, with
// a value receiver for EventName so the zero value names the event.
type Event interface {
	EventName() string
}

// Publisher publishes events; implemented by *Bus.
type Publisher interface {
	Publish(ctx context.Context, e Event) error
}

// Handler reacts to one event.
type Handler func(ctx context.Context, e Event) error

// Bus is a synchronous, in-process event bus. Publish runs the handlers in
// the caller's goroutine and context, in subscription order: a handler called
// inside db.WithinTx joins the publisher's transaction, so the change and the
// reactions of the other modules commit or roll back together. The first
// handler error stops the dispatch and is returned to the publisher.
//
// Handlers must therefore be quick and must not call external systems. Work
// that must survive a crash or run asynchronously needs an outbox table
// instead (see docs/architecture.md).
//
// The zero value is not usable: build it with NewBus. Subscribe everything
// while wiring (internal/app), before the first Publish.
type Bus struct {
	mu       sync.RWMutex
	handlers map[string][]Handler
}

var _ Publisher = (*Bus)(nil)

// NewBus returns a bus without subscribers.
func NewBus() *Bus { return &Bus{handlers: map[string][]Handler{}} }

// Subscribe registers h for the events named name.
func (b *Bus) Subscribe(name string, h Handler) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.handlers[name] = append(b.handlers[name], h)
}

// Publish implements Publisher. Without subscribers it does nothing.
func (b *Bus) Publish(ctx context.Context, e Event) error {
	b.mu.RLock()
	hs := b.handlers[e.EventName()]
	b.mu.RUnlock()
	for _, h := range hs {
		if err := h(ctx, e); err != nil {
			return fmt.Errorf("handling %s: %w", e.EventName(), err)
		}
	}
	return nil
}

// Subscribe registers a typed handler for the events of type E:
//
//	kernel.Subscribe(bus, func(ctx context.Context, e projectcontract.ProjectDeleted) error { … })
func Subscribe[E Event](b *Bus, h func(ctx context.Context, e E) error) {
	var zero E
	b.Subscribe(zero.EventName(), func(ctx context.Context, e Event) error {
		typed, ok := e.(E)
		if !ok {
			return fmt.Errorf("event %s: got %T, want %T", e.EventName(), e, zero)
		}
		return h(ctx, typed)
	})
}
