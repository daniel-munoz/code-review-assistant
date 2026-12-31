package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// inProject starts the test in a new directory with the files, and in a home
// directory with ~/.cra/config.yaml if home isn't empty.
func inProject(t *testing.T, files map[string]string, home string) {
	t.Helper()
	t.Setenv("CRA_PRESET", "")
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	if home != "" {
		require.NoError(t, os.Mkdir(filepath.Join(homeDir, ".cra"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(homeDir, ".cra", "config.yaml"), []byte(home), 0o644))
	}
	t.Chdir(t.TempDir())
	for name, content := range files {
		require.NoError(t, os.WriteFile(name, []byte(content), 0o644))
	}
}

func maxImports(n string) string { return "analysis:\n  max_imports: " + n + "\n" }

// appConfig has names that CRA knows too, with values that it can't use.
const appConfig = "language: en-US\nstorage:\n  backend: s3\n  path: my-bucket\noutput:\n  format: text\n"

func TestLoad_FindsTheConfigFile(t *testing.T) {
	for name, tt := range map[string]struct {
		files map[string]string
		home  string
		want  int
		file  string
	}{
		"own name first":           {map[string]string{".cra.yaml": maxImports("3"), "config.yaml": maxImports("4")}, maxImports("5"), 3, ".cra.yaml"},
		"short extension":          {map[string]string{".cra.yml": maxImports("3")}, "", 3, ".cra.yml"},
		"config.yaml still works":  {map[string]string{"config.yaml": maxImports("4")}, maxImports("5"), 4, "config.yaml"},
		"home":                     {nil, maxImports("5"), 5, "config.yaml"},
		"home after an app's file": {map[string]string{"config.yaml": appConfig}, maxImports("5"), 5, "config.yaml"},
		"an app's file next to it": {map[string]string{".cra.yaml": maxImports("3"), "config.yaml": appConfig}, "", 3, ".cra.yaml"},
	} {
		t.Run(name, func(t *testing.T) {
			inProject(t, tt.files, tt.home)
			loaded, err := Load("", "")
			require.NoError(t, err)
			assert.Equal(t, tt.want, loaded.Config.Analysis.MaxImports)
			assert.Equal(t, tt.file, filepath.Base(loaded.File))
			assert.Empty(t, loaded.Warnings)
		})
	}
}

func TestLoad_SkipsTheConfigOfAnApp(t *testing.T) {
	for name, tt := range map[string]struct{ content, reason string }{
		"same names, other values": {appConfig, `config.yaml:1: language: unknown value "en-US"`},
		"unknown names":            {"server:\n  port: 80\ndatabase: x\n", "config.yaml:2: server.port: unknown setting"},
		"a known section":          {"output:\n  format: json\n  topic: events\n", "config.yaml:3: output.topic: unknown setting"},
		"a template":               {"name: {{ .Values.name }}\nport: {{ .Values.port }}\n", "config.yaml:1: "},
		"a list":                   {"- a\n- b\n", "config.yaml"},
	} {
		t.Run(name, func(t *testing.T) {
			inProject(t, map[string]string{"config.yaml": tt.content}, "")
			loaded, err := Load("", "")
			require.NoError(t, err)
			assert.Empty(t, loaded.File)
			assert.Empty(t, loaded.Warnings)
			assert.Contains(t, loaded.Skipped, "config.yaml was skipped")
			assert.Contains(t, loaded.Skipped, tt.reason)
			assert.Contains(t, loaded.Skipped, ".cra.yaml")
			assert.Equal(t, Default().Output.Format, loaded.Config.Output.Format, "none of it is used")
		})
	}
}

// Mistakes in a file that is surely CRA's still stop the run.
func TestLoad_MistakesInOwnConfig(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"own name":              {".cra.yaml": appConfig},
		"own name, not YAML":    {".cra.yaml": "output: [\n"},
		"own section":           {"config.yaml": appConfig + maxImports("-1")},
		"own section, not YAML": {"config.yaml": "analysis: [\n"},
		"built-in preset":       {"config.yaml": "preset: strict\noutput:\n  format: text\n"},
	} {
		t.Run(name, func(t *testing.T) {
			inProject(t, files, "")
			loaded, err := Load("", "")
			assert.Error(t, err)
			assert.Empty(t, loaded.Skipped)
		})
	}

	t.Run("named by the user", func(t *testing.T) {
		inProject(t, map[string]string{"config.yaml": appConfig}, "")
		_, err := Load("config.yaml", "")
		var invalid *InvalidError
		require.ErrorAs(t, err, &invalid)
		assert.Len(t, invalid.Problems, 3)
	})
	t.Run("home", func(t *testing.T) {
		inProject(t, nil, appConfig)
		_, err := Load("", "")
		assert.Error(t, err)
	})
}

func TestLoad_ConfigWithoutOwnSections(t *testing.T) {
	inProject(t, map[string]string{"config.yaml": "language: go\noutput:\n  format: json\n"}, "")
	loaded, err := Load("", "")
	require.NoError(t, err)
	assert.Empty(t, loaded.Skipped)
	assert.Equal(t, "json", loaded.Config.Output.Format)
}
