package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOutputFileCLI_Console(t *testing.T) {
	dir := fixtureRepo(t)
	configured := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(configured, []byte("output:\n  output_file: report.txt\n"), 0o600))

	for name, args := range map[string][]string{
		"flag":        {"--output-file=report.txt"},
		"with format": {"-f", "console", "-o", "report.txt"},
		"config file": {"--config=" + configured},
	} {
		t.Run(name, func(t *testing.T) {
			report := filepath.Join(dir, "report.txt")
			res := craCommand(t, dir, nil, append([]string{"analyze", "--quick"}, args...)...)
			assert.Zero(t, res.exitCode, res.stderr)
			assert.Empty(t, res.stdout)
			content, err := os.ReadFile(report)
			require.NoError(t, err)
			assert.Contains(t, string(content), "Code Review Assistant - Analysis Report")
			assert.Contains(t, string(content), "Analysis complete.")
			require.NoError(t, os.Remove(report))
		})
	}
}

// Installed git hooks count on it, and the file is often meant for another format.
func TestOutputFileCLI_FormatConsoleIgnoresTheConfiguredFile(t *testing.T) {
	dir := fixtureRepo(t)
	configured := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(configured, []byte("output:\n  format: json\n  output_file: report.json\n"), 0o600))

	res := craCommand(t, dir, nil, "analyze", "--quick", "--config="+configured, "--format=console")
	assert.Zero(t, res.exitCode, res.stderr)
	assert.Contains(t, res.stdout, "Analysis complete.")
	assert.NoFileExists(t, filepath.Join(dir, "report.json"))
}
