package kernel_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/JustinSornay/go_skeleton/internal/kernel"
)

type thingDeleted struct{ ID string }

func (thingDeleted) EventName() string { return "thing.deleted" }

type thingCreated struct{}

func (thingCreated) EventName() string { return "thing.created" }

func TestBusDispatchesInSubscriptionOrder(t *testing.T) {
	bus := kernel.NewBus()
	var calls []string
	kernel.Subscribe(bus, func(_ context.Context, e thingDeleted) error {
		calls = append(calls, "first "+e.ID)
		return nil
	})
	kernel.Subscribe(bus, func(_ context.Context, e thingDeleted) error {
		calls = append(calls, "second "+e.ID)
		return nil
	})
	kernel.Subscribe(bus, func(context.Context, thingCreated) error {
		calls = append(calls, "other event")
		return nil
	})

	if err := bus.Publish(context.Background(), thingDeleted{ID: "42"}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"first 42", "second 42"}; !slices.Equal(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

func TestBusStopsAtFirstError(t *testing.T) {
	bus := kernel.NewBus()
	boom := errors.New("boom")
	called := false
	kernel.Subscribe(bus, func(context.Context, thingDeleted) error { return boom })
	kernel.Subscribe(bus, func(context.Context, thingDeleted) error {
		called = true
		return nil
	})
	if err := bus.Publish(context.Background(), thingDeleted{}); !errors.Is(err, boom) {
		t.Fatalf("want boom, got %v", err)
	}
	if called {
		t.Fatal("a handler ran after a failing one")
	}
}

func TestBusWithoutSubscribers(t *testing.T) {
	if err := kernel.NewBus().Publish(context.Background(), thingCreated{}); err != nil {
		t.Fatal(err)
	}
}

// The handler runs in the publisher's context: that is how it joins the
// publisher's transaction.
func TestBusPassesThePublisherContext(t *testing.T) {
	type key struct{}
	bus := kernel.NewBus()
	var got any
	kernel.Subscribe(bus, func(ctx context.Context, _ thingCreated) error {
		got = ctx.Value(key{})
		return nil
	})
	_ = bus.Publish(context.WithValue(context.Background(), key{}, "tx"), thingCreated{})
	if got != "tx" {
		t.Fatalf("handler context value = %v", got)
	}
}
