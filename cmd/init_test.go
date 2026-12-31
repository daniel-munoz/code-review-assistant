package cmd

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
)

// commentedSetting matches a commented-out "key: value" or list item in the
// init template. Prose comments start with a capital letter or a quote.
var commentedSetting = regexp.MustCompile(`(?m)^( *)# ((?:[a-z_]+:|  - ).*)$`)

// uncommentAll enables every setting in the template except the preset hint,
// which has no default value.
func uncommentAll(template string) string {
	out := commentedSetting.ReplaceAllString(template, "$1$2")
	return strings.Replace(out, "\npreset:", "\n# preset:", 1)
}

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

// configKeys lists the dotted config key of every field in a config struct.
func configKeys(typ reflect.Type, prefix string) []string {
	var keys []string
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		tag := f.Tag.Get("mapstructure")
		switch {
		case tag == "-":
		case f.Type.Kind() == reflect.Struct:
			keys = append(keys, configKeys(f.Type, prefix+tag+".")...)
		default:
			keys = append(keys, prefix+tag)
		}
	}
	return keys
}

func TestInitTemplate_ShownValuesAreTheDefaults(t *testing.T) {
	// No defaults are registered here, so a missing or different value shows.
	v := viper.New()
	v.SetConfigFile(writeConfig(t, uncommentAll(defaultConfigYAML)))
	require.NoError(t, v.ReadInConfig())

	var shown config.Config
	require.NoError(t, v.Unmarshal(&shown))
	assert.Equal(t, *config.Default(), shown)
}

func TestInitTemplate_ListsEverySetting(t *testing.T) {
	v := viper.New()
	v.SetConfigFile(writeConfig(t, uncommentAll(defaultConfigYAML)))
	require.NoError(t, v.ReadInConfig())

	want := configKeys(reflect.TypeOf(config.Config{}), "")
	assert.ElementsMatch(t, want, append(v.AllKeys(), "preset"))
}

func TestInit_GeneratedFileChangesNothing(t *testing.T) {
	t.Chdir(t.TempDir())
	initLocal = true
	t.Cleanup(func() { initLocal = false })
	require.NoError(t, runInit(initCmd, nil))

	v := viper.New()
	v.SetConfigFile(config.FileName)
	require.NoError(t, v.ReadInConfig())
	for _, key := range v.AllKeys() {
		assert.Nil(t, v.Get(key), "%s is active in the generated file", key)
	}

	cfg, err := config.LoadConfig(config.FileName)
	require.NoError(t, err)
	assert.Equal(t, config.Default(), cfg)
}

func TestInitTemplate_UncommentingOneLineSetsOnlyThat(t *testing.T) {
	edited := strings.Replace(defaultConfigYAML, "  # max_imports: 10", "  max_imports: 25", 1)
	cfg, err := config.LoadConfig(writeConfig(t, edited))
	require.NoError(t, err)

	want := config.Default()
	want.Analysis.MaxImports = 25
	assert.Equal(t, want, cfg)
}

func TestInitTemplate_PresetTakesEffectWhenUncommented(t *testing.T) {
	edited := strings.Replace(defaultConfigYAML, "# preset: standard", "preset: strict", 1)
	cfg, err := config.LoadConfig(writeConfig(t, edited))
	require.NoError(t, err)

	strict, err := config.LoadPreset("strict", "")
	require.NoError(t, err)
	want := config.Default()
	strict.ApplyTo(&want.Analysis)
	want.Preset = "strict"
	assert.Equal(t, want, cfg)
}

func TestInitTemplate_EnvVarsStillApply(t *testing.T) {
	t.Setenv("CRA_PRESET", "")
	t.Setenv("CRA_OUTPUT_FORMAT", "json")
	t.Setenv("CRA_ANALYSIS_MAX_IMPORTS", "25")

	cfg, err := config.LoadConfig(writeConfig(t, defaultConfigYAML))
	require.NoError(t, err)

	want := config.Default()
	want.Output.Format = "json"
	want.Analysis.MaxImports = 25
	assert.Equal(t, want, cfg)
}

func TestInitLocal(t *testing.T) {
	run := func(t *testing.T, configYAML string, args ...string) error {
		t.Helper()
		t.Cleanup(func() { initLocal, initForce = false, false })
		_, _, err := runCRA(t, configYAML, append([]string{"init", "--local"}, args...)...)
		return err
	}
	t.Run("uses CRA's own name", func(t *testing.T) {
		require.NoError(t, run(t, ""))
		assert.FileExists(t, ".cra.yaml")
		assert.NoFileExists(t, "config.yaml")
	})
	t.Run("leaves the config of an app alone", func(t *testing.T) {
		require.NoError(t, run(t, "language: en-US\n"))
		assert.FileExists(t, ".cra.yaml")
	})
	t.Run("does not hide a config.yaml that is in use", func(t *testing.T) {
		err := run(t, "analysis:\n  max_imports: 4\n")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "config.yaml")
		assert.NoFileExists(t, ".cra.yaml")
	})
	t.Run("even with a mistake in it", func(t *testing.T) {
		require.Error(t, run(t, "analysis: [\n"))
	})
	t.Run("unless forced", func(t *testing.T) {
		require.NoError(t, run(t, "analysis:\n  max_imports: 4\n", "--force"))
		assert.FileExists(t, ".cra.yaml")
	})
}
