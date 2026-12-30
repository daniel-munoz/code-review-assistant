package cmd

import (
	"errors"
	"fmt"
	"os"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/daniel-munoz/code-review-assistant/internal/orchestrator"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/spf13/cobra"
)

var (
	// Flags for analyze command
	targetPath              string
	languageFlag            string // Language to analyze
	projectFlag             string // Project to analyze
	presetFlag              string // Preset name or path
	excludePatterns         []string
	largeFileThreshold      int
	longFunctionThreshold   int
	complexityThreshold     int
	outputFormat            string
	outputFile              string // Phase 3: Output file path
	jsonPretty              bool   // Phase 3: Pretty-print JSON
	enableCoverage          bool
	minCoverageThreshold    float64
	coverageTimeout         int
	maxImports              int
	maxExternalDependencies int
	detectCircularDeps      bool

	// Phase 3: Storage and comparison flags
	saveReport     bool
	compareReport  bool
	storageBackend string
	storagePath    string

	// Live status flags
	quietMode  bool
	showStatus bool

	// Parallel processing flags
	workerCount int

	// Diff-based analysis flags
	stagedFlag   bool
	sinceRef     string
	branchRef    string
	diffFile     string
	changedLines bool
	diffContext  int
	withCoverage bool
	withDeps     bool
	quickMode    bool
	noIgnore     bool

	// Exit status
	failOn string
)

// analyzeCmd represents the analyze command
var analyzeCmd = &cobra.Command{
	Use:   "analyze [path]",
	Short: "Analyze a codebase for code quality issues",
	Long: `Analyze a codebase and generate a report with code quality insights.

The tool will parse source files in the specified directory, calculate various
metrics, and identify potential issues such as large files, long functions,
and low test coverage.

Language is auto-detected by default. Currently supports Go, Python,
JavaScript/TypeScript, Kotlin and Java. A project with several languages gets one
report over all of them with --language all.

A repository with several projects, such as services with a go.mod or
package.json each, gets one report over all of them with --project all, and a
report on one of them with --project <name>.

Example usage:
  code-review-assistant analyze .
  code-review-assistant analyze /path/to/project
  code-review-assistant analyze . --language javascript
  code-review-assistant analyze . --language kotlin
  code-review-assistant analyze . --language java
  code-review-assistant analyze . --language all
  code-review-assistant analyze . --project all
  code-review-assistant analyze . --project services/api
  code-review-assistant analyze . --large-file-threshold 1000
  code-review-assistant analyze . --exclude "generated/**" --verbose
  code-review-assistant analyze . --quick
  code-review-assistant analyze . --staged
  code-review-assistant analyze . --branch=main --format json
  code-review-assistant analyze . --branch=origin/main --fail-on=error
  code-review-assistant analyze . --branch=origin/main --changed-lines
  code-review-assistant analyze . --diff-file=patch.diff --changed-lines
  code-review-assistant analyze . --suggestions
  code-review-assistant analyze . --include-blame
  code-review-assistant analyze . --include-authors --anonymize-authors
  code-review-assistant analyze . --dep-graph-format svg -o graph.svg
  code-review-assistant analyze . --watch

Exit codes: 0 no issues at or above --fail-on (always 0 without it),
1 worst such issue is a warning, 2 at least one error, 3 CRA failed.`,
	Args:              cobra.MaximumNArgs(1),
	ValidArgsFunction: completeDir,
	RunE:              runAnalyze,
}

