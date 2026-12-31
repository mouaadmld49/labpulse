package platform

import (
	"context"
	"errors"
	"time"
)

// ErrStopped is returned when the server is stopping.
var ErrStopped = errors.New("server stopping")

type batchItem[T any] struct {
	value T
	done  chan error
}

// Batcher groups writes that arrive at the same moment into one transaction.
// Submit returns only once the data is written, so an agent never deletes a
// measure that the server could still lose.
type Batcher[T any] struct {
	queue   chan batchItem[T]
	stopped chan struct{}
	flush   func(context.Context, []T) error
	delay   time.Duration
	max     int
}

// NewBatcher waits up to delay to group at most maxItems values. Run must be started.
func NewBatcher[T any](delay time.Duration, maxItems int, flush func(context.Context, []T) error) *Batcher[T] {
	return &Batcher[T]{
		queue: make(chan batchItem[T]), stopped: make(chan struct{}), flush: flush, delay: delay, max: maxItems,
	}
}

// Submit waits until v is written.
func (b *Batcher[T]) Submit(ctx context.Context, v T) error {
	item := batchItem[T]{v, make(chan error, 1)}
	select {
	case b.queue <- item:
	case <-ctx.Done():
		return ctx.Err()
	case <-b.stopped:
		return ErrStopped
	}
	select {
	case err := <-item.done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Run writes the groups until ctx ends. The group in progress is completed.
func (b *Batcher[T]) Run(ctx context.Context) {
	defer close(b.stopped)
	for {
		var items []batchItem[T]
		select {
		case <-ctx.Done():
			return
		case first := <-b.queue:
			items = append(items, first)
		}
		timer := time.NewTimer(b.delay)
	collect:
		for len(items) < b.max {
			select {
			case item := <-b.queue:
				items = append(items, item)
			case <-timer.C:
				break collect
			}
		}
		timer.Stop()
		b.write(context.WithoutCancel(ctx), items)
	}
}

func (b *Batcher[T]) write(ctx context.Context, items []batchItem[T]) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	values := make([]T, len(items))
	for i, item := range items {
		values[i] = item.value
	}
	err := b.flush(ctx, values)
	for _, item := range items {
		// One bad value must not make the others fail.
		if err != nil && len(items) > 1 {
			item.done <- b.flush(ctx, []T{item.value})
			continue
		}
		item.done <- err
	}
}
