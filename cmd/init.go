package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/spf13/cobra"
)

var (
	// Flags for init command
	initLocal bool
	initForce bool
)

// initCmd represents the init command
var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Initialize a configuration file with default settings",
	Long: `Create a configuration file with default settings for code-review-assistant.

By default, creates ~/.cra/config.yaml (global configuration).
Use --local to create ./.cra.yaml in the current directory (project-specific).

The generated file lists all available settings, commented out, with their defaults.
Uncomment a setting to adjust thresholds, exclude patterns, or output preferences.

Example usage:
  code-review-assistant init              # Create ~/.cra/config.yaml
  code-review-assistant init --local      # Create ./.cra.yaml
  code-review-assistant init --force      # Overwrite existing config`,
	ValidArgsFunction: cobra.NoFileCompletions,
	RunE:              runInit,
}

func init() {
	rootCmd.AddCommand(initCmd)

	initCmd.Flags().BoolVar(&initLocal, "local", false, "create .cra.yaml in current directory instead of ~/.cra/config.yaml")
	initCmd.Flags().BoolVar(&initForce, "force", false, "overwrite existing config file")
}

// useLocal is what to do when the config file can't be written.
const useLocal = "use --local in a directory that you can write to"

func runInit(cmd *cobra.Command, args []string) error {
	var configPath string

	if initLocal {
		configPath = config.FileName
		if err := checkUsedConfig(); err != nil {
			return err
		}
	} else {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return problem.New(problem.CantWrite, "can't find your home directory", "set HOME, or use --local to create .cra.yaml in this directory").Because(err)
		}
		craDir := filepath.Join(homeDir, ".cra")

		// Create ~/.cra directory if it doesn't exist
		if err := os.MkdirAll(craDir, 0755); err != nil {
			return problem.Unwritable(craDir, useLocal, err)
		}

		configPath = filepath.Join(craDir, "config.yaml")
	}

	// Check if file already exists
	if _, err := os.Stat(configPath); err == nil {
		if !initForce {
			return problem.New(problem.FileExists, "config file already exists at "+configPath, "edit that file, or use --force to overwrite it")
		}
	}

	// Write the default config
	if err := os.WriteFile(configPath, []byte(defaultConfigYAML), 0644); err != nil {
		return problem.Unwritable(configPath, useLocal, err)
	}

	fmt.Printf("Created configuration file: %s\n", configPath)
	fmt.Println("\nAll settings are commented out; uncomment the ones you want to change.")
	fmt.Println("Run 'code-review-assistant analyze <path>' to analyze a project.")

	return nil
}

// checkUsedConfig returns an error if this directory has a config.yaml that CRA
// uses, because CRA doesn't look at it once there is a .cra.yaml.
func checkUsedConfig() error {
	if initForce {
		return nil
	}
	// A file with mistakes counts as well, so the error doesn't matter.
	loaded, _ := config.Load("", "")
	used, err := filepath.Abs(filepath.Base(loaded.File))
	if err != nil || loaded.File != used || filepath.Base(used) == config.FileName {
		return nil
	}
	name := filepath.Base(used)
	return problem.New(problem.FileExists, "this directory already has a config file, "+name,
		"edit "+name+" or rename it to "+config.FileName+", or use --force to create "+config.FileName+" and stop using "+name)
}

