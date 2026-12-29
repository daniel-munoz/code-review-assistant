package config

import (
	"slices"

	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/spf13/viper"
)

// Config represents the complete application configuration.
//
// Configuration can be loaded from multiple sources with the following priority
// (highest to lowest):
//  1. CLI flags (set via Merge())
//  2. Environment variables (prefixed with CRA_)
//  3. Configuration file (YAML format)
//  4. Default values (from Default())
//
// This layered approach allows flexible configuration for different environments
// while maintaining sensible defaults.
type Config struct {
	Language    string            `mapstructure:"language"` // Language to analyze: "auto", "go", "python", etc.
	Preset      string            `mapstructure:"preset"`   // Effective preset label ("" when none), set by LoadConfigWithPreset
	Project     string            `mapstructure:"project"`  // Project to analyze: AllProjects, a name, or "" for the directory as one project
	Projects    []ProjectConfig   `mapstructure:"projects"` // Projects of the repository; none means that they are detected
	Analysis    AnalysisConfig    `mapstructure:"analysis"`
	Output      OutputConfig      `mapstructure:"output"`
	Storage     StorageConfig     `mapstructure:"storage"`      // Phase 3: Persistent storage
	Comparison  ComparisonConfig  `mapstructure:"comparison"`   // Phase 3: Historical comparison
	CustomRules CustomRulesConfig `mapstructure:"custom_rules"` // Rules that users define
}

// AnalysisConfig contains all settings that control code analysis behavior.
//
// This includes:
//   - File and function size thresholds
//   - Complexity thresholds
//   - Anti-pattern detection settings
//   - Test coverage configuration
//   - Dependency analysis settings
//
// All threshold values can be overridden via CLI flags, environment variables,
// or configuration files.
type AnalysisConfig struct {
	ExcludePatterns       []string `mapstructure:"exclude_patterns"`
	LargeFileThreshold    int      `mapstructure:"large_file_threshold"`
	LongFunctionThreshold int      `mapstructure:"long_function_threshold"`
	MinCommentRatio       float64  `mapstructure:"min_comment_ratio"`
	ComplexityThreshold   int      `mapstructure:"complexity_threshold"`
	MinMaintainability    int      `mapstructure:"min_maintainability"` // Index from 0 to 100; 0 reports nothing

	// Anti-pattern detection
	MaxParameters           int  `mapstructure:"max_parameters"`
	MaxNestingDepth         int  `mapstructure:"max_nesting_depth"`
	MaxReturnStatements     int  `mapstructure:"max_return_statements"`
	DetectMagicNumbers      bool `mapstructure:"detect_magic_numbers"`
	DetectDuplicateErrors   bool `mapstructure:"detect_duplicate_errors"`
	DetectNonNullAssertions bool `mapstructure:"detect_non_null_assertions"` // Kotlin: flag !! usage
	DetectRunBlocking       bool `mapstructure:"detect_run_blocking"`        // Kotlin: flag runBlocking outside main

	// Test coverage
	EnableCoverage       bool    `mapstructure:"enable_coverage"`
	MinCoverageThreshold float64 `mapstructure:"min_coverage_threshold"`
	CoverageTimeout      int     `mapstructure:"coverage_timeout_seconds"`
	CoverageTimeoutSet   bool    `mapstructure:"-"` // The user chose CoverageTimeout; see CoverageTimeoutOr

	// Dependency analysis
	MaxImports              int  `mapstructure:"max_imports"`
	MaxExternalDependencies int  `mapstructure:"max_external_dependencies"`
	DetectCircularDeps      bool `mapstructure:"detect_circular_deps"`

	// Code churn, from the git history
	EnableChurn          bool     `mapstructure:"enable_churn"`
	ChurnDays            int      `mapstructure:"churn_days"`        // 0 for the whole history
	ChurnMaxCommits      int      `mapstructure:"churn_max_commits"` // 0 for no limit
	ChurnThreshold       int      `mapstructure:"churn_threshold"`   // Percentage of the file's lines; 0 reports nothing
	ChurnExcludePatterns []string `mapstructure:"churn_exclude_patterns"`

	// Hotspots: files with high churn and high complexity. They need churn.
	HotspotThreshold        int     `mapstructure:"hotspot_threshold"` // Score from 0 to 100; 0 reports nothing
	HotspotCount            int     `mapstructure:"hotspot_count"`     // Files listed in the report
	HotspotChurnWeight      float64 `mapstructure:"hotspot_churn_weight"`
	HotspotComplexityWeight float64 `mapstructure:"hotspot_complexity_weight"`

	// IncludeBlame adds who introduced and last changed each issue, from git blame
	IncludeBlame bool `mapstructure:"include_blame"`

	// Author metrics, from the git history and git blame
	IncludeAuthors   bool `mapstructure:"include_authors"`
	AnonymizeAuthors bool `mapstructure:"anonymize_authors"` // Numbers in place of names, for blame too

	// Parallel processing
	Workers int `mapstructure:"workers"` // 0=auto (runtime.NumCPU), 1=sequential, N=parallel

	// Quick skips coverage and dependency analysis (CLI-only: --quick)
	Quick bool `mapstructure:"-"`

	// NoIgnore reports the issues that .cra-ignore covers too (CLI-only: --no-ignore)
	NoIgnore bool `mapstructure:"-"`

	// Diff-based analysis (CLI-only; never read from config files)
	Diff DiffConfig `mapstructure:"-"`
}