func init() {
	rootCmd.AddCommand(analyzeCmd)

	// What to analyze
	addScopeFlags(analyzeCmd)

	// Preset flag
	analyzeCmd.Flags().StringVar(&presetFlag, "preset", "", "analysis preset: strict, standard, relaxed, or path to a preset YAML file")

	// Local flags specific to analyze command
	analyzeCmd.Flags().StringSliceVar(&excludePatterns, "exclude", []string{}, "additional exclude patterns (can be repeated)")
	analyzeCmd.Flags().IntVar(&largeFileThreshold, "large-file-threshold", 0, "override large file threshold (lines)")
	analyzeCmd.Flags().IntVar(&longFunctionThreshold, "long-function-threshold", 0, "override long function threshold (lines)")
	analyzeCmd.Flags().IntVar(&complexityThreshold, "complexity-threshold", 0, "override cyclomatic complexity threshold")
	addMaintainabilityFlags(analyzeCmd)
	analyzeCmd.Flags().StringVarP(&outputFormat, "format", "f", "", "output format (console, markdown, json, html, sarif)")
	analyzeCmd.Flags().StringVarP(&outputFile, "output-file", "o", "", "write output to file (default: stdout)")
	analyzeCmd.Flags().BoolVar(&jsonPretty, "json-pretty", true, "pretty-print JSON output")
	analyzeCmd.Flags().BoolVar(&enableCoverage, "enable-coverage", true, "enable test coverage analysis")
	analyzeCmd.Flags().Float64Var(&minCoverageThreshold, "min-coverage-threshold", 0, "minimum coverage threshold percentage (0-100)")
	analyzeCmd.Flags().IntVar(&coverageTimeout, "coverage-timeout", 0, "coverage timeout in seconds (per package for Go; whole run for Python, JS, Kotlin and Java; Python defaults to 300)")
	analyzeCmd.Flags().IntVar(&maxImports, "max-imports", 0, "maximum imports per package before flagging")
	analyzeCmd.Flags().IntVar(&maxExternalDependencies, "max-external-dependencies", 0, "maximum external dependencies per package")
	analyzeCmd.Flags().BoolVar(&detectCircularDeps, "detect-circular-deps", true, "detect circular dependencies between packages")

	addDuplicateFlags(analyzeCmd)
	addSuggestionFlags(analyzeCmd)
	addHistoryFlags(analyzeCmd)

	addStorageFlags(analyzeCmd)

	// Live status flags
	analyzeCmd.Flags().BoolVarP(&quietMode, "quiet", "q", false, "disable live status reporting")
	analyzeCmd.Flags().BoolVar(&showStatus, "show-status", false, "force enable status reporting (even when piped)")

	// Parallel processing flags
	analyzeCmd.Flags().IntVar(&workerCount, "workers", -1, "number of parallel workers (-1=use config, 0=auto, 1=sequential)")

	addDiffFlags(analyzeCmd)
	addQuickFlag(analyzeCmd)
	addWatchFlags(analyzeCmd)

	addIssueFlags(analyzeCmd)
	addDepGraphFlags(analyzeCmd)

	addAnalyzeCompletions(analyzeCmd)
}

// addStorageFlags registers the flags for stored reports and comparisons.
func addStorageFlags(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&saveReport, "save-report", false, "save report to storage for historical tracking")
	cmd.Flags().BoolVar(&compareReport, "compare", false, "compare with previous report from storage")
	cmd.Flags().StringVar(&storageBackend, "storage-backend", "file", "storage backend: file or sqlite")
	cmd.Flags().StringVar(&storagePath, "storage-path", "", "custom storage path (default: ~/.cra)")
}

// addScopeFlags registers the flags that choose the language and the project.
func addScopeFlags(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&languageFlag, "language", "l", "auto", "language to analyze (auto, all, go, python, javascript, kotlin, java); all combines every language in the project")
	cmd.Flags().StringVar(&projectFlag, "project", "", "project to analyze in a repository with several: its name, or all for one report over every project")
}

