package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStorageCLI_BackendFromConfigFile(t *testing.T) {
	const cfg = `analysis:
  enable_coverage: false
storage:
  enabled: true
  auto_save: true
  backend: sqlite
  path: ./st
`
	tests := []struct {
		name       string
		args       []string
		wantSQLite bool
	}{
		{"config file picks the backend", nil, true},
		{"flag wins", []string{"--storage-backend=file"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := fixtureRepo(t)
			require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(cfg), 0o644))

			res := runCRA(t, dir, tt.args...)
			require.Equal(t, 0, res.exitCode, res.stderr)

			db := filepath.Join(dir, "st", "history.db")
			if tt.wantSQLite {
				assert.FileExists(t, db)
			} else {
				assert.NoFileExists(t, db)
				assert.DirExists(t, filepath.Join(dir, "st"))
			}
		})
	}
}
