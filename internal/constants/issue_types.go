package constants

// DuplicateCode is the issue type of code that is in more than one place.
const DuplicateCode = "duplicate_code"

// BuiltinIssueTypes lists every issue type that CRA reports itself. Custom
// rules can't use these names, since a rule's name is its issue type.
var BuiltinIssueTypes = []string{
	"circular_dependency",
	"deep_nesting",
	DuplicateCode,
	"duplicate_error_handling",
	"high_churn",
	"high_complexity",
	"hotspot",
	"large_file",
	"long_function",
	"low_comment_ratio",
	"low_coverage",
	"low_maintainability",
	"magic_number",
	"non_null_assertion",
	"run_blocking",
	"too_many_external_deps",
	"too_many_imports",
	"too_many_parameters",
	"too_many_returns",
}