// CoverageTimeoutOr returns the coverage timeout in seconds, or fallback if the
// user didn't choose one. It is for languages whose test runs need a longer
// default than the general one.
func (a *AnalysisConfig) CoverageTimeoutOr(fallback int) int {
	if a.CoverageTimeoutSet {
		return a.CoverageTimeout
	}
	return fallback
}

// DiffConfig holds diff-based analysis settings. They come only from CLI
// flags (--staged, --since, --branch, --diff-file, --changed-lines,
// --diff-context, --with-coverage, --with-deps).
type DiffConfig struct {
	Mode         string // "", "staged", "since", "branch" or "diff-file"
	Ref          string // Ref for "since" / "branch", patch path for "diff-file"
	ChangedLines bool   // Report only issues on changed lines
	Context      int    // With ChangedLines: lines around a change that count as changed
	WithCoverage bool   // Run coverage in diff mode
	WithDeps     bool   // Run dependency analysis (over the full project) in diff mode
}

// Enabled reports whether a diff mode was selected.
func (d DiffConfig) Enabled() bool { return d.Mode != "" }

// OutputConfig contains settings that control report formatting and output.
//
// Format determines the output style: console, markdown, json.
// Verbose enables detailed per-file and per-package reporting.
// OutputFile specifies a file path for output (empty means stdout).
// JSONPretty controls JSON formatting (pretty vs compact).
// QuietMode disables live status reporting.
// ShowStatus forces status reporting even when output is piped.
type OutputConfig struct {
	Format     string `mapstructure:"format"`
	Verbose    bool   `mapstructure:"verbose"`
	OutputFile string `mapstructure:"output_file"` // Phase 3: File output path
	JSONPretty bool   `mapstructure:"json_pretty"` // Phase 3: Pretty-print JSON
	QuietMode  bool   `mapstructure:"quiet"`       // Disable live status reporting
	ShowStatus bool   `mapstructure:"show_status"` // Force enable status reporting

	// The dependency graph to write instead of a report, set by --dep-graph-format
	// and --dep-graph-types (never read from config files).
	DepGraphFormat string   `mapstructure:"-"`
	DepGraphTypes  []string `mapstructure:"-"`

	// ToolVersion is the CLI version, set by cmd (never read from config files).
	ToolVersion string `mapstructure:"-"`
}

// StorageConfig contains settings for persistent storage of analysis reports.
//
// Phase 3: Enables saving reports for historical tracking and comparison.
type StorageConfig struct {
	Enabled     bool   `mapstructure:"enabled"`      // Enable storage
	Backend     string `mapstructure:"backend"`      // "file" or "sqlite"
	Path        string `mapstructure:"path"`         // Custom storage path (empty = default)
	AutoSave    bool   `mapstructure:"auto_save"`    // Automatically save after analysis
	ProjectMode bool   `mapstructure:"project_mode"` // Use ./.cra instead of ~/.cra
}

// ComparisonConfig contains settings for historical comparison.
//
// Phase 3: Enables comparison with previous analysis runs.
type ComparisonConfig struct {
	Enabled         bool    `mapstructure:"enabled"`          // Enable comparison
	AutoCompare     bool    `mapstructure:"auto_compare"`     // Auto-compare with latest
	StableThreshold float64 `mapstructure:"stable_threshold"` // % change for "stable" (default: 5.0)
}

