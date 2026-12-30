package logging

import (
	"context"
	"io"
	"log/slog"
	"strings"
)

// Copy returns a writer that writes to w and also records each message in the
// log, if that goes to a file. On stderr the message is there already. It is for
// the notes and warnings that CRA prints: one write is one message, and its
// first word gives the level.
func (l *Logger) Copy(w io.Writer, component string) io.Writer {
	if l == nil || l.file == nil {
		return w
	}
	return &copier{Writer: w, log: l, component: component}
}

type copier struct {
	io.Writer
	log       *Logger
	component string
}

func (c *copier) Write(p []byte) (int, error) {
	level, message := classify(strings.TrimSpace(string(p)))
	if message != "" && c.log.Enabled(level) {
		c.log.log.Log(context.Background(), level, message, "component", c.component)
	}
	return c.Writer.Write(p)
}

func classify(text string) (slog.Level, string) {
	for _, known := range []struct {
		prefix string
		level  slog.Level
	}{
		{"Error: ", slog.LevelError}, {"Warning: ", slog.LevelWarn}, {"Note: ", slog.LevelInfo},
	} {
		if message, ok := strings.CutPrefix(text, known.prefix); ok {
			return known.level, message
		}
	}
	if strings.HasPrefix(text, "Coverage skipped: ") {
		return slog.LevelWarn, text
	}
	return slog.LevelInfo, text
}
