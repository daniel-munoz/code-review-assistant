package coverage

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/status"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The tests have to run in the analyzed project, which is not always the
// directory that CRA was started in.
func TestRunCoverage_ProjectInAnotherDirectory(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"go.mod":          "module example.com/api\n\ngo 1.22\n",
		"store/a.go":      "package store\n\nfunc Get() int { return 1 }\n",
		"store/a_test.go": "package store\n\nimport \"testing\"\n\nfunc TestGet(t *testing.T) { Get() }\n",
	} {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}

	packages, err := NewRunner(60, status.NewSilentReporter()).RunCoverage(dir, nil)

	require.NoError(t, err)
	require.Len(t, packages, 1)
	assert.Equal(t, PackageCoverage{PackagePath: "example.com/api/store", Coverage: 100}, *packages[0])
}