// Default returns a Config with sensible default values for all settings.
//
// These defaults are based on industry best practices and common code quality
// standards:
//   - Large file threshold: 500 lines
//   - Long function threshold: 50 lines
//   - Cyclomatic complexity threshold: 10
//   - Minimum comment ratio: 15%
//   - Test coverage threshold: 50%
//
// All anti-pattern detectors are enabled by default. Files matching common
// patterns (vendor/, testdata/, *_test.go, *.pb.go) are excluded from analysis.
func Default() *Config {
	return &Config{
		Language: "auto", // Auto-detect language by default
		Projects: []ProjectConfig{},
		Analysis: AnalysisConfig{
			ExcludePatterns:       constants.DefaultExcludePatterns,
			LargeFileThreshold:    constants.DefaultLargeFileThreshold,
			LongFunctionThreshold: constants.DefaultLongFunctionThreshold,
			MinCommentRatio:       constants.DefaultMinCommentRatio,
			ComplexityThreshold:   constants.DefaultComplexityThreshold,
			MinMaintainability:    constants.DefaultMinMaintainability,

			// Anti-pattern detection defaults
			MaxParameters:           constants.DefaultMaxParameters,
			MaxNestingDepth:         constants.DefaultMaxNestingDepth,
			MaxReturnStatements:     constants.DefaultMaxReturnStatements,
			DetectMagicNumbers:      constants.DefaultDetectMagicNumbers,
			DetectDuplicateErrors:   constants.DefaultDetectDuplicateErrors,
			DetectNonNullAssertions: constants.DefaultDetectNonNullAssertions,
			DetectRunBlocking:       constants.DefaultDetectRunBlocking,

			// Test coverage defaults
			EnableCoverage:       constants.DefaultEnableCoverage,
			MinCoverageThreshold: constants.DefaultMinCoverageThreshold,
			CoverageTimeout:      constants.DefaultCoverageTimeout,

			// Dependency analysis defaults
			MaxImports:              constants.DefaultMaxImports,
			MaxExternalDependencies: constants.DefaultMaxExternalDependencies,
			DetectCircularDeps:      constants.DefaultDetectCircularDeps,

			// Code churn defaults
			EnableChurn:          constants.DefaultEnableChurn,
			ChurnDays:            constants.DefaultChurnDays,
			ChurnMaxCommits:      constants.DefaultChurnMaxCommits,
			ChurnThreshold:       constants.DefaultChurnThreshold,
			ChurnExcludePatterns: constants.DefaultChurnExcludePatterns,

			// Hotspot defaults
			HotspotThreshold:        constants.DefaultHotspotThreshold,
			HotspotCount:            constants.DefaultHotspotCount,
			HotspotChurnWeight:      constants.DefaultHotspotWeight,
			HotspotComplexityWeight: constants.DefaultHotspotWeight,

			IncludeBlame:     constants.DefaultIncludeBlame,
			IncludeAuthors:   constants.DefaultIncludeAuthors,
			AnonymizeAuthors: constants.DefaultAnonymizeAuthors,

			// Parallel processing defaults
			Workers: 0, // Auto-detect CPU count
		},
		Output: OutputConfig{
			Format:     "console",
			Verbose:    false,
			OutputFile: "",    // Phase 3: Default to stdout
			JSONPretty: true,  // Phase 3: Pretty-print by default
			QuietMode:  false, // Enable status by default
			ShowStatus: false, // Auto-detect TTY by default
		},
		Storage: StorageConfig{
			Enabled:     false, // Phase 3: Opt-in
			Backend:     "file",
			Path:        "", // Use default (~/.cra or ./.cra)
			AutoSave:    false,
			ProjectMode: false, // Use ~/.cra by default
		},
		Comparison: ComparisonConfig{
			Enabled:         false, // Phase 3: Opt-in
			AutoCompare:     false,
			StableThreshold: 5.0, // 5% change threshold
		},
		CustomRules: CustomRulesConfig{Regex: []RegexRule{}, AST: []ASTRule{}},
	}
}

// LoadConfig loads configuration from multiple sources and merges them.
//
// Configuration is loaded in the following order (later sources override earlier):
//  1. Default values (from Default())
//  2. Configuration file (YAML format)
//  3. Environment variables (prefixed with CRA_)
//
// Configuration File Search:
// If configPath is provided, only that file is loaded. Otherwise, the loader
// searches for "config.yaml" in:
//   - Current directory
//   - User's home directory (~/.cra/)
//
// Environment Variables:
// Any setting can be overridden via an environment variable named CRA_ plus its
// key in upper case, with dots as underscores. For example:
// CRA_ANALYSIS_COMPLEXITY_THRESHOLD=15
// Lists are comma-separated. Empty variables are ignored.
//
// Returns the merged configuration or an error if the config file exists but
// cannot be read. Missing config files are acceptable and will use defaults.
//
// LoadConfig applies only a preset named by "preset:" in the config file or
// by CRA_PRESET; use LoadConfigWithPreset to pass one explicitly.
func LoadConfig(configPath string) (*Config, error) {
	return LoadConfigWithPreset(configPath, "")
}