// defaultConfigYAML is the configuration file content written by init. Every
// setting is commented out and shows its default from config.Default(), so a
// new file changes nothing until edited. init_test.go checks both.
const defaultConfigYAML = `# Code Review Assistant Configuration
# ===================================
# This file configures the behavior of code-review-assistant.
# All settings shown are the defaults - uncomment and modify as needed.
# Settings left commented out follow the built-in defaults (or your preset).

# Preset: strict, standard, relaxed, or a path to a preset YAML file.
# A preset here sets analysis thresholds/detectors; values below override it.
# A --preset flag or CRA_PRESET env var overrides this file instead.
# preset: standard

# Language to analyze
# Options: auto, all, go, python, javascript, kotlin, java
# "auto" will detect the language from project files (go.mod, package.json, etc.)
# "all" analyzes every language in the project and combines the results
# language: auto

# Project to analyze, in a repository with several (see "Several Projects in One
# Repository" in the README): a name, or "all" for one report over every project
# project: ""

# The projects, when they can't be found by their manifest files or need
# settings of their own: name, path, language, shared, exclude_patterns, analysis
# projects: []

# Analysis settings
analysis:
  # Patterns to exclude from analysis (glob patterns)
  # Language-specific patterns (node_modules, __pycache__, etc.) are added automatically
  # exclude_patterns:
  #   - "vendor/**"
  #   - "**/*_test.go"
  #   - "**/testdata/**"
  #   - "**/*.pb.go"

  # Thresholds for identifying issues
  # large_file_threshold: 500       # Lines - files larger than this trigger a warning
  # long_function_threshold: 50     # Lines - functions longer than this trigger a warning
  # complexity_threshold: 10        # Cyclomatic complexity threshold
  # min_maintainability: 65         # Lowest maintainability index of a function, from 0 to 100 (0 = off)
  # min_comment_ratio: 0.15         # Minimum comment ratio (0.15 = 15%)

  # Anti-pattern detection settings
  # max_parameters: 5               # Max function parameters before warning
  # max_nesting_depth: 4            # Max nesting depth before warning
  # max_return_statements: 3        # Max return statements before warning (info level)
  # detect_magic_numbers: true      # Flag numeric literals that should be constants
  # detect_duplicate_errors: true   # Detect duplicated error handling
  # detect_non_null_assertions: true # Detect !! usage (Kotlin)
  # detect_run_blocking: true        # Detect runBlocking outside main (Kotlin)

  # Test coverage settings
  # enable_coverage: true           # Run test coverage analysis
  # min_coverage_threshold: 50.0    # Minimum required coverage percentage (0 = no minimum)
  # coverage_timeout_seconds: 30    # coverage timeout in seconds (per package for Go; whole run for Python, JS, Kotlin and Java; Python defaults to 300)

  # Dependency analysis settings
  # max_imports: 10                 # Max imports per package before warning
  # max_external_dependencies: 10   # Max external dependencies before warning
  # detect_circular_deps: true      # Detect circular import dependencies

  # Duplicate code settings (statements with the same structure in more than one place)
  # enable_duplicates: true         # Look for duplicates (full runs, or with --with-duplicates)
  # duplicate_min_lines: 5          # Lines that a copy has at least
  # duplicate_min_tokens: 50        # Names, operators, brackets and so on that a copy has at least

  # Code churn settings (from the git history, full runs only)
  # enable_churn: true              # Measure how much each file changed
  # churn_days: 90                  # Days of history to measure (0 = all)
  # churn_max_commits: 0            # Latest commits to measure (0 = no limit)
  # churn_threshold: 300            # Changed lines, as a percentage of the file's lines, before flagging (0 = off)
  # churn_exclude_patterns:
  #   - "**/migrations/**"
  #   - "**/generated/**"
  #   - "**/*.generated.*"
  #   - "**/*_pb2.py"

  # Hotspot settings (files with high churn and high complexity)
  # hotspot_threshold: 50           # Score from 0 to 100 before flagging (0 = off)
  # hotspot_count: 10               # Files to list
  # hotspot_churn_weight: 1         # How much the commits count in the score (0.1 to 10)
  # hotspot_complexity_weight: 1    # How much the complexity counts in the score (0.1 to 10)

  # Refactoring suggestions, in the issues about functions
  # suggestions: false              # Suggest what to extract, flatten or group

  # Blame settings (from git blame; reports then name the authors)
  # include_blame: false            # Show who introduced and last changed each issue
  # include_authors: false          # Show what each author changed and owns
  # anonymize_authors: false        # Show numbers instead of names, for authors and blame

  # Parallel processing
  # workers: 0                      # Files analyzed at once (0 = one per CPU, 1 = sequential)

# Output settings
output:
  # format: console                 # Output format: console, markdown, json, html
  # verbose: false                  # Show detailed per-file metrics
  # output_file: ""                 # Write to file instead of stdout (empty = stdout)
  # json_pretty: true               # Pretty-print JSON output
  # quiet: false                    # Suppress progress output
  # show_status: false              # Force live status even when output is piped

# Storage settings (for historical tracking)
storage:
  # enabled: false                  # Enable report storage for historical comparison
  # backend: file                   # Storage backend: file, sqlite
  # path: ""                        # Storage path (empty = default ~/.cra or ./.cra)
  # auto_save: false                # Automatically save reports after analysis
  # project_mode: false             # Use project-local storage (./.cra) instead of global

# Comparison settings (for tracking changes over time)
comparison:
  # enabled: false                  # Enable comparison with previous reports
  # auto_compare: false             # Automatically compare with last report
  # stable_threshold: 5.0           # Percentage change to consider "stable"

# Your own rules (see "Custom Rules" in the README for examples)
custom_rules:
  # regex: []                       # Rules with a regular expression: name, pattern, severity, message
  # ast: []                         # Rules with a tree-sitter query: name, language, query, severity, message

# Your own metrics, calculated from others (see "Custom Metrics" in the README for examples)
# custom_metrics: []                # Metrics with a formula: name, description, formula, level, threshold, flag_when, severity
`
