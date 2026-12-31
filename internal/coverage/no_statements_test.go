package coverage

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

// goModule creates a module named example.com/demo with the files.
func goModule(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if files["go.mod"] == "" {
		files["go.mod"] = "module example.com/demo\n\ngo 1.24\n"
	}
	for name, content := range files {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	return dir
}

func TestRunCoverage_PackagesWithoutStatements(t *testing.T) {
	dir := goModule(t, map[string]string{
		"add/add.go":      "package add\n\nfunc Add(x, y int) int { return x + y }\n",
		"add/add_test.go": "package add\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) { Add(1, 2) }\n",
		"types/types.go":  "package types\n\n// Point is a value type.\ntype Point struct{ X, Y int }\n",
		// With tests, go test says that there are no statements
		"tested/tested.go":      "package tested\n\n// Size is a type.\ntype Size int\n",
		"tested/tested_test.go": "package tested\n\nimport \"testing\"\n\nfunc TestSize(t *testing.T) { _ = Size(1) }\n",
	})

	results, err := NewRunner(60, status.NewSilentReporter()).RunCoverage(dir, nil)

	require.NoError(t, err)
	assert.Equal(t, []*PackageCoverage{
		{PackagePath: "example.com/demo/add", Coverage: 100},
		{PackagePath: "example.com/demo/tested", Skipped: true},
		{PackagePath: "example.com/demo/types", Skipped: true},
	}, results)
}