// LoadConfigWithPreset loads configuration like LoadConfig and applies a preset.
//
// explicitPreset (from --preset), or else the CRA_PRESET environment variable,
// is an explicit per-run choice and ranks above the config file and env:
//
//	defaults < config file < env < preset < CLI flags (applied later via Merge)
//
// Without an explicit preset, a "preset:" key in the config file applies, and
// that file's own keys override it:
//
//	defaults < preset < config file < env < CLI flags
//
// Either way a preset only sets the keys in PresetAnalysis. Relative preset
// paths resolve against the config file's directory for "preset:", and against
// the working directory otherwise.
//
// Problems that don't stop loading are dropped; use Load to get them.
func LoadConfigWithPreset(configPath, explicitPreset string) (*Config, error) {
	loaded, err := Load(configPath, explicitPreset)
	return loaded.Config, err
}

// registerDefaults sets every config key's default in v.
func registerDefaults(v *viper.Viper) {
	defaults := Default()
	v.SetDefault("language", defaults.Language)
	v.SetDefault("project", defaults.Project)
	v.SetDefault("projects", defaults.Projects)
	v.SetDefault("analysis.exclude_patterns", defaults.Analysis.ExcludePatterns)
	v.SetDefault("analysis.large_file_threshold", defaults.Analysis.LargeFileThreshold)
	v.SetDefault("analysis.long_function_threshold", defaults.Analysis.LongFunctionThreshold)
	v.SetDefault("analysis.min_comment_ratio", defaults.Analysis.MinCommentRatio)
	v.SetDefault("analysis.complexity_threshold", defaults.Analysis.ComplexityThreshold)
	v.SetDefault("analysis.max_parameters", defaults.Analysis.MaxParameters)
	v.SetDefault("analysis.max_nesting_depth", defaults.Analysis.MaxNestingDepth)
	v.SetDefault("analysis.max_return_statements", defaults.Analysis.MaxReturnStatements)
	v.SetDefault("analysis.detect_magic_numbers", defaults.Analysis.DetectMagicNumbers)
	v.SetDefault("analysis.detect_duplicate_errors", defaults.Analysis.DetectDuplicateErrors)
	v.SetDefault("analysis.detect_non_null_assertions", defaults.Analysis.DetectNonNullAssertions)
	v.SetDefault("analysis.detect_run_blocking", defaults.Analysis.DetectRunBlocking)
	v.SetDefault("analysis.enable_coverage", defaults.Analysis.EnableCoverage)
	v.SetDefault("analysis.min_coverage_threshold", defaults.Analysis.MinCoverageThreshold)
	v.SetDefault("analysis.coverage_timeout_seconds", defaults.Analysis.CoverageTimeout)
	v.SetDefault("analysis.max_imports", defaults.Analysis.MaxImports)
	v.SetDefault("analysis.max_external_dependencies", defaults.Analysis.MaxExternalDependencies)
	v.SetDefault("analysis.detect_circular_deps", defaults.Analysis.DetectCircularDeps)
	registerHistoryDefaults(v, defaults)
	v.SetDefault("analysis.workers", defaults.Analysis.Workers)
	v.SetDefault("output.format", defaults.Output.Format)
	v.SetDefault("output.verbose", defaults.Output.Verbose)
	v.SetDefault("output.output_file", defaults.Output.OutputFile)
	v.SetDefault("output.json_pretty", defaults.Output.JSONPretty)
	v.SetDefault("output.quiet", defaults.Output.QuietMode)
	v.SetDefault("output.show_status", defaults.Output.ShowStatus)
	v.SetDefault("storage.enabled", defaults.Storage.Enabled)
	v.SetDefault("storage.backend", defaults.Storage.Backend)
	v.SetDefault("storage.path", defaults.Storage.Path)
	v.SetDefault("storage.auto_save", defaults.Storage.AutoSave)
	v.SetDefault("storage.project_mode", defaults.Storage.ProjectMode)
	v.SetDefault("comparison.enabled", defaults.Comparison.Enabled)
	v.SetDefault("comparison.auto_compare", defaults.Comparison.AutoCompare)
	v.SetDefault("comparison.stable_threshold", defaults.Comparison.StableThreshold)
	v.SetDefault("custom_rules.regex", defaults.CustomRules.Regex)
	v.SetDefault("custom_rules.ast", defaults.CustomRules.AST)
}

