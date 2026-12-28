package status

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/term"
)

// TTYReporter implements Reporter for terminal output.
// Writes live status updates to stderr using single-line overwrites.
type TTYReporter struct {
	lastMessageLen int // Track length of last message for clearing
	out            io.Writer
	width          func() int       // Terminal columns, or 0 if unknown
	now            func() time.Time // Clock for the time estimate
	stage          stage
}

// NewTTYReporter creates a new TTYReporter.
func NewTTYReporter() *TTYReporter {
	return &TTYReporter{out: os.Stderr, width: stderrWidth, now: time.Now}
}

// Start initializes the reporter (no-op for TTY).
func (t *TTYReporter) Start() {}

// Update writes a simple status message to stderr.
// Uses \r to overwrite the current line.
func (t *TTYReporter) Update(message string) {
	t.write(message)
}

// UpdateProgress writes a status message with progress counter.
// Format: "{prefix}... ({current}/{total}) {detail}", with the time remaining
// after the total once there is enough to estimate it from.
func (t *TTYReporter) UpdateProgress(prefix string, current, total int, detail string) {
	counter := fmt.Sprintf("%d/%d", current, total)
	if left, ok := t.stage.remaining(t.now(), prefix, current, total); ok {
		counter += fmt.Sprintf(", %s left", formatRemaining(left))
	}
	message := fmt.Sprintf("%s... (%s) %s", prefix, counter, detail)
	t.write(message)
}

// write outputs a message to stderr with proper clearing of previous content.
// A message wider than the terminal is cut, because \r can't clear a line that
// has wrapped.
func (t *TTYReporter) write(message string) {
	runes := []rune(message)
	if width := t.width(); width > 0 && len(runes) >= width {
		runes = runes[:width-1]
	}

	// Clear previous message by writing spaces
	if t.lastMessageLen > 0 {
		clearLine := "\r" + strings.Repeat(" ", t.lastMessageLen) + "\r"
		fmt.Fprint(t.out, clearLine)
	}

	// Write new message
	fmt.Fprintf(t.out, "\r%s", string(runes))

	// Track length for next clear
	t.lastMessageLen = len(runes)
}

// Clear removes the current status line from stderr.
func (t *TTYReporter) Clear() {
	if t.lastMessageLen > 0 {
		// Write spaces to clear, then carriage return
		clearLine := "\r" + strings.Repeat(" ", t.lastMessageLen) + "\r"
		fmt.Fprint(t.out, clearLine)
		t.lastMessageLen = 0
	}
}

// Stop performs cleanup (clears the line and prints newline).
func (t *TTYReporter) Stop() {
	t.Clear()
}

// stderrWidth returns the number of columns of the terminal on stderr, or 0 if
// stderr isn't a terminal.
func stderrWidth() int {
	width, _, err := term.GetSize(int(os.Stderr.Fd()))
	if err != nil {
		return 0
	}
	return width
}