// addDiffFlags registers the diff-based analysis flags.
func addDiffFlags(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&stagedFlag, "staged", false, "analyze only files staged for commit")
	cmd.Flags().StringVar(&sinceRef, "since", "", "analyze only files changed since <ref> (commits and uncommitted edits)")
	cmd.Flags().StringVar(&branchRef, "branch", "", "analyze only files changed since the merge-base with <base>")
	cmd.Flags().StringVar(&diffFile, "diff-file", "", "analyze only files changed by a patch file (already applied to the files on disk)")
	cmd.Flags().BoolVar(&changedLines, "changed-lines", false, "with a diff flag: report only issues in changed code, not in whole changed files")
	cmd.Flags().IntVar(&diffContext, "diff-context", constants.DefaultDiffContext, "with --changed-lines: lines around a change that count as changed")
	cmd.Flags().BoolVar(&withCoverage, "with-coverage", false, "run coverage analysis in diff mode (whole project)")
	cmd.Flags().BoolVar(&withDeps, "with-deps", false, "run dependency analysis in diff mode (parses the whole project)")
	cmd.Flags().BoolVar(&withDuplicates, "with-duplicates", false, "look for duplicate code in diff mode (compares the changed files with the whole project)")
	cmd.MarkFlagsMutuallyExclusive("staged", "since", "branch", "diff-file")
}

// addIssueFlags registers which issues to report, and which ones fail the run.
func addIssueFlags(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&noIgnore, "no-ignore", false, "also report the issues that .cra-ignore covers")
	cmd.Flags().StringVar(&failOn, "fail-on", "none", "exit non-zero when issues at or above this severity are found: none, warning, error")
}

// addQuickFlag registers --quick. It goes after the diff flags, which it excludes.
func addQuickFlag(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&quickMode, "quick", false, "per-file checks only: skip coverage, dependency analysis, duplicates and churn")
	cmd.MarkFlagsMutuallyExclusive("quick", "with-coverage")
	cmd.MarkFlagsMutuallyExclusive("quick", "with-deps")
	cmd.MarkFlagsMutuallyExclusive("quick", "with-duplicates")
}

func runAnalyze(cmd *cobra.Command, args []string) error {
	// Determine and validate target path
	targetPath = getTargetPath(args)
	if err := validatePath(targetPath); err != nil {
		return err
	}
	if err := errors.Join(validateDiffFlags(cmd), validateDepGraphFlags(cmd), validateMaintainabilityFlags(), validateDuplicateFlags(), validateChurnFlags(), validateHotspotFlags(), validateWatchFlags(cmd)); err != nil {
		return err
	}
	if err := validateFailOn(failOn); err != nil {
		return err
	}

	// Load and configure
	cfg, err := loadAndMergeConfig(cmd)
	if err != nil {
		return err
	}

	if watchOptions.enabled {
		return runWatch(cmd.Context(), cfg, targetPath)
	}
	return executeAnalysis(cfg, targetPath)
}

// getTargetPath determines the target path from command arguments
func getTargetPath(args []string) string {
	if len(args) > 0 {
		return args[0]
	}
	return "."
}

// validatePath verifies that the target path exists
func validatePath(path string) error {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return problem.New(problem.PathNotFound, "path does not exist: "+path, "check the path, which is relative to the current directory unless it starts with /")
	}
	return nil
}

// loadAndMergeConfig loads configuration and applies CLI flag overrides
func loadAndMergeConfig(cmd *cobra.Command) (*config.Config, error) {
	loaded, err := loadConfig(cmd, presetFlag)
	if err != nil {
		return nil, err
	}

	cfg := loaded.Config
	overrides := buildOverridesMap(cmd)
	cfg.Merge(overrides)
	cfg.Output.ToolVersion = rootCmd.Version
	if outputFormat == "console" && outputFile == "" {
		// This asks for the report in the terminal, which installed git hooks
		// count on. A configured file is meant for the configured format.
		cfg.Output.OutputFile = ""
	}
	applyDepGraphFlags(cfg)
	return cfg, nil
}

