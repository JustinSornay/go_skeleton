// Package kerneltest is the test kit of the shared kernel: handwritten test
// doubles of the kernel ports (transactor, audit recorder, event publisher)
// for the unit tests of every module. They have no contract: they are plain
// doubles, not fakes of a storage.
package kerneltest

import (
	"context"
	"slices"
	"sync"

	"github.com/JustinSornay/go_skeleton/internal/kernel"
)

// Tx runs fn directly: in-memory fakes have no transactions.
type Tx struct{}

var _ kernel.Transactor = Tx{}

// WithinTx implements kernel.Transactor.
func (Tx) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error { return fn(ctx) }

// Publisher is a goroutine-safe kernel.Publisher that keeps the published
// events so tests can assert on them. The zero value is ready to use.
type Publisher struct {
	mu     sync.Mutex
	events []kernel.Event

	// Err, when set, is returned by Publish and nothing is kept (failure
	// injection, e.g. a subscriber of another module failing).
	Err error
}

var _ kernel.Publisher = (*Publisher)(nil)

// Publish implements kernel.Publisher.
func (p *Publisher) Publish(_ context.Context, e kernel.Event) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Err != nil {
		return p.Err
	}
	p.events = append(p.events, e)
	return nil
}

// Events returns a copy of the published events, oldest first.
func (p *Publisher) Events() []kernel.Event {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.events)
}