// registerHistoryDefaults registers the settings of what comes from the git history.
func registerHistoryDefaults(v *viper.Viper, defaults *Config) {
	v.SetDefault("analysis.enable_churn", defaults.Analysis.EnableChurn)
	v.SetDefault("analysis.churn_days", defaults.Analysis.ChurnDays)
	v.SetDefault("analysis.churn_max_commits", defaults.Analysis.ChurnMaxCommits)
	v.SetDefault("analysis.churn_threshold", defaults.Analysis.ChurnThreshold)
	v.SetDefault("analysis.churn_exclude_patterns", defaults.Analysis.ChurnExcludePatterns)
	v.SetDefault("analysis.min_maintainability", defaults.Analysis.MinMaintainability)
	v.SetDefault("analysis.hotspot_threshold", defaults.Analysis.HotspotThreshold)
	v.SetDefault("analysis.hotspot_count", defaults.Analysis.HotspotCount)
	v.SetDefault("analysis.hotspot_churn_weight", defaults.Analysis.HotspotChurnWeight)
	v.SetDefault("analysis.hotspot_complexity_weight", defaults.Analysis.HotspotComplexityWeight)
	v.SetDefault("analysis.include_blame", defaults.Analysis.IncludeBlame)
	v.SetDefault("analysis.include_authors", defaults.Analysis.IncludeAuthors)
	v.SetDefault("analysis.anonymize_authors", defaults.Analysis.AnonymizeAuthors)
}

// Merge merges CLI flag overrides into the configuration.
//
// This method applies command-line flag overrides with the highest priority,
// allowing users to override config file and environment settings on a
// per-invocation basis.
//
// The overrides map should contain flag names as keys and their values.
// Only non-zero/non-empty values are applied to avoid overwriting valid
// config with flag defaults.
//
// Example:
//
//	overrides := map[string]interface{}{
//	    "complexity_threshold": 15,
//	    "verbose": true,
//	}
//	config.Merge(overrides)
func (c *Config) Merge(overrides map[string]interface{}) {
	c.mergeLanguageSettings(overrides)
	c.mergeAnalysisSettings(overrides)
	c.mergeProjectSettings(overrides)
	c.mergeOutputSettings(overrides)
	c.mergeStorageSettings(overrides)
	c.mergeComparisonSettings(overrides)
}

// mergeAnalysisSettings merges every override of the analysis section
func (c *Config) mergeAnalysisSettings(overrides map[string]interface{}) {
	c.mergeAnalysisThresholds(overrides)
	c.mergeAntiPatternSettings(overrides)
	c.mergeCoverageSettings(overrides)
	c.mergeDependencySettings(overrides)
	c.mergeChurnSettings(overrides)
	c.mergeAuthorSettings(overrides)
	c.mergeWorkerSettings(overrides)
	c.mergeDiffSettings(overrides)
	c.mergeExcludePatterns(overrides)
}

// mergeLanguageSettings merges language settings
func (c *Config) mergeLanguageSettings(overrides map[string]interface{}) {
	mergeStringIfNonEmpty(&c.Language, overrides, "language")
}

// mergeAnalysisThresholds merges Phase 1 analysis threshold overrides
func (c *Config) mergeAnalysisThresholds(overrides map[string]interface{}) {
	mergeIntIfPositive(&c.Analysis.LargeFileThreshold, overrides, "large_file_threshold")
	mergeIntIfPositive(&c.Analysis.LongFunctionThreshold, overrides, "long_function_threshold")
	mergeIntIfPositive(&c.Analysis.ComplexityThreshold, overrides, "complexity_threshold")
	mergeIntIfNotNegative(&c.Analysis.MinMaintainability, overrides, "min_maintainability")
}

// mergeAntiPatternSettings merges Phase 2.2 anti-pattern detection settings
func (c *Config) mergeAntiPatternSettings(overrides map[string]interface{}) {
	mergeIntIfPositive(&c.Analysis.MaxParameters, overrides, "max_parameters")
	mergeIntIfPositive(&c.Analysis.MaxNestingDepth, overrides, "max_nesting_depth")
	mergeIntIfPositive(&c.Analysis.MaxReturnStatements, overrides, "max_return_statements")
	mergeBool(&c.Analysis.DetectMagicNumbers, overrides, "detect_magic_numbers")
	mergeBool(&c.Analysis.DetectDuplicateErrors, overrides, "detect_duplicate_errors")
	mergeBool(&c.Analysis.DetectNonNullAssertions, overrides, "detect_non_null_assertions")
	mergeBool(&c.Analysis.DetectRunBlocking, overrides, "detect_run_blocking")
}

