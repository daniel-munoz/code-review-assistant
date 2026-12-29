package constants

// Default analysis thresholds for Phase 1 (basic metrics)
const (
	DefaultLargeFileThreshold    = 500  // Lines beyond which a file is considered large
	DefaultLongFunctionThreshold = 50   // Lines beyond which a function is considered long
	DefaultMinCommentRatio       = 0.15 // Minimum recommended comment to code ratio (15%)
	DefaultComplexityThreshold   = 10   // McCabe cyclomatic complexity threshold
	DefaultMinMaintainability    = 65   // Lowest maintainability index of a function, up to 100
)

// Default anti-pattern detection thresholds for Phase 2.2
const (
	DefaultMaxParameters         = 5 // Maximum recommended function parameters
	DefaultMaxNestingDepth       = 4 // Maximum recommended nesting depth
	DefaultMaxReturnStatements   = 3 // Maximum recommended return statements per function
	DefaultDetectMagicNumbers    = true
	DefaultDetectDuplicateErrors = true
)

// Default test coverage settings for Phase 2.3
const (
	DefaultEnableCoverage       = true
	DefaultMinCoverageThreshold = 50.0 // Minimum test coverage percentage (50%)
	DefaultCoverageTimeout      = 30   // Timeout in seconds for coverage analysis per package

	// DefaultPythonCoverageTimeout is longer because it covers the whole pytest run.
	DefaultPythonCoverageTimeout = 300
)

// Default dependency analysis settings for Phase 2.4
const (
	DefaultMaxImports              = 10 // Maximum imports per package before flagging
	DefaultMaxExternalDependencies = 10 // Maximum external dependencies before flagging
	DefaultDetectCircularDeps      = true
)

// Default settings for duplicate code
const (
	DefaultEnableDuplicates   = true
	DefaultDuplicateMinLines  = 5  // Lines of each copy, from the first to the last one
	DefaultDuplicateMinTokens = 50 // Names, operators, brackets and so on in each copy
)

// Default code churn settings
const (
	DefaultEnableChurn     = true
	DefaultChurnDays       = 90  // Days of git history to measure
	DefaultChurnMaxCommits = 0   // Latest commits to measure (0 = no limit)
	DefaultChurnThreshold  = 300 // Changed lines as a percentage of the file's lines
	MinHighChurnCommits    = 3   // Files changed fewer times are never flagged
)

// Default hotspot settings
const (
	DefaultHotspotThreshold = 50  // Score of churn and complexity together, up to 100
	DefaultHotspotCount     = 10  // Files listed in the report
	DefaultHotspotWeight    = 1.0 // Of churn, and of complexity
)

// DefaultSuggestions leaves out how to refactor functions, which makes reports
// longer.
const DefaultSuggestions = false

// DefaultIncludeBlame leaves git blame out, because reports with it name people.
const DefaultIncludeBlame = false

// Author metrics are off for the same reason.
const (
	DefaultIncludeAuthors   = false
	DefaultAnonymizeAuthors = false
)

// AuthorPeriods are the latest days that author metrics count separately.
var AuthorPeriods = []int{30, 90, 365}

// Reporting and calculation constants
const (
	TopFilesLimit            = 10   // Number of largest files to report
	TopComplexFunctionsLimit = 10   // Number of most complex functions to report
	LowestFunctionsLimit     = 10   // Number of functions with the lowest maintainability to report
	TopDuplicatesLimit       = 10   // Number of groups of duplicates to show
	TopMetricValuesLimit     = 10   // Number of values of each custom metric to show
	Percentile95             = 0.95 // 95th percentile for statistical calculations
)

// Duplicate error detection threshold
const (
	MinDuplicateErrorOccurrences = 5 // Minimum occurrences before flagging duplicate errors
)

// Default Kotlin-specific detector settings
const (
	DefaultDetectNonNullAssertions = true // Flag !! non-null assertion usage (Kotlin)
	DefaultDetectRunBlocking       = true // Flag runBlocking usage outside fun main (Kotlin)
)

// DefaultDiffContext is how many lines around a change --changed-lines
// still treats as changed.
const DefaultDiffContext = 3
