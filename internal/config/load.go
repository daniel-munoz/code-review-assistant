package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/viper"
)

// Loaded is a loaded configuration and what was noticed while loading it.
type Loaded struct {
	Config   *Config   // nil when loading failed
	File     string    // config file that was read, "" when there is none
	Warnings []Problem // unknown keys and unusual values
}

// Load loads configuration like LoadConfigWithPreset and checks every value
// from the config file, environment variables and preset file. Values that
// can't be used are returned together as an *InvalidError. The result is never
// nil and holds the warnings even when there is an error.
func Load(configPath, explicitPreset string) (*Loaded, error) {
	explicit := strings.TrimSpace(explicitPreset)
	if explicit == "" {
		explicit = strings.TrimSpace(os.Getenv("CRA_PRESET"))
	}

	loaded := &Loaded{}
	file, err := readConfigFile(configPath)
	if err != nil {
		return loaded, err
	}
	loaded.File = file.ConfigFileUsed()

	var found findings
	found.checkFile(file)
	found.checkEnv()
	loaded.Warnings = found.warnings
	if err := found.err(); err != nil {
		return loaded, err
	}

	cfg, preset, err := resolveConfig(file, explicit)
	if err != nil {
		return loaded, err
	}
	if err := resolveProjects(cfg, file, explicit); err != nil {
		return loaded, err
	}
	loaded.Config = cfg
	if preset != nil {
		loaded.Warnings = append(loaded.Warnings, preset.warnings...)
	}
	return loaded, nil
}

// resolveConfig layers defaults, preset, the config file's values and env vars.
func resolveConfig(file *viper.Viper, explicit string) (*Config, *Preset, error) {
	v := viper.New()
	registerDefaults(v)

	// Environment variables: analysis.max_imports is CRA_ANALYSIS_MAX_IMPORTS
	v.SetEnvPrefix(strings.TrimSuffix(envPrefix, "_"))
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	// AllSettings leaves out keys and sections without a value, like the
	// "analysis:" of a file written by init. Viper would treat those nulls as
	// values and skip env vars for the whole section.
	if err := v.MergeConfigMap(file.AllSettings()); err != nil {
		return nil, nil, fmt.Errorf("error reading config file: %w", err)
	}

	preset, err := applyFilePreset(v, file.ConfigFileUsed(), explicit)
	if err != nil {
		return nil, nil, err
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, nil, fmt.Errorf("error parsing config: %w", err)
	}
	cfg.Analysis.CoverageTimeoutSet = file.IsSet(coverageTimeoutKey) || os.Getenv(envVarFor(coverageTimeoutKey)) != ""
	return withPreset(&cfg, preset, explicit)
}

// readConfigFile reads the config file, either configPath or config.yaml from
// the current directory or ~/.cra. The result holds only the file's values and
// is empty when there is no file.
func readConfigFile(configPath string) (*viper.Viper, error) {
	v := viper.New()
	if configPath != "" {
		// Explicit config path provided
		v.SetConfigFile(configPath)
	} else {
		// Search for config in standard locations
		v.SetConfigName("config")
		v.SetConfigType("yaml")

		// Current directory
		v.AddConfigPath(".")

		// User config directory
		if homeDir, err := os.UserHomeDir(); err == nil {
			v.AddConfigPath(filepath.Join(homeDir, ".cra"))
		}
	}

	// Read config file (optional - don't fail if not found)
	if err := v.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			// Config file found but error reading it
			return nil, fmt.Errorf("error reading config file: %w", err)
		}
		// Config file not found - use defaults, this is OK
	}
	return v, nil
}
