// Package logging writes the debug log: what CRA does, and how long it takes.
//
// It is off unless the user asks for it. A nil *Logger is a log that is off, so
// callers don't need to check. A log holds file paths, commands and settings,
// but no source code: people attach logs to public issues.
package logging

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"slices"
	"sync/atomic"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/problem"
)

// LevelTrace is below slog's own levels.
const LevelTrace = slog.LevelDebug - 4

// levels are the values of --log-level.
var levels = map[string]slog.Level{
	"error": slog.LevelError, "warn": slog.LevelWarn, "info": slog.LevelInfo, "debug": slog.LevelDebug, "trace": LevelTrace,
}

// Levels and Formats list what Options accepts, for shell completion.
var (
	Levels  = []string{"error", "warn", "info", "debug", "trace"}
	Formats = []string{"text", "json"}
)

// Options say what to log, and where to.
type Options struct {
	Level  string // One of Levels
	Format string // One of Formats
	File   string // The log goes to stderr if this is empty
}

func (o Options) validate() error {
	if _, ok := levels[o.Level]; !ok {
		return problem.UnknownValue("--log-level", o.Level, Levels)
	}
	if !slices.Contains(Formats, o.Format) {
		return problem.UnknownValue("--log-format", o.Format, Formats)
	}
	return nil
}

// Logger writes log lines. The lines of a phase or part of CRA have its name as
// their component.
type Logger struct {
	log  *slog.Logger
	file *logFile // nil if the log goes to stderr
}

// Open starts a log. It replaces the file of an earlier one.
func Open(opts Options) (*Logger, error) {
	if err := opts.validate(); err != nil {
		return nil, err
	}
	l := &Logger{}
	var out io.Writer = os.Stderr
	if opts.File != "" {
		file, err := os.Create(opts.File)
		if err != nil {
			return nil, problem.Unwritable(opts.File, "choose another path with --log-file, in a directory that exists", err)
		}
		l.file = &logFile{File: file}
		out = l.file
	}
	l.log = slog.New(newHandler(out, levels[opts.Level], opts.Format))
	return l, nil
}

func newHandler(out io.Writer, level slog.Level, format string) slog.Handler {
	opts := &slog.HandlerOptions{Level: level, ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
		switch {
		case attr.Key == slog.LevelKey && attr.Value.Any() == LevelTrace:
			return slog.String(slog.LevelKey, "TRACE") // Not DEBUG-4
		case attr.Value.Kind() == slog.KindDuration && format == "json":
			// As it is, it would be a number that doesn't say its unit
			return slog.Float64(attr.Key+"_ms", float64(attr.Value.Duration().Round(time.Microsecond))/float64(time.Millisecond))
		case attr.Value.Kind() == slog.KindDuration:
			return slog.String(attr.Key, attr.Value.Duration().Round(time.Microsecond).String())
		}
		return attr
	}}
	if format == "json" {
		return slog.NewJSONHandler(out, opts)
	}
	return slog.NewTextHandler(out, opts)
}

// logFile remembers the first failure to write, which slog doesn't report.
type logFile struct {
	*os.File
	failed atomic.Pointer[error]
}

func (f *logFile) Write(p []byte) (int, error) {
	n, err := f.File.Write(p)
	if err != nil {
		f.failed.CompareAndSwap(nil, &err)
	}
	return n, err
}

// Close ends the log. It returns an error if the file is incomplete.
func (l *Logger) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	err := l.file.Close()
	if failed := l.file.failed.Load(); failed != nil {
		err = errors.Join(*failed, err)
	}
	return err
}

// OnStderr reports whether the log goes to the terminal's error output, where it
// gets in the way of a status line.
func (l *Logger) OnStderr() bool { return l != nil && l.file == nil }

// With returns a log whose lines all have the attribute.
func (l *Logger) With(key, value string) *Logger {
	if l == nil {
		return nil
	}
	return &Logger{log: l.log.With(key, value), file: l.file}
}

// Enabled reports whether lines of the level are logged, to skip the work for
// lines that aren't.
func (l *Logger) Enabled(level slog.Level) bool {
	return l != nil && l.log.Enabled(context.Background(), level)
}

// Error logs why a run failed.
func (l *Logger) Error(component, message string, attrs ...any) {
	l.write(slog.LevelError, component, message, attrs)
}

// Info logs the course of a run. attrs are pairs of a name and a value, as in
// slog.
func (l *Logger) Info(component, message string, attrs ...any) {
	l.write(slog.LevelInfo, component, message, attrs)
}

// Debug logs a detail of a run, such as a file or a decision.
func (l *Logger) Debug(component, message string, attrs ...any) {
	l.write(slog.LevelDebug, component, message, attrs)
}

// Trace logs what there can be thousands of.
func (l *Logger) Trace(component, message string, attrs ...any) {
	l.write(LevelTrace, component, message, attrs)
}

func (l *Logger) write(level slog.Level, component, message string, attrs []any) {
	if l.Enabled(level) {
		l.log.Log(context.Background(), level, message, append([]any{"component", component}, attrs...)...)
	}
}

// Phase logs the start of a phase. The function that it returns logs the end,
// with the duration.
func (l *Logger) Phase(name string) (end func(attrs ...any)) {
	if !l.Enabled(slog.LevelInfo) {
		return func(...any) {}
	}
	l.Info(name, "start")
	start := time.Now()
	return func(attrs ...any) {
		l.Info(name, "end", append([]any{"duration", time.Since(start)}, attrs...)...)
	}
}

// active is the log of this process.
var active atomic.Pointer[Logger]

// Default returns the log that the user asked for, or nil.
func Default() *Logger { return active.Load() }

// SetDefault makes l what Default returns.
func SetDefault(l *Logger) { active.Store(l) }