// mergeCoverageSettings merges Phase 2.3 test coverage settings
func (c *Config) mergeCoverageSettings(overrides map[string]interface{}) {
	mergeBool(&c.Analysis.EnableCoverage, overrides, "enable_coverage")
	mergeFloatIfPositive(&c.Analysis.MinCoverageThreshold, overrides, "min_coverage_threshold")
	if val, ok := overrides["coverage_timeout"].(int); ok && val > 0 {
		c.Analysis.CoverageTimeout = val
		c.Analysis.CoverageTimeoutSet = true
	}
}

// mergeDependencySettings merges Phase 2.4 dependency analysis settings
func (c *Config) mergeDependencySettings(overrides map[string]interface{}) {
	mergeIntIfPositive(&c.Analysis.MaxImports, overrides, "max_imports")
	mergeIntIfPositive(&c.Analysis.MaxExternalDependencies, overrides, "max_external_dependencies")
	mergeBool(&c.Analysis.DetectCircularDeps, overrides, "detect_circular_deps")
}

// mergeWorkerSettings merges parallel processing settings
func (c *Config) mergeWorkerSettings(overrides map[string]interface{}) {
	mergeIntIfNotNegative(&c.Analysis.Workers, overrides, "workers")
}

// mergeDiffSettings merges diff-based analysis settings (CLI-only)
func (c *Config) mergeDiffSettings(overrides map[string]interface{}) {
	mergeBool(&c.Analysis.Quick, overrides, "quick")
	mergeBool(&c.Analysis.NoIgnore, overrides, "no_ignore")
	mergeStringIfNonEmpty(&c.Analysis.Diff.Mode, overrides, "diff_mode")
	mergeStringIfNonEmpty(&c.Analysis.Diff.Ref, overrides, "diff_ref")
	mergeBool(&c.Analysis.Diff.ChangedLines, overrides, "diff_changed_lines")
	if val, ok := overrides["diff_context"].(int); ok && val >= 0 {
		c.Analysis.Diff.Context = val
	}
	mergeBool(&c.Analysis.Diff.WithCoverage, overrides, "diff_with_coverage")
	mergeBool(&c.Analysis.Diff.WithDeps, overrides, "diff_with_deps")
}

// mergeOutputSettings merges output configuration settings
func (c *Config) mergeOutputSettings(overrides map[string]interface{}) {
	mergeStringIfNonEmpty(&c.Output.Format, overrides, "format")
	mergeBool(&c.Output.Verbose, overrides, "verbose")
	mergeStringIfNonEmpty(&c.Output.OutputFile, overrides, "output_file")
	mergeBool(&c.Output.JSONPretty, overrides, "json_pretty")
	mergeBool(&c.Output.QuietMode, overrides, "quiet")
	mergeBool(&c.Output.ShowStatus, overrides, "show_status")
}

// mergeStorageSettings merges Phase 3 storage settings
func (c *Config) mergeStorageSettings(overrides map[string]interface{}) {
	mergeBool(&c.Storage.Enabled, overrides, "storage_enabled")
	mergeStringIfNonEmpty(&c.Storage.Backend, overrides, "storage_backend")
	mergeStringIfNonEmpty(&c.Storage.Path, overrides, "storage_path")
	mergeBool(&c.Storage.AutoSave, overrides, "auto_save")
	mergeBool(&c.Storage.ProjectMode, overrides, "project_mode")
}

// mergeComparisonSettings merges Phase 3 comparison settings
func (c *Config) mergeComparisonSettings(overrides map[string]interface{}) {
	mergeBool(&c.Comparison.Enabled, overrides, "comparison_enabled")
	mergeBool(&c.Comparison.AutoCompare, overrides, "auto_compare")
	mergeFloatIfPositive(&c.Comparison.StableThreshold, overrides, "stable_threshold")
}

// mergeExcludePatterns appends additional exclude patterns if provided
func (c *Config) mergeExcludePatterns(overrides map[string]interface{}) {
	if val, ok := overrides["exclude"].([]string); ok && len(val) > 0 {
		c.Analysis.ExcludePatterns = append(slices.Clone(c.Analysis.ExcludePatterns), val...)
	}
}
