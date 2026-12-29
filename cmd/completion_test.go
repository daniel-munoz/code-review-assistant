package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The directives a completion ends with, as cobra prints them.
const (
	anyFile  = ":0"
	noFile   = ":4"
	fileExts = ":8"
	dirsOnly = ":16"
)

// complete returns what the shell scripts get for args: the suggested values
// without their descriptions, and the directive.
func complete(t *testing.T, args ...string) (values []string, directive string) {
	t.Helper()
	out, _, err := runCRA(t, "", append([]string{cobra.ShellCompRequestCmd}, args...)...)
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	last := len(lines) - 1
	for _, line := range lines[:last] {
		value, _, _ := strings.Cut(line, "\t")
		values = append(values, value)
	}
	return values, lines[last]
}

func TestCompletion_Values(t *testing.T) {
	languages := []string{"auto", "all", "go", "python", "javascript", "kotlin", "java"}
	formats := []string{"console", "markdown", "json", "html", "sarif"}
	severities := []string{"none", "warning", "error"}
	presets := []string{"strict", "standard", "relaxed"}

	tests := []struct {
		args      string // the word being completed is empty and comes after these
		values    []string
		directive string
	}{
		{"analyze --language", languages, noFile},
		{"analyze -l", languages, noFile},
		{"analyze --format", formats, noFile},
		{"analyze -f", formats, noFile},
		{"analyze --storage-backend", []string{"file", "sqlite"}, noFile},
		{"analyze --fail-on", severities, noFile},
		{"analyze --dep-graph-format", []string{"dot", "svg"}, noFile},
		{"analyze --dep-graph-types", []string{"internal", "external", "stdlib"}, noFile},
		{"analyze --preset", presets, anyFile},
		{"config show --preset", presets, anyFile},
		{"config validate --preset", presets, anyFile},
		{"show-preset", presets, anyFile},
		{"install-hooks --fail-on", severities, noFile},
		{"install-hooks --hook", []string{"pre-commit", "pre-push"}, noFile},

		{"trends --format", []string{"console", "json", "html", "csv"}, noFile},
		{"trends --commits", []string{"all"}, noFile},
		{"trends --every", nil, noFile},
		{"trends --storage-backend", []string{"file", "sqlite"}, noFile},
		{"trends --storage-path", nil, dirsOnly},
		{"trends --last", nil, noFile},
		{"trends", nil, dirsOnly},
		{"trends .", nil, noFile},

		{"analyze --config", []string{"yaml", "yml"}, fileExts},
		{"analyze --output-file", nil, anyFile},
		{"analyze --diff-file", nil, anyFile},
		{"analyze --storage-path", nil, dirsOnly},
		{"analyze", nil, dirsOnly},
		{"install-hooks", nil, dirsOnly},

		{"analyze --since", nil, noFile},
		{"analyze --branch", nil, noFile},
		{"analyze .", nil, noFile},
		{"install-hooks .", nil, noFile},
		{"show-preset strict", nil, noFile},
		{"init", nil, noFile},
		{"list-presets", nil, noFile},
		{"config show", nil, noFile},
		{"config validate", nil, noFile},
		{"validate-rules --preset", presets, anyFile},
		{"validate-rules", nil, anyFile},
	}
	for _, tt := range tests {
		t.Run(tt.args, func(t *testing.T) {
			values, directive := complete(t, append(strings.Fields(tt.args), "")...)
			assert.ElementsMatch(t, tt.values, values)
			assert.Equal(t, tt.directive, directive)
		})
	}
}

func TestCompletion_EqualsForm(t *testing.T) {
	values, directive := complete(t, "analyze", "--fail-on=")
	assert.Equal(t, []string{"none", "warning", "error"}, values)
	assert.Equal(t, noFile, directive)
}

// Files are never a useful suggestion for a number.
func TestCompletion_NumericFlagsOfferNoFiles(t *testing.T) {
	checked := 0
	analyzeCmd.Flags().VisitAll(func(f *pflag.Flag) {
		if kind := f.Value.Type(); kind != "int" && kind != "float64" {
			return
		}
		checked++
		values, directive := complete(t, "analyze", "--"+f.Name, "")
		assert.Empty(t, values, f.Name)
		assert.Equal(t, noFile, directive, f.Name)
	})
	assert.Positive(t, checked)
}

func TestCompletion_Projects(t *testing.T) {
	dir := t.TempDir()
	for _, file := range []string{"services/api/go.mod", "services/api/main.go", "web/package.json", "web/index.js"} {
		path := filepath.Join(dir, filepath.FromSlash(file))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, nil, 0o644))
	}
	values, directive := complete(t, "analyze", dir, "--project", "")
	assert.Equal(t, []string{"all", "services/api", "web"}, values)
	assert.Equal(t, noFile, directive)
}
