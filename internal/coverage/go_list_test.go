package coverage

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

func TestRunCoverage_SaysWhyGoListFails(t *testing.T) {
	t.Setenv("GOTOOLCHAIN", "local")
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/demo\n\ngo 1.99\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644))

	_, err := NewRunner(60, status.NewSilentReporter()).RunCoverage(dir, nil)

	require.ErrorContains(t, err, "go list failed")
	assert.ErrorContains(t, err, "go.mod requires go >= 1.99")
}

// With a new module cache, Go also lists everything that it downloads.
func TestRunCoverage_LeavesOutDownloads(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script in place of go")
	}
	bin := t.TempDir()
	script := `#!/bin/sh
echo 'go: downloading example.com/a v1.0.0' >&2
echo 'go: example.com/private@v1.0.0: could not read Username' >&2
for i in 1 2 3 4 5 6 7 8 9 10 11; do echo "package $i" >&2; done
exit 1
`
	require.NoError(t, os.WriteFile(filepath.Join(bin, "go"), []byte(script), 0o755))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	_, err := NewRunner(60, status.NewSilentReporter()).RunCoverage(t.TempDir(), nil)

	require.ErrorContains(t, err, "could not read Username")
	assert.NotContains(t, err.Error(), "downloading")
	assert.ErrorContains(t, err, "package 9\n... and 2 more lines")
}
