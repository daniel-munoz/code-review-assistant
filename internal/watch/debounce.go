package watch

import (
	"context"
	"slices"
	"time"
)

// Debounce collects changes until there was none for the delay, and then sends
// them as one batch, each path once. While the receiver is busy it keeps
// collecting, so a slow analysis gets one batch for all it missed. The batches
// end when ctx is done.
func Debounce(ctx context.Context, changes <-chan string, delay time.Duration) <-chan []string {
	return debounce(ctx, changes, delay, time.After)
}

func debounce(ctx context.Context, changes <-chan string, delay time.Duration, after func(time.Duration) <-chan time.Time) <-chan []string {
	batches := make(chan []string)
	go func() {
		defer close(batches)
		var pending []string
		var quiet <-chan time.Time // Ends the delay
		var ready chan<- []string  // batches once the delay is over, else nil
		for {
			select {
			case <-ctx.Done():
				return
			case path := <-changes:
				if !slices.Contains(pending, path) {
					pending = append(pending, path)
				}
				quiet, ready = after(delay), nil
			case <-quiet:
				quiet, ready = nil, batches
			case ready <- pending:
				pending, ready = nil, nil
			}
		}
	}()
	return batches
}
