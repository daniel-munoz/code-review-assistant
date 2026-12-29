package logging

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func openFile(t *testing.T, level, format string) (log *Logger, read func() string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cra.log")
	log, err := Open(Options{Level: level, Format: format, File: path})
	require.NoError(t, err)
	t.Cleanup(func() { _ = log.Close() })
	return log, func() string {
		text, err := os.ReadFile(path)
		require.NoError(t, err)
		return string(text)
	}
}

func TestNilLogger(t *testing.T) {
	var log *Logger
	var out bytes.Buffer
	log.Info("a", "b")
	log.With("run", "Go").Phase("parse")("files", 1)
	assert.False(t, log.Enabled(slog.LevelError))
	assert.False(t, log.OnStderr())
	assert.Same(t, &out, log.Copy(&out, "a"))
	assert.NoError(t, log.Close())
}

func TestLogger_Text(t *testing.T) {
	log, read := openFile(t, "trace", "text")
	log.With("run", "services/api (Go)").Trace("parse", "excluded", "path", "vendor", "duration", 1234567*time.Nanosecond)
	assert.Regexp(t, `^time=\S+ level=TRACE msg=excluded run="services/api \(Go\)" component=parse path=vendor duration=1.235ms\n$`, read())
}

func TestLogger_JSON(t *testing.T) {
	log, read := openFile(t, "debug", "json")
	log.Trace("parse", "excluded")
	log.Debug("parse", "parsed", "duration", 1234567*time.Nanosecond)
	assert.Regexp(t, `^\{"time":"[^"]+","level":"DEBUG","msg":"parsed","component":"parse","duration_ms":1.235\}\n$`, read())
}

func TestCopy(t *testing.T) {
	log, read := openFile(t, "warn", "text")
	var out bytes.Buffer
	for _, text := range []string{"Error: one\n", "Warning: two\n  - more\n\n", "Coverage skipped: three\n", "Note: four\n", "five\n"} {
		_, err := log.Copy(&out, "cra").Write([]byte(text))
		require.NoError(t, err)
	}
	assert.Equal(t, "Error: one\nWarning: two\n  - more\n\nCoverage skipped: three\nNote: four\nfive\n", out.String())
	text := read()
	assert.Contains(t, text, "level=ERROR msg=one ")
	assert.Contains(t, text, `level=WARN msg="two\n  - more" `)
	assert.Contains(t, text, `level=WARN msg="Coverage skipped: three" `)
	assert.NotContains(t, text, "four")
	assert.NotContains(t, text, "five")

	onStderr, err := Open(Options{Level: "warn", Format: "text"})
	require.NoError(t, err)
	assert.Same(t, &out, onStderr.Copy(&out, "cra"), "the message is on stderr already")
}

func TestCommand(t *testing.T) {
	log, read := openFile(t, "debug", "text")
	SetDefault(log)
	t.Cleanup(func() { SetDefault(nil) })
	cmd := exec.Command("git", "log", "--format=%h %s", "")
	cmd.Dir, cmd.Env = "/repo", []string{"TOKEN=t0ken"}
	Command("git", cmd)(errors.New("exit status 1"))
	assert.Regexp(t, `msg=ran component=git command="git log \\"--format=%h %s\\" \\"\\"" dir=/repo duration=\S+ error="exit status 1"\n$`, read())
}

func TestClose_ReportsAnIncompleteFile(t *testing.T) {
	log, _ := openFile(t, "info", "text")
	require.NoError(t, log.file.File.Close())
	log.Info("a", "lost")
	assert.ErrorIs(t, log.Close(), os.ErrClosed)
}