// buildOverridesMap constructs the overrides map from CLI flags
func buildOverridesMap(cmd *cobra.Command) map[string]interface{} {
	overrides := make(map[string]interface{})

	addLanguageOverrides(overrides, cmd)
	addAnalysisOverrides(overrides, cmd)
	addMaintainabilityOverrides(overrides, cmd)
	addCoverageOverrides(overrides, cmd)
	addDependencyOverrides(overrides, cmd)
	addDuplicateOverrides(overrides, cmd)
	addChurnOverrides(overrides, cmd)
	addHotspotOverrides(overrides, cmd)
	addSuggestionOverrides(overrides, cmd)
	addBlameOverrides(overrides, cmd)
	addAuthorOverrides(overrides, cmd)
	addOutputOverrides(overrides, cmd)
	addStorageOverrides(overrides, cmd)
	addDiffOverrides(overrides)
	addWatchOverrides(overrides, cmd)
	if quickMode {
		overrides["quick"] = true
	}
	overrides["no_ignore"] = noIgnore

	return overrides
}

// addLanguageOverrides adds language and project setting overrides
func addLanguageOverrides(overrides map[string]interface{}, cmd *cobra.Command) {
	if cmd.Flags().Changed("language") {
		overrides["language"] = languageFlag
	}
	overrides["project"] = projectFlag
}

// addAnalysisOverrides adds Phase 1 analysis threshold overrides
func addAnalysisOverrides(overrides map[string]interface{}, cmd *cobra.Command) {
	if largeFileThreshold > 0 {
		overrides["large_file_threshold"] = largeFileThreshold
	}
	if longFunctionThreshold > 0 {
		overrides["long_function_threshold"] = longFunctionThreshold
	}
	if complexityThreshold > 0 {
		overrides["complexity_threshold"] = complexityThreshold
	}
	if len(excludePatterns) > 0 {
		overrides["exclude"] = excludePatterns
	}
	if cmd.Flags().Changed("workers") {
		overrides["workers"] = workerCount
	}
}

// addCoverageOverrides adds Phase 2.3 coverage setting overrides
func addCoverageOverrides(overrides map[string]interface{}, cmd *cobra.Command) {
	if cmd.Flags().Changed("enable-coverage") {
		overrides["enable_coverage"] = enableCoverage
	}
	if minCoverageThreshold > 0 {
		overrides["min_coverage_threshold"] = minCoverageThreshold
	}
	if coverageTimeout > 0 {
		overrides["coverage_timeout"] = coverageTimeout
	}
}

// addDependencyOverrides adds Phase 2.4 dependency setting overrides
func addDependencyOverrides(overrides map[string]interface{}, cmd *cobra.Command) {
	if maxImports > 0 {
		overrides["max_imports"] = maxImports
	}
	if maxExternalDependencies > 0 {
		overrides["max_external_dependencies"] = maxExternalDependencies
	}
	if cmd.Flags().Changed("detect-circular-deps") {
		overrides["detect_circular_deps"] = detectCircularDeps
	}
}

// addOutputOverrides adds output configuration overrides
func addOutputOverrides(overrides map[string]interface{}, cmd *cobra.Command) {
	if outputFormat != "" {
		overrides["format"] = outputFormat
	}
	if outputFile != "" {
		overrides["output_file"] = outputFile
	}
	// The flag defaults to true, which must not override the configuration
	if cmd.Flags().Changed("json-pretty") {
		overrides["json_pretty"] = jsonPretty
	}
	if IsVerbose() {
		overrides["verbose"] = true
	}
	if quietMode {
		overrides["quiet"] = true
	}
	if showStatus {
		overrides["show_status"] = true
	}
}

// addStorageOverrides adds Phase 3 storage and comparison setting overrides
func addStorageOverrides(overrides map[string]interface{}, cmd *cobra.Command) {
	// Enable storage if save-report or compare flags are set
	if cmd.Flags().Changed("save-report") || cmd.Flags().Changed("compare") {
		overrides["storage_enabled"] = saveReport || compareReport
	}

	// Enable comparison if --compare flag is set
	if cmd.Flags().Changed("compare") {
		overrides["comparison_enabled"] = compareReport
	}

	// The flag defaults to "file", which must not override the configuration
	if cmd.Flags().Changed("storage-backend") {
		overrides["storage_backend"] = storageBackend
	}

	if storagePath != "" {
		overrides["storage_path"] = storagePath
	}
}

