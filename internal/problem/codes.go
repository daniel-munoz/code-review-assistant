package problem

import "strings"

// Code identifies a kind of problem. Scripts and searches rely on the codes, so
// one never gets another meaning, and docs/errors.md explains each of them.
type Code string

// The command line.
const (
	UnknownName  Code = "CRA-E101" // Of a command or flag
	BadValue     Code = "CRA-E102" // Of a flag
	FlagConflict Code = "CRA-E103" // Flags that exclude or need each other
	PathNotFound Code = "CRA-E104"
	BadArguments Code = "CRA-E105" // Too many or too few
)

// The configuration.
const (
	ConfigFile    Code = "CRA-E201" // Can't be read
	ConfigSyntax  Code = "CRA-E202"
	ConfigSetting Code = "CRA-E203"
	BadPreset     Code = "CRA-E204"
	BadIgnoreList Code = "CRA-E205"
)

// The project and its git repository.
const (
	NoLanguage      Code = "CRA-E301"
	NoFiles         Code = "CRA-E302"
	UnknownProject  Code = "CRA-E303"
	NoProjects      Code = "CRA-E304"
	UnsupportedFile Code = "CRA-E305"
	NoGraph         Code = "CRA-E306" // Of the dependencies
	NoGit           Code = "CRA-E401"
	NoRepository    Code = "CRA-E402"
	UnknownRef      Code = "CRA-E403"
	NoMergeBase     Code = "CRA-E404"
	BadPatch        Code = "CRA-E405"
	SharedHooks     Code = "CRA-E406"
	NoCommits       Code = "CRA-E407"
)

// Files, tools, and what CRA has no advice for.
const (
	CantWrite   Code = "CRA-E501"
	NoHistory   Code = "CRA-E502" // The storage can't be opened
	MissingTool Code = "CRA-E503"
	NoTerminal  Code = "CRA-E504"
	FileExists  Code = "CRA-E505"
	CantRead    Code = "CRA-E506"
	CantWatch   Code = "CRA-E507"
	Unexpected  Code = "CRA-E900"
)

// Codes lists every code.
var Codes = []Code{
	UnknownName, BadValue, FlagConflict, PathNotFound, BadArguments,
	ConfigFile, ConfigSyntax, ConfigSetting, BadPreset, BadIgnoreList,
	NoLanguage, NoFiles, UnknownProject, NoProjects, UnsupportedFile, NoGraph,
	NoGit, NoRepository, UnknownRef, NoMergeBase, BadPatch, SharedHooks, NoCommits,
	CantWrite, NoHistory, MissingTool, NoTerminal, FileExists, CantRead, CantWatch,
	Unexpected,
}

const (
	repositoryURL = "https://github.com/daniel-munoz/code-review-assistant"
	issuesURL     = repositoryURL + "/issues"
)

// URL returns where the code is explained.
func (c Code) URL() string {
	return repositoryURL + "/blob/main/docs/errors.md#" + strings.ToLower(string(c))
}
