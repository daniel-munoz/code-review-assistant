package detectors

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTimings(t *testing.T) {
	var off *Timings
	assert.Len(t, off.Run("a", func() []*Issue { return []*Issue{{}} }), 1)
	assert.Empty(t, off.Take())

	timings := &Timings{}
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			timings.Run("b", func() []*Issue { return []*Issue{{}, {}} })
			timings.Run("a", func() []*Issue { return nil })
		}()
	}
	wg.Wait()
	taken := timings.Take()
	assert.Len(t, taken, 2)
	assert.Equal(t, "a", taken[0].Name)
	assert.Equal(t, 20, taken[1].Calls)
	assert.Equal(t, 40, taken[1].Issues)
	assert.Positive(t, taken[1].Duration)
	assert.Empty(t, timings.Take(), "it starts again for the next run")
}
