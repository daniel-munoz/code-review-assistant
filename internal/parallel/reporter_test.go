package parallel

import (
	"fmt"
	"sync"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/status"
	"github.com/stretchr/testify/require"
)

// The count on screen must never go back: the time estimate takes a lower
// count for a new stage and starts over.
func TestProgressReporter_CountsInOrder(t *testing.T) {
	const items = 20000
	inner := status.NewTestReporter()
	progress := NewProgressReporter(inner, "[TEST]", items)

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range items / 8 {
				progress.RecordProgress("x")
			}
		}()
	}
	wg.Wait()

	messages := inner.GetMessages()
	require.Len(t, messages, items)
	for i, message := range messages {
		require.Equal(t, fmt.Sprintf("[TEST]... (%d/%d) x", i+1, items), message)
	}
}