// diffMode returns the selected diff mode and its ref ("" when not in diff mode).
func diffMode() (mode, ref string) {
	switch {
	case stagedFlag:
		mode = "staged"
	case sinceRef != "":
		mode, ref = "since", sinceRef
	case branchRef != "":
		mode, ref = "branch", branchRef
	case diffFile != "":
		mode, ref = "diff-file", diffFile
	}
	return mode, ref
}

// validateDiffFlags rejects diff-flag combinations cobra can't check itself:
// an empty --since/--branch/--diff-file value, line options without the flag
// they refine, and history flags in diff mode.
func validateDiffFlags(cmd *cobra.Command) error {
	for _, f := range []struct{ name, value, needs string }{
		{"since", sinceRef, "a ref (e.g. --since=HEAD~1)"},
		{"branch", branchRef, "a base branch (e.g. --branch=main)"},
		{"diff-file", diffFile, "a patch file (e.g. --diff-file=patch.diff)"},
	} {
		if cmd.Flags().Changed(f.name) && f.value == "" {
			return problem.New(problem.BadValue, fmt.Sprintf("--%s requires %s", f.name, f.needs), "give one, or leave the flag out")
		}
	}
	mode, _ := diffMode()
	if err := validateLineFlags(cmd, mode); err != nil {
		return err
	}
	if mode == "" && quickMode {
		mode = "quick"
	}
	return validateHistoryFlags(mode)
}

// validateLineFlags checks --changed-lines and --diff-context.
func validateLineFlags(cmd *cobra.Command, mode string) error {
	var err error
	switch {
	case changedLines && mode == "":
		err = problem.New(problem.FlagConflict, "--changed-lines needs a diff flag: --staged, --since, --branch or --diff-file", "add one of those")
	case cmd.Flags().Changed("diff-context") && !changedLines:
		err = needs("--diff-context", "--changed-lines")
	case diffContext < 0:
		err = outOfRange("--diff-context", "can't be negative", "0 or more")
	}
	return err
}

// validateHistoryFlags rejects --save-report and --compare in diff mode
// and with --quick, whose reports lack what a full run has.
func validateHistoryFlags(mode string) error {
	flag := ""
	switch {
	case saveReport:
		flag = "save-report"
	case compareReport:
		flag = "compare"
	}
	if mode == "" || flag == "" {
		return nil
	}
	return problem.New(problem.FlagConflict, fmt.Sprintf("--%s cannot be combined with --%s: partial runs are kept out of history", flag, mode), "leave one of them out")
}

// addDiffOverrides adds diff-based analysis overrides
func addDiffOverrides(overrides map[string]interface{}) {
	mode, ref := diffMode()
	if mode == "" {
		return
	}
	overrides["diff_mode"] = mode
	if ref != "" {
		overrides["diff_ref"] = ref
	}
	overrides["diff_changed_lines"] = changedLines
	overrides["diff_context"] = diffContext
	overrides["diff_with_coverage"] = withCoverage
	overrides["diff_with_deps"] = withDeps
	overrides["diff_with_duplicates"] = withDuplicates
}

// executeAnalysis creates the orchestrator and runs the analysis
func executeAnalysis(cfg *config.Config, targetPath string) error {
	orch, err := orchestrator.New(cfg, targetPath)
	if err != nil {
		return err
	}
	defer orch.Close() // Phase 3: Close storage resources

	if err := orch.Run(targetPath); err != nil {
		return fmt.Errorf("analysis failed: %w", err)
	}

	return failOnCheck(orch.Result().Issues, failOn)
}
