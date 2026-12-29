package orchestrator

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/ignore"
)

func TestAnalyze_AgainAfterEdits(t *testing.T) {
	const tooMany = "package a\n\nfunc F(a, b, c, d, e, f, g int) {}\n"
	dir := t.TempDir()
	write := func(name, content string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
	}
	write("go.mod", "module example.com/a\n\ngo 1.22\n")
	write("a.go", tooMany)
	write("b.go", "package a\n// B\n// B\n// B\n")

	for _, language := range []string{"go", AllLanguages} {
		t.Run(language, func(t *testing.T) {
			write("a.go", tooMany)
			require.NoError(t, os.RemoveAll(filepath.Join(dir, ignore.FileName)))
			cfg := config.Default()
			cfg.Language = language
			cfg.Analysis.EnableCoverage = false
			cfg.Output.QuietMode = true
			o, err := NewForWatch(cfg, dir)
			require.NoError(t, err)
			o.Silence()

			result, err := o.Analyze(dir)
			require.NoError(t, err)
			require.Len(t, result.Issues, 1)

			list := o.IgnoreList()
			require.NoError(t, list.Add(list.EntryFor(result.Issues[0], o.Origin(dir))))
			result, err = o.Analyze(dir)
			require.NoError(t, err)
			assert.Empty(t, result.Issues)
			assert.Equal(t, 1, result.IgnoredIssues)

			write(ignore.FileName, "")
			write("a.go", "package a\n\nfunc broken( {\n")
			result, err = o.Analyze(dir)
			require.NoError(t, err)
			assert.Empty(t, result.Issues)
			assert.Len(t, o.ParseErrors(), 1)

			write("a.go", tooMany)
			result, err = o.Analyze(dir)
			require.NoError(t, err)
			assert.Len(t, result.Issues, 1)
			assert.Zero(t, result.IgnoredIssues)
			assert.Empty(t, o.ParseErrors())
		})
	}
}
