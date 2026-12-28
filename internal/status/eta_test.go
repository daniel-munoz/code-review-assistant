package status

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// fakeTerminal is a TTYReporter with a clock the test moves and a buffer in
// place of stderr.
type fakeTerminal struct {
	*TTYReporter
	out   *bytes.Buffer
	clock time.Time
}

func newFakeTerminal(width int) *fakeTerminal {
	f := &fakeTerminal{TTYReporter: NewTTYReporter(), out: &bytes.Buffer{}, clock: time.Unix(1000, 0)}
	f.TTYReporter.out = f.out
	f.TTYReporter.width = func() int { return width }
	f.TTYReporter.now = func() time.Time { return f.clock }
	return f
}

// step moves the clock, reports progress and returns the line that is shown.
func (f *fakeTerminal) step(after time.Duration, prefix string, current, total int, detail string) string {
	f.clock = f.clock.Add(after)
	f.UpdateProgress(prefix, current, total, detail)
	written := f.out.String()
	return written[strings.LastIndex(written, "\r")+1:]
}

func TestTTYReporter_TimeRemaining(t *testing.T) {
	t.Run("shows and updates the estimate", func(t *testing.T) {
		term := newFakeTerminal(0)
		assert.Equal(t, "[PARSE] Files... (1/11) a.go", term.step(0, "[PARSE] Files", 1, 11, "a.go"))
		// 2s per item; items 2 to 11 may all still be running.
		assert.Equal(t, "[PARSE] Files... (2/11, about 20s left) b.go", term.step(2*time.Second, "[PARSE] Files", 2, 11, "b.go"))
		// 9s for 9 items is 1s per item, with 2 to go.
		assert.Equal(t, "[PARSE] Files... (10/11, about 2s left) j.go", term.step(7*time.Second, "[PARSE] Files", 10, 11, "j.go"))
	})

	t.Run("says nothing until a stage has run for a second", func(t *testing.T) {
		term := newFakeTerminal(0)
		term.step(0, "[PARSE] Files", 1, 100, "a.go")
		assert.NotContains(t, term.step(999*time.Millisecond, "[PARSE] Files", 50, 100, "b.go"), "left")
		assert.Contains(t, term.step(time.Millisecond, "[PARSE] Files", 51, 100, "c.go"), "left")
	})

	t.Run("starts over for each stage", func(t *testing.T) {
		term := newFakeTerminal(0)
		term.step(0, "[PARSE] Files", 1, 3, "a.go")
		term.step(time.Minute, "[PARSE] Files", 3, 3, "c.go")
		assert.Equal(t, "[COVERAGE] Tests... (1/3) pkg/a", term.step(time.Minute, "[COVERAGE] Tests", 1, 3, "pkg/a"))
		assert.Equal(t, "[COVERAGE] Tests... (2/3, about 6s left) pkg/b", term.step(3*time.Second, "[COVERAGE] Tests", 2, 3, "pkg/b"))
	})

	t.Run("starts over when the same stage runs again", func(t *testing.T) {
		term := newFakeTerminal(0)
		term.step(0, "[PARSE] Files", 1, 3, "a.go")
		term.step(time.Minute, "[PARSE] Files", 3, 3, "c.go")
		assert.NotContains(t, term.step(time.Minute, "[PARSE] Files", 1, 3, "a.go"), "left")
	})
}

func TestFormatRemaining(t *testing.T) {
	tests := map[time.Duration]string{
		0:                                       "under 1s",
		400 * time.Millisecond:                  "under 1s",
		1400 * time.Millisecond:                 "about 1s",
		59*time.Second + 600*time.Millisecond:   "about 1m0s",
		200 * time.Second:                       "about 3m20s",
		65*time.Minute + 10*time.Second:         "about 1h5m",
		59*time.Minute + 59900*time.Millisecond: "about 1h0m",
	}
	for d, want := range tests {
		assert.Equal(t, want, formatRemaining(d), d.String())
	}
}

func TestTTYReporter_NarrowTerminal(t *testing.T) {
	t.Run("cuts a line that would wrap", func(t *testing.T) {
		term := newFakeTerminal(20)
		assert.Equal(t, "[PARSE] Files... (1", term.step(0, "[PARSE] Files", 1, 3, "long_name.go"))
	})

	t.Run("cuts between characters, not bytes", func(t *testing.T) {
		term := newFakeTerminal(4)
		term.Update("ééééé")
		assert.Equal(t, "\rééé", term.out.String())
	})

	t.Run("keeps a line that fits", func(t *testing.T) {
		term := newFakeTerminal(6)
		term.Update("12345")
		assert.Equal(t, "\r12345", term.out.String())
	})
}
