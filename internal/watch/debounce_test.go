package watch

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testDelay = 500 * time.Millisecond
	patience  = 5 * time.Second // For what must happen
	moment    = 50 * time.Millisecond
)

// fakeTimers stands in for time.After: the test decides when a delay is over.
type fakeTimers struct{ started chan chan time.Time }

func (f *fakeTimers) after(delay time.Duration) <-chan time.Time {
	if delay != testDelay {
		panic("wrong delay: " + delay.String())
	}
	timer := make(chan time.Time, 1)
	f.started <- timer
	return timer
}

// next returns the timer that the latest change started.
func (f *fakeTimers) next(t *testing.T) chan time.Time {
	t.Helper()
	select {
	case timer := <-f.started:
		return timer
	case <-time.After(patience):
		require.Fail(t, "no timer was started")
		return nil
	}
}

func startDebounce(t *testing.T) (chan<- string, <-chan []string, *fakeTimers) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	timers := &fakeTimers{started: make(chan chan time.Time, 10)}
	changes := make(chan string)
	return changes, debounce(ctx, changes, testDelay, timers.after), timers
}

func receive(t *testing.T, batches <-chan []string) []string {
	t.Helper()
	select {
	case batch := <-batches:
		return batch
	case <-time.After(patience):
		require.Fail(t, "no batch")
		return nil
	}
}

func assertQuiet(t *testing.T, batches <-chan []string) {
	t.Helper()
	select {
	case batch := <-batches:
		assert.Fail(t, "unexpected batch", "%v", batch)
	case <-time.After(moment):
	}
}

func TestDebounce_WaitsForTheDelay(t *testing.T) {
	changes, batches, timers := startDebounce(t)
	changes <- "a.go"
	timer := timers.next(t)
	assertQuiet(t, batches)

	timer <- time.Now()
	assert.Equal(t, []string{"a.go"}, receive(t, batches))
	assertQuiet(t, batches)
}

func TestDebounce_EachChangeStartsTheDelayAgain(t *testing.T) {
	changes, batches, timers := startDebounce(t)
	changes <- "a.go"
	first := timers.next(t)
	changes <- "b.go"
	second := timers.next(t)
	changes <- "a.go"
	last := timers.next(t)

	first <- time.Now()
	second <- time.Now()
	assertQuiet(t, batches)

	last <- time.Now()
	assert.Equal(t, []string{"a.go", "b.go"}, receive(t, batches), "one batch, each file once")
}

func TestDebounce_CollectsWhileTheReceiverIsBusy(t *testing.T) {
	changes, batches, timers := startDebounce(t)
	changes <- "a.go"
	timers.next(t) <- time.Now()
	time.Sleep(moment) // The batch is ready, but an analysis is still running
	changes <- "b.go"
	timer := timers.next(t)
	assertQuiet(t, batches)

	timer <- time.Now()
	assert.Equal(t, []string{"a.go", "b.go"}, receive(t, batches))
}

func TestDebounce_StartsOverAfterABatch(t *testing.T) {
	changes, batches, timers := startDebounce(t)
	for _, name := range []string{"a.go", "b.go"} {
		changes <- name
		timers.next(t) <- time.Now()
		assert.Equal(t, []string{name}, receive(t, batches))
	}
}

func TestDebounce_StopsWithTheContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	batches := Debounce(ctx, make(chan string), testDelay)
	cancel()
	select {
	case _, open := <-batches:
		assert.False(t, open)
	case <-time.After(patience):
		assert.Fail(t, "still running")
	}
}
