//go:build linux

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

// screen runs a command in a terminal of its own.
type screen struct {
	t      *testing.T
	master *os.File
	cmd    *exec.Cmd
	done   chan error

	mu   sync.Mutex
	text bytes.Buffer
	seen int
}

func startInTerminal(t *testing.T, dir string, env []string, name string, args ...string) *screen {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pseudo-terminals: %v", err)
	}
	t.Cleanup(func() { master.Close() })
	require.NoError(t, unix.IoctlSetPointerInt(int(master.Fd()), unix.TIOCSPTLCK, 0))
	number, err := unix.IoctlGetInt(int(master.Fd()), unix.TIOCGPTN)
	require.NoError(t, err)
	tty, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|unix.O_NOCTTY, 0)
	require.NoError(t, err)
	defer tty.Close()
	require.NoError(t, unix.IoctlSetWinsize(int(tty.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 40, Col: 100}))

	s := &screen{t: t, master: master, cmd: exec.Command(name, args...), done: make(chan error, 1)}
	s.cmd.Dir = dir
	s.cmd.Env = append(os.Environ(), append([]string{"TERM=xterm", "NO_COLOR="}, env...)...)
	s.cmd.Stdin, s.cmd.Stdout, s.cmd.Stderr = tty, tty, tty
	s.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	require.NoError(t, s.cmd.Start())
	t.Cleanup(func() { s.cmd.Process.Kill() })
	go func() { s.done <- s.cmd.Wait() }()
	go func() {
		buffer := make([]byte, 4096)
		for {
			n, err := master.Read(buffer)
			s.mu.Lock()
			s.text.Write(buffer[:n])
			s.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return s
}

// lazyText is what is on the screen when it is printed.
type lazyText struct{ *screen }

func (l lazyText) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

// waitFor waits for text after what an earlier call found.
func (s *screen) waitFor(text string) {
	s.t.Helper()
	require.Eventually(s.t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		at := strings.Index(s.text.String()[s.seen:], text)
		if at >= 0 {
			s.seen += at + len(text)
		}
		return at >= 0
	}, 10*time.Second, 10*time.Millisecond, "%q is not on the screen:\n%s", text, lazyText{s})
}

func (s *screen) press(keys string) {
	s.t.Helper()
	_, err := s.master.WriteString(keys)
	require.NoError(s.t, err)
}

func (s *screen) exits() {
	s.t.Helper()
	select {
	case err := <-s.done:
		require.NoError(s.t, err)
	case <-time.After(20 * time.Second):
		s.t.Fatal("still running")
	}
}

const prompt = "[q]uit "

func TestReview_InTerminal(t *testing.T) {
	dir := ignoreRepo(t)
	edit := filepath.Join(t.TempDir(), "edit")
	require.NoError(t, os.WriteFile(edit, []byte("#!/bin/sh\nsed -i 's/func F(a, b, c, d, e, f, g int)/func F(a int)/' \"$1\"\n"), 0o755))

	s := startInTerminal(t, dir, []string{"GIT_EDITOR=" + edit}, craBinary(t), "review", "--since=HEAD~1")
	s.waitFor("Issue 1 of 2")
	s.waitFor("a/a.go:3   F")
	s.waitFor("\x1b[35mfunc\x1b[0m")
	s.waitFor(prompt)
	s.press("f")
	s.waitFor("Fixed.")
	s.waitFor("Issue 2 of 2")
	s.waitFor("a/a.go:5   G")
	s.waitFor(prompt)
	s.press("\x1b[A") // An arrow does nothing
	s.press("i")
	s.waitFor("Fixed 1, skipped 0, ignored 1.")
	s.exits()

	list, err := os.ReadFile(filepath.Join(dir, ".cra-ignore"))
	require.NoError(t, err)
	assert.Contains(t, string(list), "ignore:\n  - type: too_many_parameters\n    file: a/a.go\n    function: G\n")
	out := runCRA(t, dir, "--since=HEAD~1", "--fail-on=warning")
	assert.Equal(t, 0, out.exitCode, out.stdout)
}

func TestReview_CtrlC(t *testing.T) {
	dir := ignoreRepo(t)
	stop := map[string]func(*screen){
		"key":    func(s *screen) { s.press("\x03") },
		"signal": func(s *screen) { require.NoError(s.t, s.cmd.Process.Signal(syscall.SIGTERM)) },
	}
	for name, interrupt := range stop {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, os.RemoveAll(filepath.Join(dir, ".cra-ignore")))
			s := startInTerminal(t, dir, nil, craBinary(t), "review", "--since=HEAD~1")
			before, err := unix.IoctlGetTermios(int(s.master.Fd()), unix.TCGETS)
			require.NoError(t, err)
			s.waitFor(prompt)
			s.press("i")
			s.waitFor("Issue 2 of 2")
			s.waitFor(prompt)
			interrupt(s)
			s.waitFor("Fixed 0, skipped 0, ignored 1, not reviewed 1.")
			s.exits()
			after, err := unix.IoctlGetTermios(int(s.master.Fd()), unix.TCGETS)
			require.NoError(t, err)
			assert.Equal(t, before.Lflag, after.Lflag, "the terminal works as before")
			assert.FileExists(t, filepath.Join(dir, ".cra-ignore"))
		})
	}
}

func TestReview_NeedsATerminal(t *testing.T) {
	out, ok := run(t, ignoreRepo(t), craBinary(t), "review")
	assert.False(t, ok)
	assert.Contains(t, out, "review needs a terminal")
	assert.NotContains(t, out, "Usage:")
}

func TestReview_ShowsBlameFromConfig(t *testing.T) {
	dir := ignoreRepo(t)
	write(t, dir, "config.yaml", "analysis:\n  include_blame: true\n")
	s := startInTerminal(t, dir, nil, craBinary(t), "review", "--since=HEAD~1")
	s.waitFor("a/a.go:3   F")
	s.waitFor("Introduced and last changed: ")
	s.waitFor(prompt)
	s.press("q")
	s.exits()
}
