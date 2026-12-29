package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const watchPatience = 30 * time.Second

// syncBuffer is a buffer that a process can write while the test reads.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// watchProcess is a running "cra analyze . --watch".
type watchProcess struct {
	cmd            *exec.Cmd
	stdout, stderr syncBuffer
}

func startWatch(t *testing.T, dir string, args ...string) *watchProcess {
	t.Helper()
	p := &watchProcess{cmd: exec.Command(craBinary(t), append([]string{"analyze", ".", "--watch", "--debounce=100ms"}, args...)...)}
	p.cmd.Dir = dir
	p.cmd.Stdout, p.cmd.Stderr = &p.stdout, &p.stderr
	require.NoError(t, p.cmd.Start())
	t.Cleanup(func() { _ = p.cmd.Process.Kill() })
	p.waitForRuns(t, 1)
	return p
}

// waitForRuns waits until the process has finished n runs and waits for changes.
func (p *watchProcess) waitForRuns(t *testing.T, n int) {
	t.Helper()
	require.Eventually(t, func() bool {
		return bytes.Count([]byte(p.stderr.String()), []byte("Waiting for changes")) >= n
	}, watchPatience, 10*time.Millisecond, "stderr so far:\n%s", &p.stderr)
}

func (p *watchProcess) interrupt(t *testing.T) int {
	t.Helper()
	require.NoError(t, p.cmd.Process.Signal(os.Interrupt))
	done := make(chan struct{})
	go func() { _ = p.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(watchPatience):
		require.Fail(t, "still running after an interrupt")
	}
	return p.cmd.ProcessState.ExitCode()
}

func skipWithoutInterrupt(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a process can't be interrupted from a test on Windows")
	}
}

func TestWatchCLI_AnalyzesAgainAfterAChange(t *testing.T) {
	skipWithoutInterrupt(t)
	dir := fixtureRepo(t)
	report := filepath.Join(t.TempDir(), "report.json")
	p := startWatch(t, dir, "--format=json", "--output-file="+report, "--fail-on=warning")
	files := func() (total int, params int) {
		data, err := os.ReadFile(report)
		require.NoError(t, err)
		var doc struct {
			Result struct {
				TotalFiles int `json:"total_files"`
				Issues     []struct{ Type, File string }
			}
		}
		require.NoError(t, json.Unmarshal(data, &doc))
		for _, issue := range doc.Result.Issues {
			if issue.Type == "too_many_parameters" && issue.File == "added.go" {
				params++
			}
		}
		return doc.Result.TotalFiles, params
	}
	before, _ := files()

	require.NoError(t, os.WriteFile(filepath.Join(dir, "added.go"), []byte("package sample\n\nfunc many(a, b, c, d, e, f int) {}\n"), 0o644))
	p.waitForRuns(t, 2)
	after, params := files()
	assert.Equal(t, before+1, after)
	assert.Equal(t, 1, params)
	assert.Contains(t, p.stderr.String(), "Changed: added.go")
	assert.Contains(t, p.stderr.String(), "Analyzed 1 of ")

	require.NoError(t, os.Remove(filepath.Join(dir, "added.go")))
	p.waitForRuns(t, 3)
	after, _ = files()
	assert.Equal(t, before, after)

	assert.Equal(t, 0, p.interrupt(t), "stopping is not a failure, even with --fail-on")
	assert.Contains(t, p.stderr.String(), "Stopped watching.")
	assert.NotContains(t, p.stdout.String(), "\x1b[", "only a terminal is cleared")
}

func TestWatchCLI_LeavesOutCoverageAndHistory(t *testing.T) {
	skipWithoutInterrupt(t)
	dir := fixtureRepo(t)
	store := t.TempDir()
	config := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(config, []byte("analysis:\n  enable_coverage: true\nstorage:\n  enabled: true\n  path: "+store+"\n"), 0o644))
	report := filepath.Join(t.TempDir(), "report.json")

	p := startWatch(t, dir, "--config="+config, "--format=json", "--output-file="+report)
	p.interrupt(t)
	assert.Contains(t, p.stderr.String(), "watch runs are not saved or compared")
	entries, err := os.ReadDir(store)
	require.NoError(t, err)
	assert.Empty(t, entries)
	data, err := os.ReadFile(report)
	require.NoError(t, err)
	assert.NotContains(t, string(data), `"coverage": {`)

	p = startWatch(t, dir, "--enable-coverage", "--format=json", "--output-file="+report)
	p.interrupt(t)
	data, err = os.ReadFile(report)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"coverage": {`)
}

func TestWatchCLI_RejectsFlagsThatDoNotFit(t *testing.T) {
	dir := fixtureRepo(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--watch", "--staged"}, "--staged"},
		{[]string{"--watch", "--diff-file=x.patch"}, "--diff-file"},
		{[]string{"--watch", "--save-report"}, "--save-report"},
		{[]string{"--watch", "--compare"}, "--compare"},
		{[]string{"--watch", "--debounce=0s"}, "--debounce must be more than 0"},
		{[]string{"--debounce=1s"}, "--debounce needs --watch"},
		{[]string{"--no-clear"}, "--no-clear needs --watch"},
		{[]string{"--notify"}, "--notify needs --watch"},
		{[]string{"--watch", "--project=nowhere"}, "nowhere"}, // Fails in the first run
	} {
		res := runCRA(t, dir, tc.args...)
		assert.Equal(t, 3, res.exitCode, tc.args)
		assert.Contains(t, res.stderr, tc.want, tc.args)
	}
}

func TestWatch_IgnoreList(t *testing.T) {
	dir := ignoreRepo(t)
	p := startWatch(t, dir, "--quick")
	assert.Contains(t, p.stderr.String(), "2 issues.")
	write(t, dir, ".cra-ignore", ignoreF)
	p.waitForRuns(t, 2)
	assert.Contains(t, p.stderr.String(), "1 issue (no change)")
}
