# Code Review Assistant

![Version](https://img.shields.io/badge/version-1.7.0-blue)
![Go Version](https://img.shields.io/badge/go-1.24%2B-00ADD8)
![License](https://img.shields.io/badge/license-MIT-green)

**Status: Production Ready (v1.7)**

A comprehensive CLI tool that analyzes codebases to provide actionable insights about code quality, complexity, maintainability, test coverage, and dependencies. Supports **multiple programming languages** with automatic language detection. Track your code quality metrics over time with historical comparison and multiple output formats.

## Use It in Pull Requests

Add this as `.github/workflows/cra.yml`. CRA then checks the files that each pull request changes and shows what it finds as annotations on the diff:

```yaml
name: CRA
on: pull_request
permissions:
  contents: read
  security-events: write
jobs:
  analyze:
    runs-on: ubuntu-latest
    steps:
    - uses: actions/checkout@v6
    - uses: daniel-munoz/code-review-assistant@v1
      with:
        fail-on: warning   # or error (the default), or none to only report
```

The annotations need GitHub code scanning. In a repository without it, add `upload-sarif: 'false'` and read the results in the job summary. [GitHub Action](#github-action) has every input and more examples, and [Installation](#installation) is for the command line.

## Supported Languages

| Language | Parsing | Metrics | Anti-Patterns | Coverage | Dependencies |
|----------|---------|---------|---------------|----------|--------------|
| **Go** | Go AST | Full | Full | Yes | Yes |
| **Python** | tree-sitter | Full | Full | Yes (pytest-cov) | Yes |
| **JavaScript/TypeScript** | tree-sitter | Full | Full | Yes (Jest/Vitest) | Yes |
| **Kotlin** | tree-sitter | Full | Full | Yes (Kover/JaCoCo) | Yes |
| **Java** | tree-sitter | Full | Full | Yes (JaCoCo, with Gradle or Maven) | Yes |

## Features

### Multi-Language Support

- **Automatic Detection**: Detects project language from manifest files (`go.mod`, `pyproject.toml`, `requirements.txt`, `setup.py`, `package.json`, `tsconfig.json`, `build.gradle`, `build.gradle.kts`, `settings.gradle`, `settings.gradle.kts`, `pom.xml`)
- **Explicit Selection**: Use `--language` flag to specify language manually
- **Several Languages at Once**: `--language all` analyzes every language in a project and combines the results ([details](#several-languages-in-one-project))
- **Monorepos**: `--project all` finds the projects of a repository, analyzes each from its own directory and writes one report ([details](#several-projects-in-one-repository))
- **Extensible Architecture**: Language provider system makes adding new languages straightforward

### Code Metrics & Analysis

- **Lines of Code Analysis**: Detailed breakdown of total, code, comment, and blank lines
- **Function Metrics**: Count, average length, and 95th percentile tracking
- **Cyclomatic Complexity**: Complexity calculation with configurable thresholds
- **Maintainability Index**: Scores every function, file and package from 0 to 100 by size, complexity and comments ([details](#maintainability-index))
- **Large File Detection**: Identify files exceeding size thresholds
- **Long Function Detection**: Flag functions that may need refactoring
- **Code Churn**: Shows which files changed most in the git history, for their size ([details](#code-churn))
- **Hotspots**: Ranks the files that change often and are complex, with a recommendation for each ([details](#hotspots))
- **Duplicate Code**: Finds code that is in more than one place, also when names, strings or numbers differ ([details](#duplicate-code))
- **Refactoring Suggestions**: Says which lines to extract, which parameters to group and which conditions to invert, on request ([details](#refactoring-suggestions))
- **Custom Metrics**: Combines these numbers into your own with a formula, per file, package or project, with thresholds ([details](#custom-metrics))
- **Blame**: Shows who introduced and last changed each issue, on request ([details](#blame))
- **Author Metrics**: Shows what each author changed and who owns each file, on request, with or without names ([details](#author-metrics))

### Anti-Pattern Detection

Modular detector system identifies common code smells:
- **Too Many Parameters**: Flags functions with excessive parameters (default: >5)
- **Deep Nesting**: Detects excessive nesting depth (default: >4 levels)
- **Too Many Returns**: Identifies functions with multiple return statements (default: >3)
- **Magic Numbers**: Detects numeric literals that should be named constants
- **Duplicate Error Handling**: Identifies repetitive error patterns (Go)
- **Custom Rules**: Reports matches of your own regular expressions and tree-sitter queries (see [Custom Rules](#custom-rules))
- **Interactive Review**: Steps through the issues to fix, skip or ignore each one (see [Reviewing Issues](#reviewing-issues))

### Test Coverage Integration (Go)

- Automatic `go test -cover` execution for all packages
- Coverage percentage parsing and reporting
- Per-package coverage breakdown in verbose mode
- Low coverage warnings with configurable thresholds
- Graceful handling of packages without tests
- Configurable timeout for test execution

### Dependency Analysis

- Import categorization (stdlib, internal, external)
- Per-package dependency breakdown
- Circular dependency detection using DFS algorithm
- Too many imports warnings
- Too many external dependencies warnings
- Verbose mode shows full dependency lists

### Multiple Output Formats

- **Console**: Rich terminal output with tables and color-coded severity (default)
- **Markdown**: GitHub-flavored Markdown with tables and collapsible sections
- **JSON**: Structured JSON output for programmatic consumption and CI/CD integration
- **HTML**: Interactive dashboard with search, issue filters, sortable tables, charts, heatmaps, and dependency graphs
- File output capability for all formats
- Pretty-print option for JSON

### Persistent Storage & Historical Tracking

- **File Storage**: JSON-based storage in `~/.cra/history/` (default)
- **SQLite Storage**: Structured database storage with efficient querying
- Project isolation using path hashing
- Automatic Git metadata extraction (commit hash, branch)
- Configurable storage backend and path
- Project-specific or global storage modes

### Historical Comparison

- Compare current analysis with previous reports
- Metric deltas with percentage changes
- Trend detection (improving/worsening/stable)
- New and fixed issues tracking
- Configurable stable threshold (default: 5%)
- Visual indicators for trends
- Trends over the last stored runs, as a table, JSON, CSV or an HTML page (`trends`)
- Trends over past commits, with the commits that made the code worse (`trends --commits`)

### Watch Mode

- `--watch` keeps running and updates the report when you save a file ([details](#watch-mode-analyze-while-you-edit))
- Only the files that changed are analyzed again
- Optional desktop notification when an edit adds issues

### Flexible Configuration

- YAML configuration file support
- Built-in presets (`strict`, `standard`, `relaxed`) and custom preset files
- Environment variable overrides (CRA_ prefix)
- CLI flag overrides
- Configuration checks with line numbers and spelling suggestions (`config validate`)
- Exclude patterns with glob support
- Per-project or global configuration
- All thresholds and settings configurable

## Installation

Install the latest stable release:

```bash
go install github.com/daniel-munoz/code-review-assistant@v1.7.0
```

Or build from source:

```bash
git clone https://github.com/daniel-munoz/code-review-assistant.git
cd code-review-assistant
go build -o code-review-assistant
```

**Note**: Building requires CGO for tree-sitter support. Make sure you have a C compiler available.

### Shell Completion

`code-review-assistant completion <shell>` prints a script that completes commands, flags and flag values such as `--format` and `--language` when you press Tab. The binary must be on your `PATH`. Set it up once, then start a new shell:

**bash** (needs the `bash-completion` package, version 2):

```bash
mkdir -p ~/.local/share/bash-completion/completions
code-review-assistant completion bash > ~/.local/share/bash-completion/completions/code-review-assistant
```

**zsh**:

```zsh
mkdir -p ~/.zfunc
code-review-assistant completion zsh > ~/.zfunc/_code-review-assistant
```

Then add these lines to `~/.zshrc`. If it already runs `compinit`, only add the first one, above it:

```zsh
fpath=(~/.zfunc $fpath)
autoload -U compinit; compinit
```

**fish**:

```fish
mkdir -p ~/.config/fish/completions
code-review-assistant completion fish > ~/.config/fish/completions/code-review-assistant.fish
```

**PowerShell**: add this line to your profile (`$PROFILE`):

```powershell
code-review-assistant completion powershell | Out-String | Invoke-Expression
```

To try it in the current shell only, or to install it for all users, see `code-review-assistant completion <shell> --help`. Run the bash, zsh or fish command again after upgrading.

## Quick Start

### Analyze with Auto-Detection

The tool automatically detects the project language:

```bash
# Go project (detected via go.mod)
code-review-assistant analyze /path/to/go/project

# Python project (detected via requirements.txt, pyproject.toml, or setup.py)
code-review-assistant analyze /path/to/python/project

# JavaScript/TypeScript project (detected via package.json or tsconfig.json)
code-review-assistant analyze /path/to/js/project

# Java or Kotlin project (detected via Gradle build files or pom.xml, and the source files)
code-review-assistant analyze /path/to/java/project
```

### Explicit Language Selection

```bash
# Explicitly analyze as Go
code-review-assistant analyze . --language go

# Explicitly analyze as Python
code-review-assistant analyze . --language python

# Explicitly analyze as JavaScript/TypeScript
code-review-assistant analyze . --language javascript

# Explicitly analyze as Kotlin
code-review-assistant analyze . --language kotlin

# Explicitly analyze as Java
code-review-assistant analyze . --language java
```

### Several Languages in One Project

```bash
# Every supported language in the project, in one report
code-review-assistant analyze . --language all
```

Auto-detection picks one language. If the project root also has the manifest file of another one, a full run prints a note that suggests `--language all`.

- A language is included if the project has at least one source file for it. It needs no manifest file, so a `scripts/` directory with Python files counts, and so do test fixtures unless you exclude them. Files without a supported language, such as a Makefile, are ignored.
- The default excludes of a language apply only to its own files. Your own `exclude_patterns` apply to all of them, and so do directories with installed packages: `node_modules`, `.yarn`, a top-level `vendor`, `venv`, `.venv`, `site-packages`, `.tox` and `.gradle`.
- Averages are over all functions, and average coverage is over all packages with coverage results. Thresholds are the same for every language, and `--fail-on` looks at the issues of all of them.
- Languages are analyzed in parallel (one at a time with `--workers=1`), but their test suites run one after another. If coverage or dependency analysis fails for one language, a warning says so and the others still report.
- Test suites and dependency analysis start at the analyzed directory, so for a Go module in `backend/` with its own `go.mod`, use [`--project all`](#several-projects-in-one-repository).
- Console and Markdown reports add a table of the languages and group the issues by language. The HTML dashboard has a tab for each language. SARIF needs no change, since each result has a file.
- `--compare` and `trends` use the combined numbers, and say so when the runs cover different languages. `--dep-graph-format` needs a single language.

In JSON, the usual fields hold the combined results. Each file, issue, package and circular dependency has a `language`, and `result.languages` has the numbers of each one:

```json
{
  "total_files": 120,
  "issues": [{ "type": "long_function", "file": "web/app.ts", "language": "javascript" }],
  "languages": [
    {
      "language": "go",
      "display_name": "Go",
      "total_files": 80,
      "total_lines": 9000,
      "total_code_lines": 7000,
      "total_functions": 410,
      "issue_count": 12,
      "metrics": { "average_complexity": 3.1 },
      "coverage": { "average_coverage": 81.5, "low_coverage_count": 2 },
      "dependencies": { "total_packages": 14, "circular_dependency_count": 0 }
    }
  ]
}
```

The example leaves out some fields: `metrics` has the same ones as the combined `metrics`. `coverage` and `dependencies` are absent for a language without results. None of these fields appear without `--language all` or `--project all`.

### Several Projects in One Repository

```bash
# Every project in the repository, in one report
code-review-assistant analyze . --project all

# A normal report on one project, in any format
code-review-assistant analyze . --project services/api
```

Each project is analyzed from its own directory, so its tests, coverage and dependencies are the same as in a run inside it. `project: all` in the config file does the same as the flag.

**Finding projects.** A project is a directory with a `go.mod`, `package.json`, `pyproject.toml`, `setup.py`, `requirements.txt`, `pom.xml` or Gradle build file, and at least one source file. Its name is its path, such as `services/api`, or `.` for the root.

- A file belongs to the closest project above it. The modules of one Gradle or Maven build are one project. A `tsconfig.json` alone doesn't make a project.
- Hidden and excluded directories are skipped, and so are `node_modules` and the like.
- Source files outside every project are left out, and a note says how many there are.
- Each project is analyzed in the language of its first manifest file. `--language all` runs every language in every project.

**Listing projects.** With a `projects` list in the config file, those are the projects and nothing is detected:

```yaml
project: all
projects:
  - name: billing
    path: services/billing
    shared: [libs/common]
  - path: services/worker
    language: python
    exclude_patterns: ["migrations/**"]
    analysis:
      complexity_threshold: 15
```

| Key | Required | Meaning |
|---|---|---|
| `path` | yes | Directory of the project, relative to the analyzed one |
| `name` | no | Name for `--project` and reports. Default: the path |
| `language` | no | As in the `language` setting. Default: detected |
| `shared` | no | Directories whose files belong to this project too |
| `exclude_patterns` | no | More patterns to skip, relative to the project |
| `analysis` | no | Settings of the main `analysis` section for this project only, except `exclude_patterns`, `workers`, the [duplicate code](#duplicate-code) settings, the [churn](#code-churn) settings other than `churn_threshold`, the [hotspot](#hotspots) settings other than `hotspot_threshold`, `suggestions`, `include_blame`, `include_authors` and `anonymize_authors` |

- Files in a `shared` directory are checked with the limits of each project that lists it. Totals count them once, and so does the list of issues. An issue that only one project's limits flag belongs to that project only.
- Command-line flags win over the settings of a project. `analysis.exclude_patterns` applies to every project, relative to the analyzed directory.

**Running.**

- Projects are analyzed in parallel, but their test suites run one after another. If coverage or dependency analysis fails for one project, a warning says so and the others still report.
- The [diff modes](#diff-mode-analyze-only-what-changed) send each changed file to the projects it belongs to. `--fail-on` looks at the issues of all of them.
- `--save-report` and `--compare` keep the combined runs under the analyzed directory, and the runs of one project under the project's directory. A warning says when two compared runs cover different projects.
- Console and Markdown reports add a table of the projects and group the issues by project. The HTML dashboard has a project menu. SARIF needs no change.

**Limits.** Dependencies between projects are not analyzed. Shared directories have no coverage or dependencies of their own. JavaScript coverage needs Jest or Vitest in the `package.json` of the project itself. `--dep-graph-format` needs a single project. Presets and custom rules are the same for every project.

In JSON, the usual fields hold the combined results. Each file and issue has a list of `projects`, each package and circular dependency has one `project`, and `result.projects` has the numbers of each one. The [`language` fields](#several-languages-in-one-project) are there too:

```json
{
  "total_files": 40,
  "issues": [{ "type": "long_function", "file": "libs/common/util.go", "language": "go", "projects": ["billing", "ledger"] }],
  "projects": [
    {
      "name": "billing",
      "path": "services/billing",
      "languages": ["go"],
      "total_files": 22,
      "total_lines": 3100,
      "total_code_lines": 2500,
      "total_functions": 140,
      "issue_count": 5,
      "metrics": { "average_complexity": 2.8 },
      "coverage": { "average_coverage": 74.2, "low_coverage_count": 1 },
      "dependencies": { "total_packages": 6, "circular_dependency_count": 0 }
    }
  ]
}
```

A shared file counts in each of its projects, so their numbers can add up to more than the totals. None of these fields appear without `--project all`.

### Output Formats

```bash
# Console output (default)
code-review-assistant analyze .

# The same report as a text file
code-review-assistant analyze . --output-file report.txt

# Markdown report
code-review-assistant analyze . --format markdown --output-file report.md

# JSON for CI/CD
code-review-assistant analyze . --format json --output-file report.json

# Interactive HTML dashboard
code-review-assistant analyze . --format html --output-file dashboard.html

# SARIF for GitHub code scanning and reviewdog
code-review-assistant analyze . --format sarif --output-file cra.sarif

# Only the dependency graph, for Graphviz or as an image
code-review-assistant analyze . --dep-graph-format dot --output-file deps.dot
code-review-assistant analyze . --dep-graph-format svg --output-file deps.svg
```

### Historical Tracking

```bash
# Save and compare with previous analysis
code-review-assistant analyze . --save-report --compare

# Show how the metrics changed over the last 10 stored runs
code-review-assistant trends . --last 10

# Analyze the last 50 commits, and list those that made the code worse
code-review-assistant trends . --commits 50
```

### Diff Mode: Analyze Only What Changed

```bash
# Files staged for commit (see Git Hooks to run this on every commit)
code-review-assistant analyze . --staged

# Files changed since a ref (its commits plus your uncommitted edits)
code-review-assistant analyze . --since=HEAD~1

# Files changed on this branch since it diverged from main (PRs / CI)
code-review-assistant analyze . --branch=main --format json

# Files changed by a patch file that is already applied
code-review-assistant analyze . --diff-file=patch.diff

# Only issues in the changed code, not in the rest of the changed files
code-review-assistant analyze . --branch=main --changed-lines
```

- Only changed files that the language analyzes (matching extension, not excluded) are parsed, and only their issues are reported. JSON output includes a `scope` object (`mode`, `ref`, `base`, `files`).
- Coverage and dependency analysis are project-wide, so they're skipped in diff mode. Add `--with-coverage` or `--with-deps` to include them (`--with-deps` parses the whole project). The same goes for [duplicate code](#duplicate-code) and `--with-duplicates`.
- With `--with-deps` and `--with-coverage`, issues about too many imports, too many external dependencies or low coverage are only about packages with a changed file. Circular dependencies are reported wherever they are, because a change can close a cycle anywhere. The figures in the report cover the whole project.
- Diff runs are never saved or compared: `--save-report` and `--compare` can't be combined with a diff flag.
- `--staged` analyzes the staged content, not the files on disk, so unstaged edits and untracked files have no effect. The exception is `--with-coverage`, which runs the tests on disk.
- `--diff-file` reads a unified diff (`git diff` or `diff -u`) with paths relative to the repository root or to the analyzed path. The files on disk must already have the patch applied; CRA exits with 3 if they don't match it, or if the paths fit both places.
- Untracked files aren't included (git doesn't list them until they're added).
- In CI, `--branch` needs the history back to the merge-base. With `actions/checkout`, set `fetch-depth: 0`.

#### Changed Lines Only

Add `--changed-lines` to any diff flag to leave out issues the change didn't touch. The report then says, for example, `2 issues in changed code (9 total in changed files)`, and `--fail-on` and every output format, SARIF included, see only the reported issues.

| Issue about | Reported when |
|-------------|---------------|
| A line (`magic_number`, `non_null_assertion`, `run_blocking`) | A changed line is at most `--diff-context` lines away (default: 3) |
| A function (`long_function`, `high_complexity`, `deep_nesting`, `too_many_parameters`, `too_many_returns`, `duplicate_error_handling`, `low_maintainability`) | A changed line is inside the function, even if the function was already over the limit |
| Duplicate code (`duplicate_code`) | A changed line is inside one of the copies |
| A file (`large_file`) | The file has a changed line |
| A package (`too_many_imports`, `too_many_external_deps`, `low_coverage`) | The package has a changed file. Not included in the two counts |
| The project (comment ratio, circular dependencies) | Always, but not included in the two counts |

- Changed lines are the added and modified ones. Deleting lines, or only renaming a file, reports nothing.
- A file that git treats as binary (for example `-diff` in `.gitattributes`) counts as changed throughout.
- JSON output adds `scope.lines`: `context`, `changed` (line ranges by file), `issues` and `total_issues`. Issues about a function or duplicate code have an `end_line`, with or without a diff flag.

### Watch Mode: Analyze While You Edit

```bash
code-review-assistant analyze . --watch                    # stop with Ctrl+C
code-review-assistant analyze . --watch --branch=main      # only what changed on this branch
code-review-assistant analyze . --watch --notify --fail-on=error
code-review-assistant analyze . --watch --format html --output-file dashboard.html
```

The first run starts at once. After that, saving, adding, moving or deleting a source file starts another run, once no file has changed for half a second (`--debounce`). Each run writes the whole report again and ends with a line such as:

```
[14:03:05] 45 issues (2 new, 1 fixed). Analyzed 1 of 132 files in 0.1s. Waiting for changes. Press Ctrl+C to stop.
```

- Files that didn't change since the last run are not analyzed again, but the report still covers all of them. This is kept in memory only, so the first run is always a full one.
- An issue that only moved to another line is neither new nor fixed.
- **Watched files** are the ones that the run analyzes, plus manifest files such as `go.mod` and `package.json`. Excluded files and directories are ignored, and so are `.git` and installed packages such as `node_modules`.
- **Coverage** is left out, even if the config file enables it, because it runs the whole test suite. Add `--enable-coverage` to run it after every change.
- Runs are not saved or compared: `--save-report` and `--compare` can't be combined with `--watch`. Neither can `--staged` and `--diff-file`.
- In a terminal, the screen is cleared before each run. `--no-clear` keeps the earlier reports.
- `--notify` shows a desktop notification when a change adds issues at or above `--fail-on`, or warnings and errors without it. It uses `notify-send` on Linux, `osascript` on macOS and PowerShell on Windows.
- Ctrl+C lets a run that has started finish, and exits with 0 whatever `--fail-on` says. Press it twice to stop at once.
- Changes to `.cra-ignore` in the watched directories count at once. Restart after changing the CRA configuration, or after adding a project to a repository that you watch with `--project all`.
- Network drives and some container or virtual machine mounts don't report changes, so watching doesn't work there. On Linux, a very large project can need a higher `fs.inotify.max_user_watches`.

### Reviewing Issues

`review` analyzes the project and shows its issues one at a time, errors first:

```bash
code-review-assistant review                    # the whole project
code-review-assistant review . --branch=main    # only what your branch changed
```

```
Issue 5 of 146   warning   long_function
internal/analyzer/analyzer.go:412   *MetricsAnalyzer.analyzeCoverage
Function exceeds length threshold · Lines: 53 (threshold: 50)

   410 |
   411 | // analyzeCoverage processes coverage results and creates a coverage report
 > 412 | func (ma *MetricsAnalyzer) analyzeCoverage(coverageResults []*coverage.Packag
   413 |     report := &CoverageReport{

[f]ix  [s]kip  [i]gnore  [I]gnore all of this type  [g]o to  [q]uit
```

| Key | What it does |
|-----|--------------|
| `f` | Opens the file at that line in the editor that git uses, and analyzes the project again when you close it. An issue that is gone counts as fixed |
| `s` | Goes to the next issue. Nothing is saved, so the next review shows it again |
| `i` | Ignores this issue from now on |
| `I` | Ignores every issue of this type in the project, also future ones, after asking |
| `g` | Goes to an issue by its number |
| `q`, Ctrl+C | Stops, and shows how many issues were fixed, skipped and ignored |

- CRA doesn't change your code: `f` only opens the editor. An editor that CRA doesn't know opens the file without going to the line.
- Coverage is off, because the tests would run again after every fix. `--enable-coverage` turns it on.
- With `analysis.suggestions: true`, issues about functions also show how to refactor them. See [Refactoring Suggestions](#refactoring-suggestions).
- With `analysis.include_blame: true`, each issue also shows who introduced it and who last changed the code. See [Blame](#blame).
- `review` needs a terminal. Set `NO_COLOR` to turn off its colors.

#### Ignored Issues

Ignored issues are saved in `.cra-ignore`, a YAML file that you can also edit. Commit it, so that everyone on the project and CI ignore the same issues:

```yaml
ignore:
  - type: long_function
    file: internal/analyzer/analyzer.go
    function: '*MetricsAnalyzer.analyzeCoverage'
  - type: magic_number
    file: cmd/init.go
    function: runInit
    code: if err := os.MkdirAll(craDir, 0755); err != nil {
  - type: too_many_returns   # every issue of this type
```

An entry covers the issues that match all the fields it has. Only `type` is required:

| Field | Matches |
|-------|---------|
| `type` | The issue type, or the name of a custom rule |
| `file` | The file, relative to the directory of `.cra-ignore`, with `/` |
| `function` | The function, as reports show it |
| `code` | The text of the line. Differences in spacing don't count, and only the first 200 characters do |
| `message` | The message of an issue without a file, such as one about a package |
| `project`, `language` | The project or language of an issue without a file, in a run over several |

- **Location**: CRA uses the nearest `.cra-ignore` in the analyzed directory or the ones above it, up to the root of the git repository. `review` creates it at that root, or in the analyzed directory outside git.
- **Reports**: `analyze` leaves ignored issues out of every format, the issue count and `--fail-on`. Console, Markdown and HTML reports say how many there are, and JSON has the number in `ignored_issues` (absent if 0). `--no-ignore` reports everything.
- **After edits**, ignored issues are still recognized, because entries don't have line numbers. An issue comes back when its file or function is renamed, or its line changes. An ignored function stays ignored when it grows.
- **Identical lines** in one function are ignored together.
- **History**: `--compare` doesn't list a newly ignored issue as fixed, but the issue count goes down there and in `trends`. `trends --commits` applies the file of today to every commit.
- To see an issue again, delete its entry. A mistake in the file, such as an unknown field, stops the run with an error.

### Git Hooks

`install-hooks` adds git hooks that run CRA on what you commit and push:

```bash
code-review-assistant install-hooks                     # pre-commit and pre-push
code-review-assistant install-hooks --hook=pre-commit   # only one of them
code-review-assistant install-hooks --fail-on=warning   # block on warnings too
code-review-assistant install-hooks ./backend           # analyze a subdirectory
```

| Hook | Checks |
|------|--------|
| `pre-commit` | The staged content of the staged files |
| `pre-push` | Files changed since the remote's version of the branch. A new branch is compared with the remote's default branch, and the whole project is checked if there is nothing to compare with |

- Both also look for circular dependencies in the whole project, and skip coverage. They print only warnings and errors.
- Errors block; warnings are shown but don't. Only circular dependencies are errors today, so use `--fail-on=warning` to block on the per-file checks.
- A hook also blocks if CRA can't run, for example because of an invalid config file.
- To skip a hook once, use `git commit --no-verify` or `git push --no-verify`.
- `pre-push` reads the files on disk, so uncommitted edits count too. It skips tags, and branches that aren't checked out.
- Hooks go where git looks for them, including `core.hooksPath`. A different hook that is already there is kept unless you pass `--force`, which is also needed if `core.hooksPath` is outside the repository.
- To change a setting, run the command again with `--force`, or edit the top of the installed script. The scripts ([`pre-commit`](internal/hooks/pre-commit), [`pre-push`](internal/hooks/pre-push)) also work if you copy them into place yourself. They need bash, which Git for Windows includes.

#### pre-commit Framework

With [pre-commit](https://pre-commit.com) 3.2 or later, add this to `.pre-commit-config.yaml`:

```yaml
repos:
- repo: https://github.com/daniel-munoz/code-review-assistant
  rev: v1.7.0
  hooks:
  - id: cra           # staged files
  - id: cra-pre-push  # needs: pre-commit install --hook-type pre-push
```

- pre-commit builds CRA from source, so it needs a C compiler. It downloads Go if you don't have it.
- To change the options, set `args`, which replaces the default `[--fail-on=error]`. For example, `args: [backend, --fail-on=warning]` analyzes a subdirectory and blocks on warnings.
- pre-commit hides the output of hooks that pass. Set `verbose: true` on the hook to see warnings that don't block; it prints the full report.

### Maintainability Index

Every run gives each function a score from 0 to 100 for how easy it is to maintain. Higher is better.

```bash
code-review-assistant analyze .                            # report functions below 65
code-review-assistant analyze . --min-maintainability 75   # be stricter
code-review-assistant analyze . --min-maintainability 0    # show the scores, but report nothing
```

| Category | Index |
|---|---|
| high | above 85 |
| medium | 65 to 85 |
| low | below 65 |

The score is the maintainability index with comments, cut off at 0 and 100:

```
171 - 5.2 × ln(volume) - 0.23 × complexity - 16.2 × ln(lines) + 50 × sin(√(2.4 × comments))
```

- **Volume** is the Halstead volume: the number of tokens, times the base-2 logarithm of how many different ones there are. A pair of brackets is one token.
- **Complexity** and **lines** are the cyclomatic complexity and the length that CRA reports for the function.
- **Comments** is the share of the function's lines that have a comment, from 0 to 1. Comments above the function don't count. A Python docstring doesn't either, and its lines are left out of the length.

For example, a function with a volume of 1,000, a complexity of 12, 60 lines and no comments scores 171 - 35.9 - 2.8 - 66.3 = 66.0, which is medium. With a comment on 6 of the 60 lines it gets 23.5 more and scores 89.5, which is high. The index only counts comments, so it can't tell whether they help. Many short functions score 100.

- A file has the average of its functions, a package (a directory) the average of its files, and the project the average of all files. Files without functions have no score.
- Console, Markdown and HTML reports show the score of the project, how many functions each category has, and the 10 functions with the lowest scores that aren't high. The HTML report also lists every package and file. The other two do with `--verbose`.
- A function below `analysis.min_maintainability` (default: 65) is a `low_maintainability` issue. Its severity is `warning`, so `--fail-on=warning` fails on it and `--fail-on=error` doesn't. The setting doesn't change the categories.
- Diff runs, `--quick` and `--watch` have the scores too, over the files that they analyze. `--compare` and `trends` don't compare them.
- With `--language all` and `--project all`, the average is over all files together. A project can have a `min_maintainability` of its own.

In JSON, each function has `HalsteadVolume` and `Maintainability`, each file has its score, and `result.maintainability` has the rest:

```json
{
  "files": [{
    "path": "internal/app.go",
    "metrics": { "Functions": [{ "Name": "Run", "HalsteadVolume": 1757.9, "Maintainability": 68.5 }] },
    "maintainability": 95.6
  }],
  "maintainability": {
    "score": 96.8,
    "category": "high",
    "functions": { "high": 1424, "medium": 123, "low": 0 },
    "lowest_functions": [{
      "file": "internal/app.go", "function": "Run", "line": 89, "score": 68.5, "category": "medium",
      "complexity": 7, "lines": 46, "halstead_volume": 1757.9
    }],
    "packages": [{ "path": "internal", "score": 93.6, "category": "high", "files": 9 }]
  }
}
```

`maintainability` is absent for a file, or a run, without functions.

### Code Churn

A full run in a git repository measures how much each analyzed file changed in the last 90 days. Files that keep changing are often the ones where bugs and unclear design hide.

```bash
code-review-assistant analyze .                            # last 90 days
code-review-assistant analyze . --churn-days 365           # last year
code-review-assistant analyze . --churn-days 0 --churn-max-commits 200   # last 200 commits
code-review-assistant analyze . --enable-churn=false       # leave it out
```

- **Churn** is the lines added plus the lines removed, as a percentage of the lines that the file has now. A 100-line file with 200 lines added and 50 removed has 250%. A new file starts at about 100%.
- Every format has it. Console, Markdown and HTML reports list the 10 files with the highest churn, with their commits and lines. SARIF has only the issues.
- A file above `analysis.churn_threshold` (default: 300%) that at least 3 commits changed is a `high_churn` issue. Its severity is `info`, so it never makes `--fail-on` fail a build.
- `analysis.churn_exclude_patterns` leaves files out of churn only, relative to the analyzed directory. By default those are migrations and generated files. Files that `exclude_patterns` skips are not measured either.
- A renamed file keeps its history. Merge commits and uncommitted changes don't count. In a subdirectory, only the commits that touch it do.
- Diff runs, `--quick` and `--dep-graph-format` leave churn out, and so does a directory that isn't in a git repository.
- A shallow clone lacks the older commits. CRA then measures what is there and prints a note. In CI, fetch the full history: with `actions/checkout`, set `fetch-depth: 0`.
- With `--project all`, every project is measured over the same commits, and can have a `churn_threshold` of its own.

In JSON, each file has its numbers and `result.churn` has the totals. They are absent when churn was not measured, and a file without changes has zeros:

```json
{
  "files": [{ "path": "internal/app.go", "churn": { "commits": 9, "lines_added": 310, "lines_removed": 140, "churn_percent": 187.5 } }],
  "churn": {
    "days": 90,
    "commits": 64,
    "files_changed": 31,
    "lines_added": 4200,
    "lines_removed": 1900,
    "top_files": [{ "path": "internal/app.go", "commits": 9, "lines_added": 310, "lines_removed": 140, "churn_percent": 187.5 }]
  }
}
```

`max_commits` is there if you set a limit, and `shallow_clone` is `true` if commits are missing.

### Hotspots

A hotspot is a file that changes often and is complex, so it's a good place to start improving. The idea comes from Adam Tornhill's book *Your Code as a Crime Scene*. A full run finds them whenever it measures [churn](#code-churn), over the same commits and files.

```bash
code-review-assistant analyze .                            # list the 10 files with the highest scores
code-review-assistant analyze . --hotspot-count 25         # list more
code-review-assistant analyze . --hotspot-threshold 70     # report fewer as issues
```

- **Score**: the commits that changed a file and the complexity of all its functions together, each as a part of the highest one in the run, multiplied. It is the geometric mean of the two, from 0 to 100. With at most 10 commits and a complexity of at most 200, a file with 5 commits and a complexity of 100 scores 50. A file needs both: a complex file that nobody touches scores 0, and a simple one that changes a lot stays low.
- **Commits, not lines**: the churn section compares files by changed lines for their size. Here that would hide large files, which are often the worst hotspots.
- **Weights**: raise `analysis.hotspot_churn_weight` or `analysis.hotspot_complexity_weight` to make one of the two count more. Only the ratio matters.
- Console, Markdown and HTML reports list the hotspots with their score, both ranks and a recommendation. The HTML report also has a chart of all files that changed. SARIF has only the issues.
- A file is a `hotspot` issue if its score is above `analysis.hotspot_threshold` (default: 50), at least 3 commits changed it, and it has a function over `complexity_threshold`. Its severity is `info`, so it never makes `--fail-on` fail a build.
- Scores compare the files of one run. They can change when other files do, and the top file can still score 100 after you improve it.
- With `--language all` and `--project all`, all files are ranked together. A project can have a `hotspot_threshold` of its own.

In JSON, each file has its score and `result.hotspots` has the list. Both are absent when churn was not measured:

```json
{
  "files": [{ "path": "internal/app.go", "hotspot": { "score": 73.5, "churn_rank": 2, "complexity_rank": 1, "complexity": 84 } }],
  "hotspots": {
    "churn_weight": 1,
    "complexity_weight": 1,
    "files_ranked": 57,
    "top_files": [{
      "path": "internal/app.go", "score": 73.5, "churn_rank": 2, "complexity_rank": 1, "complexity": 84, "commits": 9,
      "recommendation": "Split up App.Run (complexity 21, limit 10)."
    }]
  }
}
```

### Duplicate Code

A full run finds code that is in more than one place, also when the copies use other names. It works in every supported language.

```bash
code-review-assistant analyze .                                                  # 5 lines and 50 tokens or more
code-review-assistant analyze . --duplicate-min-lines 10 --duplicate-min-tokens 100   # only larger ones
code-review-assistant analyze . --branch=main --with-duplicates                  # what this branch copied
code-review-assistant analyze . --enable-duplicates=false                        # leave it out
```

```
DUPLICATE CODE
------------------------------------------------------------
6.3% of the code lines are duplicated (1,512 of 24,060), in 58 groups

1. similar, 108 lines, 2 places
   internal/language/javascript/detectors.go:82-189
   internal/language/python/detectors.go:71-178
```

- **What counts**: statements in a row with the same structure, at least `analysis.duplicate_min_lines` lines (default: 5) and `analysis.duplicate_min_tokens` tokens (default: 50) in each place. A token is a name, an operator, a bracket and so on. Comments, blank lines, formatting and imports don't count.
- **Kind**: `exact` copies differ only in comments and formatting. `similar` ones have other strings, numbers or names. Names have to differ in the same way in the whole copy: with `a` in place of `x` once, it has to be `a` everywhere.
- **What it doesn't find**: a copy with a statement added in the middle shows up as two shorter duplicates, if each is long enough. Statements in another order are not found.
- **Percentage**: the code lines in any copy, the first one included, as a part of all code lines. Test files are left out by the default exclude patterns.
- Console, Markdown and HTML reports show the percentage and the 10 largest groups. JSON has all of them. A smaller group inside a larger one is listed only if it has a place that the larger one doesn't have.
- Each group is one `duplicate_code` issue at its first place, which names the others. Its severity is `info`, so it never makes `--fail-on` fail a build. SARIF has the other places as related locations.
- **Diff runs** don't look for duplicates, unless you add `--with-duplicates`. That compares the changed files with the whole project, and reports the groups with a place in the changed code, at that place. The percentage is then over the changed files. `--quick` and `trends --commits` never look for them, and `--watch` reads only changed files again.
- With `--language all`, each language is compared with itself. With `--project all`, the projects are compared with each other too, so the settings are the same for all of them. A file that they share counts once.
- To [ignore](#ignored-issues) a group, name the file, the function and the first line of any of its copies. New copies of that code are then ignored too. The percentage still includes ignored code.

In JSON, each file has its `duplicated_lines`, each issue has the other places in `related`, and `result.duplicates` has the groups:

```json
{
  "duplicates": {
    "min_lines": 5,
    "min_tokens": 50,
    "duplicated_lines": 1512,
    "code_lines": 24060,
    "percent": 6.3,
    "groups": [{
      "kind": "similar",
      "lines": 108,
      "tokens": 593,
      "places": [
        { "file": "internal/language/javascript/detectors.go", "line": 82, "end_line": 189 },
        { "file": "internal/language/python/detectors.go", "line": 71, "end_line": 178 }
      ]
    }]
  }
}
```

A place inside a function has its name in `function`, and one in a run with `--project all` has its `projects`.

### Refactoring Suggestions

With `--suggestions`, an issue about the length, complexity, nesting or parameters of a function also says how to refactor it. It works in every supported language, and CRA never changes your code.

```bash
code-review-assistant analyze . --suggestions
code-review-assistant analyze . --suggestions --branch=main   # only for the files that this branch changed
```

```
⚠️  [WARNING] Function has high cyclomatic complexity
  File: shop.go:3
  Function: *Store.Import
  Complexity: 12 (threshold: 10)
  Suggestion: Extract Method, lines 14-23
    The new function takes row and returns price and currency.
    Why: it leaves *Store.Import with 26 lines and a complexity of 10.
```

| Suggestion | For | What to do |
|------------|-----|------------|
| **Extract Method** (`extract_method`) | Too long or too complex | Move the lines into a function of their own, with the given parameters and results |
| **Split Function** (`split_function`) | Too long or too complex, and one new function isn't enough | The same with two or three parts, which don't overlap |
| **Introduce Parameter Object** (`introduce_parameter_object`) | Too many parameters | Put the parameters that belong together in one struct, class or object |
| **Replace Nested Conditional with Guard Clauses** (`guard_clauses`) | Too deeply nested | Invert the condition and return or continue early, so that the code in it moves one level out |

There is only a suggestion if something fits:

- **Lines to extract** are statements in a row, at least 5 lines. The new function has to be within your limits for length and complexity, with at most 4 parameters and one result, or two in Go. A Go error that the lines return comes on top. CRA leaves out lines that can't move without changing what the code does, such as those with a `break` for a loop around them, a `defer` that would run too early, or a variable that a closure changes. If the function has to return right after the lines, the suggestion says so. Of what is left it prefers lines that divide the function evenly, pass few variables and are a paragraph of the code.
- **Parameters** belong together if another function in the project takes at least three of them too, with the same names and types, or else if at least three names have a word in common, as in `startX`, `startY` and `startTime`. In a diff run, only functions in the changed files are compared.
- **Conditions** are those of an `if` without `else` that has the rest of the function, or of a loop, in it.
- A function that is both too long and too complex has the suggestion once, in the issue about its complexity. If it only makes the function shorter, it is in the issue about the length.
- CRA reads the syntax and doesn't know types or what the code means. Look at a suggestion before you follow it, and run your tests afterwards. The sizes that it gives are estimates, because the call of the new function can take more than one line.
- The number and severity of issues stay the same, and so does what `--fail-on` does. `analysis.suggestions: true` turns suggestions on for every run, and for [`review`](#reviewing-issues).

In JSON, each issue with a suggestion has it in `suggestions`:

```json
{
  "type": "high_complexity",
  "file": "shop.go",
  "line": 3,
  "suggestions": [{
    "type": "extract_method",
    "name": "Extract Method",
    "message": "The new function takes row and returns price and currency.",
    "reason": "It leaves *Store.Import with 26 lines and a complexity of 10.",
    "regions": [{ "line": 14, "end_line": 23, "inputs": ["row"], "outputs": ["price", "currency"] }]
  }]
}
```

`introduce_parameter_object` also has the names in `parameters`, and the other functions that take them in `related`.

### Blame

With `--include-blame`, each issue shows the commit that introduced it and the one that last changed the code, with author and date. They come from `git blame`.

```bash
code-review-assistant analyze . --include-blame
code-review-assistant analyze . --include-blame --branch=main --changed-lines   # only what this branch changed
```

```
⚠️  [WARNING] Function exceeds complexity threshold
  File: internal/app.go:42
  Function: Run
  Complexity: 14 (threshold: 10)
  Introduced: 3f9c2ab by Ana Núñez on 2026-03-01
  Last changed: 81d04e7 by Luis Vega on 2026-11-20
```

- **Introduced** is the commit that wrote most of the lines that the issue is about: a line, a function or a whole file. For too many parameters, it is the first line of the function. This is a best guess. A function that grew over many commits has no single one that made it too long, and blame knows only who wrote the lines that are there now.
- **Last changed** is the latest commit that changed any of those lines. Code that isn't committed shows as not committed yet.
- **Issues by Author** counts the issues by the author of the commit that introduced them. Console and Markdown reports list the first 10 authors. In the HTML report, a name links to the author's issues, and there is a filter for it.
- Changes of whitespace don't count. Renamed files keep their history, and so do lines that a commit moved from one file to another.
- One person with several names or addresses counts as one if the repository has a [`.mailmap`](https://git-scm.com/docs/gitmailmap). To skip commits that only reformat code, list them in a file and set git's `blame.ignoreRevsFile`.
- It works with every kind of run, also with `--quick` and the diff flags. Only `--dep-graph-format` ignores it.
- [Ignored issues](#ignored-issues) are left out here too, so they don't count for their author. `--no-ignore` brings them back.
- Git runs once for each file with issues, several at a time. That adds little to a run that measures coverage, but it can take longer than everything else in one that doesn't.
- In a shallow clone, issues older than the clone have an unknown author, and CRA prints a note. In CI, fetch the full history: with `actions/checkout`, set `fetch-depth: 0`.
- Reports with blame contain people's names, also the ones that `--save-report` stores. That is why it is off by default. `analysis.include_blame: true` turns it on for every run, and then [`review`](#reviewing-issues) shows the commits of each issue as well.

In JSON, each issue has its commits and `result.blame` has the authors. In SARIF, each result has the same `blame` in its `properties`:

```json
{
  "issues": [{
    "type": "high_complexity", "file": "internal/app.go", "line": 42,
    "blame": {
      "introduced": { "commit": "3f9c2ab...", "author": "Ana Núñez", "date": "2026-03-01T10:12:00+01:00" },
      "last_changed": { "commit": "81d04e7...", "author": "Luis Vega", "date": "2026-11-20T17:40:00Z" }
    }
  }],
  "blame": {
    "authors": [{ "author": "Ana Núñez", "issues": 12, "errors": 0, "warnings": 5, "info": 7 }],
    "uncommitted_issues": 2,
    "unknown_issues": 1
  }
}
```

A change that isn't committed is `{ "uncommitted": true }`. `introduced` or the whole `blame` is absent when the history doesn't tell.

### Author Metrics

With `--include-authors`, the report shows what each author did to the analyzed files, and who owns each file. The numbers come from `git log` and `git blame`.

```bash
code-review-assistant analyze . --include-authors
code-review-assistant analyze . --include-authors --anonymize-authors   # numbers instead of names
```

```
AUTHORS (3)
------------------------------------------------------------
   AUTHOR     COMMITS  30D  90D  365D  ADDED   REMOVED  FILES  OWNS   AVG COMPLEXITY
-------------+--------+----+----+-----+-------+--------+------+------+---------------
  Ana Núñez   210      12   40   180   24,310  9,120    160    61.0%  3.4
  Luis Vega   88       0    9    88    9,870   2,410    74     31.0%  4.1
  Mei Tanaka  12       0    0    5     940     120      9      8.0%   2.8

Active authors: 1 in the last 30 days, 2 in 90, 3 in 365
```

- **Commits, added, removed and files** cover the whole history, without merges. **30d, 90d and 365d** are the commits of those last days; JSON has all four numbers for each period. Only changes to files in the report count, so a lockfile makes nobody a top contributor, and neither does work on files that were deleted since. Renamed files keep their history.
- **Owns** is the share of the current lines that the author last changed. As in [Blame](#blame), changes of whitespace don't count and moved lines keep their author. Lines that aren't committed belong to nobody.
- **Avg complexity** is over the functions where the author wrote more of the current lines than anyone else.
- Console and Markdown reports list the first 10 authors, and the owners of each file with `--verbose`. The HTML report has every author and file. `Co-authored-by` lines don't count.
- **One person, several addresses**: identities are the same person if they share an email address, or a name of at least two words. Case doesn't matter, and both forms of GitHub's private addresses count as one. The latest name is shown. If two people have the same full name, give them different ones in a [`.mailmap`](https://git-scm.com/docs/gitmailmap).
- Author metrics never create issues, and `--compare` and `trends` don't show them. With `--language all` and `--project all`, authors are counted once over all files.
- `--quick`, the diff flags and `--dep-graph-format` leave them out, and CRA prints a note.
- Git runs once for each analyzed file, several at a time. On CRA's own repository, with about 200 files, that takes about 2 seconds. With `--watch`, only changed files are read again until there is a new commit.
- In a shallow clone, older commits are missing and older lines have no owner, and CRA prints a note. In CI, fetch the full history: with `actions/checkout`, set `fetch-depth: 0`.

**Privacy.** Author metrics are off by default, and no report shows an email address. `--anonymize-authors` replaces names with "Author 1", "Author 2" and so on, numbered by first commit, so the numbers stay the same as the history grows. They can differ in a shallow clone. It works for [`--include-blame`](#blame) too, and leaves out its commit hashes, since a hash leads to the name. Reports stored with `--save-report` have only the numbers as well. Anyone who has the repository can still work out who is who. [`trends --commits`](#trends-over-past-commits) always shows the authors of commits.

In JSON, each file has its `owners` and `result.authors` has the authors. In SARIF, the same `authors` are in the `properties` of the run:

```json
{
  "files": [{ "path": "internal/app.go", "owners": [{ "author": "Ana Núñez", "lines": 180, "percent": 72 }] }],
  "authors": {
    "active": { "30": 1, "90": 2, "365": 3 },
    "authors": [{
      "author": "Ana Núñez", "commits": 210, "lines_added": 24310, "lines_removed": 9120, "files_touched": 160,
      "lines_owned": 14200, "ownership_percent": 61, "functions": 410, "average_complexity": 3.4,
      "periods": { "30": { "commits": 12, "lines_added": 610, "lines_removed": 200, "files_touched": 14 } }
    }],
    "uncommitted_lines": 12
  }
}
```

`periods` has 90 and 365 too. `unknown_lines` and `shallow_clone` appear only in a shallow clone.

### HTML Dashboard

`--format html` writes a single page that you can open, email or attach to a build:

- **Search** covers issues, table rows, heatmap files and package details. Every word must match, in any order.
- **Languages**: with `--language all`, a tab for each language switches the numbers, tables, charts, treemap, heatmap and dependency graph to that language. The historical trends always cover all of them.
- **Projects**: with `--project all`, a menu does the same for each project. The page shows one language or one project, not a combination.
- **Issue filters** narrow the list by severity, detector and file path, and by author with [`--include-blame`](#blame). A path without wildcards matches anywhere (`reporter`). A glob matches from a directory or file name to the end of the path (`*_test.go`, `internal/**/*.go`), and only `**` crosses directories.
- **Shareable links**: the search, the filters and the chosen language or project are kept in the URL, for example `dashboard.html#severity=error&file=internal/**`.
- **Sorting**: click a column header, and click it again to reverse the order.
- **Navigation**: sections fold, and most numbers at the top link to their details. The error, warning and info counts also filter the issues.
- **Complexity by directory**: a treemap with a tile for every directory that has source files. Size is lines of code, without comments and blank lines. Color is the average complexity per function: green at 0, yellow at half of `analysis.complexity_threshold`, and red from that limit on. The heatmap of files uses the same colors. Hover over a tile for details, click a directory to open it and see its files, and use the path above the map to go back. The arrow keys and Enter work too. **Download SVG** and **Download PNG** save the directory that is open, which is not part of the link.
- **Hotspots**: a chart of the files that changed, by commits and total complexity. The ones in the list are red. Hover over a dot for its numbers.
- **Maintainability**: the functions with the lowest [index](#maintainability-index), and the index of every package and file, in tables that you can sort.
- **Duplicate code**: the 10 largest groups of [duplicates](#duplicate-code), with every place.
- **Custom metrics**: the 10 worst values of each of [your metrics](#custom-metrics), and a card for each number about the whole project.
- **Dependency graph**: checkboxes show or hide internal, external and standard library packages. It starts with internal ones only. Click a package to highlight what it imports and what imports it. Circular dependencies are red, and the layout is the same every time. These choices are not part of the link.
- **Historical trends**: with storage on (`--save-report`) and at least one earlier run, each metric has its own chart, with this report as the latest run. See below.

Search, filters, sorting, the directory treemap and the hotspot chart work offline. The other charts load Chart.js and vis-network from a CDN. Without JavaScript, all the tables and issues are still there.

The historical trends cover average complexity, issues, coverage, lines and functions:

- **Period**: all runs, or the last 90, 30 or 10 days. It covers at most the latest 500 stored runs and this one. The trends are worked out again for each period, in the same way as in [`trends`](#trends).
- **Show** turns each metric and the threshold lines on or off. The lines are `analysis.complexity_threshold`, which is a limit for one function, and `analysis.min_coverage_threshold`, which is a minimum for one package. The other metrics have no threshold.
- Runs are placed by date. A run that didn't measure a metric, such as coverage when it was off, leaves a gap in the line.
- **Download CSV** saves the runs of the chosen period with the metrics that are shown. A missing value is empty.

### Dependency Graph Export

`--dep-graph-format` writes the dependency graph instead of a report, to stdout or to `--output-file`. The same code always gives the same DOT file.

```bash
# DOT, for Graphviz and other tools
code-review-assistant analyze . --dep-graph-format dot -o deps.dot

# SVG, with external packages too
code-review-assistant analyze . --dep-graph-format svg --dep-graph-types internal,external -o deps.svg
```

- SVG needs the `dot` command of [Graphviz](https://graphviz.org/download/). DOT doesn't.
- `--dep-graph-types` picks the packages to include: `internal` (default), `external` and `stdlib`.
- A node is an import path in Go, a directory in JavaScript/TypeScript, a module in Python and a declared package in Kotlin and Java. Imports in a circular dependency are red. A cycle between files of the same JavaScript/TypeScript directory has no link to color, so look for it in the report.
- These runs skip test coverage and are not saved to history. `--fail-on` still works for the other checks.
- With a diff flag, add `--with-deps`. The graph then covers the whole project.
- An `output_file` in the config file is for reports, so the graph ignores it.

### PR Annotations with SARIF

`--format sarif` writes a [SARIF 2.1.0](https://docs.oasis-open.org/sarif/sarif/v2.1.0/sarif-v2.1.0.html) report that GitHub code scanning and [reviewdog](https://github.com/reviewdog/reviewdog) turn into inline pull request annotations.

- One rule per check, with stable IDs: `too-many-parameters`, `high-complexity`, `long-function`, `deep-nesting`, `too-many-returns`, `magic-number`, `duplicate-error-handling`, `duplicate-code`, `large-file`, `low-maintainability`, `high-churn`, `hotspot`, `non-null-assertion`, `run-blocking`.
- Severities map to SARIF levels: `error` → `error`, `warning` → `warning`, `info` → `note`. File-level findings (such as `large-file`, `high-churn` and `hotspot`) point at line 1.
- Paths are relative to the git repository root, so annotations land on the right lines even when you analyze a subdirectory.
- With [`--suggestions`](#refactoring-suggestions), the message of a result also has the suggestion, and its code is in the related locations.
- Project-level findings (low coverage, too many imports or external dependencies, circular dependencies, low comment ratio) have no file location, so they are **not** included in SARIF. Use another format to see them.

On GitHub, the [GitHub Action](#github-action) runs CRA and uploads the SARIF for you. To wire it up by hand instead:

```bash
code-review-assistant analyze . --branch=origin/main --format sarif -o cra.sarif --quiet
# then upload cra.sarif with github/codeql-action/upload-sarif
```

With reviewdog (other platforms, or local runs):

```bash
code-review-assistant analyze . --branch=main --format sarif --quiet | reviewdog -f=sarif -reporter=local
```

### GitHub Action

The repository is also a GitHub Action. On pull requests it analyzes the changed files, shows findings as inline annotations through GitHub code scanning, writes a summary to the job page, keeps the JSON report as an artifact, and fails the check when issues reach `fail-on`.

```yaml
name: CRA
on:
  pull_request:
    branches: [ "main" ]
permissions:
  contents: read
  security-events: write
jobs:
  analyze:
    runs-on: ubuntu-latest
    steps:
    - uses: actions/checkout@v6
    - uses: daniel-munoz/code-review-assistant@v1
      with:
        preset: standard
        fail-on: warning
```

`@v1` follows the latest 1.x release: it moves with each release, so you get fixes without editing the workflow. For reproducible runs, pin an exact release (`@v1.7.0`) or a commit SHA. The action is available from v1.6.0.

Copy-ready workflows with every option explained are in [`examples/workflows/`](examples/workflows/):

| File | Runs on | Notes |
|------|---------|-------|
| `cra-pull-request.yml` | `pull_request` | Changed files only; all inputs listed with their defaults |
| `cra-scheduled.yml` | `schedule`, `workflow_dispatch` | Whole project, never fails the run |
| `cra-manual.yml` | `workflow_dispatch` | Choose diff base, preset and fail-on when you run it |
| `cra-polyglot.yml` | `pull_request` | Matrix with one job per language, for languages with a path of their own |

**Inputs** (all optional):

| Input | Default | Description |
|-------|---------|-------------|
| `path` | `.` | Directory to analyze |
| `language` | `auto` | `go`, `python`, `javascript`, `kotlin`, `java`, `auto` for the detected one, or `all` for [every language](#several-languages-in-one-project) |
| `project` | | Name of [one project](#several-projects-in-one-repository) of the repository, or `all` for every one in a single report |
| `preset` | | `strict`, `standard`, `relaxed`, or a path to a preset YAML file |
| `config` | | Path to a CRA config file (default: [`./.cra.yaml`](#configuration) if present) |
| `diff-base` | | Ref to diff against. Empty: `origin/<base branch>` on pull requests, whole project otherwise |
| `full-scan` | `false` | Analyze the whole project even on pull requests |
| `changed-lines` | `false` | Report only issues in changed code, not everything in the changed files (see [Changed Lines Only](#changed-lines-only)). Also applies to `fail-on`; ignored in full scans |
| `with-deps` | `false` | Dependency analysis in diff mode (parses the whole project) |
| `fail-on` | `error` | `none`, `warning`, or `error` |
| `upload-sarif` | `true` | Upload to code scanning (needs `security-events: write`) |
| `sarif-category` | `cra`, plus `-<language>` and `-<project>` if set | Code scanning category; must be unique per analysis |
| `upload-report` | `true` | Upload the JSON report as an artifact |
| `report-artifact` | `cra-report`, plus `-<language>` and `-<project>` if set | Artifact name; must be unique per run |
| `setup-go` | `true` | Install Go to build CRA; set `false` if the job already has Go 1.24+ |
| `args` | | Extra `analyze` flags, split on whitespace |

**Outputs:** `exit-code`, `issues`, `errors`, `warnings`, `report-file`, `sarif-file`. A later step can read them as `steps.<id>.outputs.<name>`, or read the JSON report, for example to give an AI reviewer CRA's findings.

Notes:
- A shallow `actions/checkout` is enough. The action fetches the history `--branch` needs.
- CRA is built from the action's source, so the first run downloads Go modules. `actions/setup-go` caches them for later runs.
- Only circular dependencies have `error` severity, and dependency analysis is skipped in diff mode unless `with-deps: 'true'`. Use `fail-on: warning` to block on the per-file checks.
- The action installs the Go version CRA's `go.mod` asks for, and coverage analysis of a Go project runs with it. If your project needs a different Go (1.24 or newer), set it up in an earlier step and pass `setup-go: 'false'`.
- Pull requests from forks get a read-only token, so the SARIF upload fails there. Set `upload-sarif: 'false'` for those runs and rely on the job summary and report artifact.

### Exit Codes

| Code | Meaning |
|------|---------|
| 0 | No issues at or above `--fail-on` (always 0 when `--fail-on` isn't set) |
| 1 | `--fail-on=warning` and the worst issue found is a warning |
| 2 | `--fail-on` is set and at least one `error` issue was found |
| 3 | CRA failed: invalid flags or config, git errors, nothing to analyze, ... ([Error Messages](#error-messages)) |

The report is written before the exit code is decided, so a failing run still produces its full output.

## Language-Specific Features

### Go

Full-featured analysis including:
- Go AST-based parsing
- Test coverage via `go test -cover`
- Dependency analysis with circular dependency detection
- Duplicate error handling detection (`if err != nil` patterns)

Default exclude patterns:
```
vendor/**
**/*_test.go
**/testdata/**
**/*.pb.go
```

### Python

Tree-sitter based parsing with:
- Function and class extraction
- Method detection with class association
- Docstring handling for comment counting
- Complexity including every `for` and `if` in a comprehension (list, dict, set, generator)
- Match statement support (Python 3.10+)
- Test coverage via pytest and pytest-cov, for each analyzed file
- Dependency analysis for each module, with circular import detection

**Coverage.** CRA runs `python -m pytest` with coverage in the project directory, so
your tests run on every full analysis. To turn that off, pass `--enable-coverage=false`
or `--quick`.

- It needs pytest-cov 4.1 or newer: `pip install pytest-cov`. Without it, or without
  tests, CRA prints a hint and carries on with the rest of the analysis.
- It uses the first Python that has pytest-cov: the active virtualenv, then `.venv`,
  `venv` or `env` in the project, then `python3` or `python` on `PATH`. For Poetry or
  another tool that keeps the virtualenv elsewhere, run CRA inside it, for example
  `poetry run code-review-assistant analyze .`
- If your tests import the project as an installed package, install it in editable
  mode (`pip install -e .`). Otherwise they test the installed copy, and your files
  show 0%.
- The whole run may take 5 minutes. Change that with `coverage_timeout_seconds` or
  `--coverage-timeout`.
- Your pytest and coverage settings apply, except that CRA uses its own
  `min_coverage_threshold` in place of `fail_under` and measures all of the project,
  whatever coverage's `run` section includes. `.coverage` and `coverage.json` stay untouched.
- If some tests fail, the coverage is kept and marked as incomplete, for example
  `72.5% (INCOMPLETE — 2 of 40 tests failed)`. JSON gives the reason in
  `result.coverage.incomplete`.
- Excluded files, such as the tests, and files without statements are left out. The
  average is the mean of the files' percentages, so it differs from pytest's total,
  which counts statements.
- Files that no test imports count as 0% when they are in the project directory, in
  `src/`, or in a package below them. Coverage doesn't find them below other
  directories without an `__init__.py`.

**Dependencies.** CRA sorts the imports of every module (one `.py` file) into standard
library, internal and external. For Python, "package" in reports and in `max_imports`
and `max_external_dependencies` means such a module.

- Declared dependencies come from `pyproject.toml` (standard, dependency group and
  Poetry tables, development ones included) and from `requirements.txt` with the files
  it includes, all in the analyzed directory. Reports list them; in JSON they are
  `result.dependencies.declared_dependencies`. `setup.py` and `setup.cfg` are not read.
- External imports are listed by package, so `import yaml` shows as `pyyaml`, and
  several modules of one package count once. If CRA doesn't know the package, it shows
  the name of the imported module.
- Flat layouts, `src/` layouts, relative imports, packages without `__init__.py` and
  repositories with several Python projects are supported.
- Circular imports are errors, as in the other languages. Imports in a function, under
  `if TYPE_CHECKING:` or under `if __name__ == "__main__":` don't count, because they
  don't run when the module is loaded. Moving an import there is a way to break a cycle.

Default exclude patterns:
```
**/__pycache__/**
**/venv/**
**/.venv/**
**/site-packages/**
**/test_*.py
**/*_test.py
**/conftest.py
**/tests/**
```

### JavaScript/TypeScript

Tree-sitter based parsing with:
- Function declarations, arrow functions, and methods
- Class field extraction with initializers
- JSX/TSX support
- Complexity including the ternary operator, `&&`, `||` and `??`, and their assignments
  (`&&=`, `||=`, `??=`)
- Test coverage via Jest or Vitest (reads `coverage-summary.json` or
  `coverage-final.json`, if the run wrote it to `coverage/`). Vitest needs its
  coverage provider, such as `@vitest/coverage-v8`. CRA runs the installed version
  and never downloads one, so install the dependencies first (`npm ci`). Without
  them, coverage is skipped
- Dependency analysis with Node.js builtin detection. `import`, `require()` and
  `export ... from` count as imports. An import of a directory (`./ui`, `.` or `..`)
  loads its index file, and `./ui.js` means `ui.ts` or `ui.tsx` if there is no `ui.js`
- Circular dependency detection. Imports and re-exports of types (`import type`,
  `export type ... from`, or `type` before every name) don't count, because TypeScript
  removes them

Default exclude patterns:
```
**/node_modules/**
**/.yarn/**, **/.pnp.cjs and **/.pnp.loader.mjs
**/dist/**
**/build/**
**/.next/**
**/*.test.js, and the same for .jsx, .ts, .tsx, .mjs and .cjs
**/*.spec.js, and the same for .jsx, .ts, .tsx, .mjs and .cjs
**/test/**
**/tests/**
**/__tests__/**
**/__mocks__/**
**/*.d.ts
**/*.min.js
```

### Kotlin

Tree-sitter based parsing with:
- Function and class/object/interface extraction (methods keep their enclosing type)
- Enum class method extraction
- Package name extraction from `package` declarations
- Complexity including `when` branches, `&&`/`||`, and the elvis operator (`?:`)
- Kotlin-specific detectors: `!!` non-null assertions and `runBlocking` usage
  outside a top-level `fun main` (configurable via `detect_non_null_assertions` /
  `detect_run_blocking`)
- Test coverage via Gradle: runs `koverXmlReport` (Kover) or `test jacocoTestReport`
  (JaCoCo), auto-detected from the build files (including `gradle/libs.versions.toml`
  version catalogs); Kover wins when both are applied. If they name neither, CRA looks
  in the project's own plugins, in `buildSrc` and in builds from `includeBuild`. For
  JaCoCo, those or the build files must turn on its XML report. Requires the Gradle wrapper or
  a `gradle` binary, and one of the two plugins. For real Gradle builds raise
  `coverage_timeout_seconds` well above the 30s default (e.g. 300): the budget
  covers the whole Gradle run including daemon startup and compilation.
- The build can write its reports anywhere. CRA adds a small init script to the Gradle
  run, which changes nothing in the build and lists where the reports go. If JaCoCo's
  XML report is off in every module, it stops the run before the tests start, and CRA
  skips coverage and says what to set.
- If the Gradle run fails or times out, coverage from the modules that still
  produced a report is kept and marked as incomplete, for example
  `100.0% (INCOMPLETE — 1 of 2 modules reported)`. Console, Markdown and HTML
  reports list the modules without a report. JSON adds `result.coverage.incomplete`
  (`reason`, `modules_reported`, `modules_expected`, `missing_modules`), which is
  absent when coverage is complete. The list covers the root project and
  first-level modules.
- Test coverage via Maven and JaCoCo, as for [Java](#java)
- Coverage counts `.kt` files only. Java files in the same report are left out.
- Dependency analysis grouped by declared Kotlin package, with circular
  dependency detection. `kotlin.*`, `java.*`, and `javax.*` imports count as
  stdlib; `kotlinx.*` counts as external (separate artifacts).

Analysis covers `.kt` files only; `.kts` Gradle scripts are treated as build
configuration and skipped.

Default exclude patterns:
```
**/build/**
**/.gradle/**
**/generated/**
**/src/test/**
**/src/testFixtures/**
**/src/*Test/**
**/*Test.kt
**/*Spec.kt
```

### Java

Tree-sitter based parsing with:
- Methods and constructors of classes, interfaces, enums and records (methods keep
  their enclosing type). Code in lambdas and anonymous classes counts toward the
  method that contains it.
- Complexity including the ternary operator, `&&`/`||`, `catch`, and `switch` branches
  other than the default. Labels that share their code count once.
- The same detectors as the other languages. A number that an `UPPER_CASE` or `final`
  local variable is set to is not a magic number.
- Test coverage via Maven: runs `mvn test org.jacoco:jacoco-maven-plugin:report`, with
  the Maven wrapper if there is one. The build must have the `jacoco-maven-plugin`
  with its `prepare-agent` goal, in the root `pom.xml`, in a module or in a parent POM.
  For a parent from outside the project, CRA first asks Maven for the effective POM.
  The plugin's `outputDirectory` can be any directory in the project.
- Test coverage via Gradle: runs `test jacocoTestReport` (JaCoCo) or `koverXmlReport`
  (Kover). JaCoCo's XML report is off by default in Gradle, so turn it on:
  `jacocoTestReport { reports { xml.required = true } }`.
- A project with both Gradle and Maven files uses Gradle, unless only Maven has a
  coverage plugin.
- Coverage counts `.java` files only. For real builds, raise `coverage_timeout_seconds`
  to 300 or more. If some modules fail, the others still report, as for
  [Kotlin](#kotlin).
- Dependency analysis grouped by declared package, with circular dependency detection.
  `java.*`, `javax.*`, `jdk.*`, `org.w3c.dom.*` and `org.xml.sax.*` imports count as
  stdlib. In a project that mixes Java and Kotlin, a package that only has files of the
  other language counts as external.

The grammar doesn't know some recent syntax: `import module` (Java 25), statements
before `super(...)` (Java 25) and annotated varargs such as `Object @Nullable ... args`.
The rest of such a file is still analyzed.

Default exclude patterns:
```
build/**, */build/**, */*/build/**
target/**, */target/**, */*/target/**
**/build/generated/**
**/target/generated-sources/**
**/target/generated-test-sources/**
**/.gradle/**
**/generated/**
**/src/test/**
**/src/testFixtures/**
**/src/*Test/**
**/*Test.java
**/*Tests.java
```

## Configuration

Create a `.cra.yaml` file in your project root or `~/.cra/config.yaml` for global settings:

```bash
code-review-assistant init --local   # ./.cra.yaml for this project
code-review-assistant init           # ~/.cra/config.yaml for all projects
```

Without `--config`, CRA uses the first of these files that it finds:

1. `.cra.yaml` (or `.cra.yml`) in the current directory
2. `config.yaml` in the current directory
3. `~/.cra/config.yaml`

Many apps have a `config.yaml` of their own. CRA skips one, with a note, if it has settings or values that CRA doesn't know and none of the sections `analysis`, `comparison`, `custom_metrics` and `custom_rules`, nor a preset that exists. To be sure that CRA uses your file and reports the mistakes in it, name it `.cra.yaml`.

The generated file lists every setting with its default, commented out, so it changes nothing until you uncomment a line. The main settings are:

```yaml
# Optional preset: strict, standard, relaxed, or a path (see Presets below)
# preset: standard

# Language selection (auto, all, go, python, javascript, kotlin, java)
language: "auto"

analysis:
  # File patterns to exclude (merged with language defaults).
  # Matched per path segment: ** spans any number of directories, a pattern
  # without "/" matches at any depth ("generated"), and a pattern with "/" is
  # anchored at the project root ("generated/**").
  exclude_patterns:
    - "generated/**"

  # Code quality thresholds
  large_file_threshold: 500      # Lines
  long_function_threshold: 50    # Lines
  min_comment_ratio: 0.15        # 15%
  complexity_threshold: 10       # Cyclomatic complexity
  min_maintainability: 65        # Lowest maintainability index, from 0 to 100 (0 = off)

  # Anti-pattern detection
  max_parameters: 5              # Maximum function parameters
  max_nesting_depth: 4           # Maximum nesting depth
  max_return_statements: 3       # Maximum return statements per function
  detect_magic_numbers: true     # Detect numeric literals
  detect_non_null_assertions: true # Detect !! usage (Kotlin)
  detect_run_blocking: true        # Detect runBlocking outside main (Kotlin)

  # Coverage and dependency settings
  enable_coverage: true          # Run test coverage analysis
  min_coverage_threshold: 50.0   # Minimum coverage percentage (0-100)
  # Timeout: per package (Go, default 30); whole test run (Python, default 300;
  # JS, Kotlin and Java, default 30 — use 300+ for Gradle and Maven builds)
  # coverage_timeout_seconds: 30
  max_imports: 10                # Maximum imports per package
  max_external_dependencies: 10  # Maximum external dependencies per package
  detect_circular_deps: true     # Detect circular dependencies
  detect_duplicate_errors: true  # Detect repetitive error handling

  # Duplicate code
  enable_duplicates: true        # Look for code that is in more than one place
  duplicate_min_lines: 5         # Lines that a copy has at least
  duplicate_min_tokens: 50       # Names, operators, brackets and so on that a copy has at least

  # Code churn, from the git history
  enable_churn: true             # Measure how much each file changed
  churn_days: 90                 # Days of history (0 = all)
  churn_threshold: 300           # Changed lines, as a percentage of the file's lines (0 = off)

  # Hotspots: files with high churn and high complexity
  hotspot_threshold: 50          # Score from 0 to 100 (0 = off)
  hotspot_count: 10              # Files to list

  # Refactoring suggestions, in the issues about functions
  suggestions: false             # Suggest what to extract, flatten or group

  # Blame, from git blame (reports then name the authors)
  include_blame: false           # Show who introduced and last changed each issue
  include_authors: false         # Show what each author changed and owns
  anonymize_authors: false       # Show numbers instead of names, for authors and blame

output:
  format: "console"              # Output format: console, markdown, json, html
  verbose: false                 # Show detailed per-file metrics
  output_file: ""                # Write to file instead of stdout
  json_pretty: true              # Pretty-print JSON output

storage:
  enabled: false                 # Enable persistent storage
  backend: "file"                # Storage backend: file or sqlite
  path: ""                       # Custom path (default: ~/.cra)
  auto_save: false               # Automatically save after analysis
  project_mode: false            # Use ./.cra instead of ~/.cra

comparison:
  enabled: false                 # Enable historical comparison
  auto_compare: false            # Auto-compare with latest report
  stable_threshold: 5.0          # % change for "stable" (default: 5.0)
```

### All settings

"Typical" is the range CRA expects. Values outside it still work, but print a warning.

| Setting | Default | Valid values | Typical | Meaning |
|---|---|---|---|---|
| `language` | `auto` | `auto`, `all`, `go`, `python`, `javascript`, `kotlin`, `java` |  | Language to analyze |
| `preset` | none | text |  | Built-in preset name or path to a preset file |
| `project` | none | text |  | [Project](#several-projects-in-one-repository) to analyze: a name, or `all` |
| `projects` | `[]` | a list of projects |  | [The projects of the repository](#several-projects-in-one-repository). An empty list detects them |
| `analysis.exclude_patterns` | `vendor/**`, `**/*_test.go`, `**/testdata/**`, `**/*.pb.go` | a list of text |  | Glob patterns to skip |
| `analysis.large_file_threshold` | `500` | a whole number, 0 or more | 50 to 5000 | Lines before a file is reported |
| `analysis.long_function_threshold` | `50` | a whole number, 0 or more | 5 to 500 | Lines before a function is reported |
| `analysis.min_comment_ratio` | `0.15` | a number, 0 to 1 | 0 to 0.5 | Lowest comment ratio (0.15 = 15%) |
| `analysis.complexity_threshold` | `10` | a whole number, 0 or more | 2 to 50 | Cyclomatic complexity before a function is reported |
| `analysis.min_maintainability` | `65` | a whole number, 0 to 100 | 0 to 100 | Lowest [maintainability index](#maintainability-index) of a function that is not reported (0 = off) |
| `analysis.max_parameters` | `5` | a whole number, 0 or more | 0 to 20 | Function parameters allowed (0 = off) |
| `analysis.max_nesting_depth` | `4` | a whole number, 0 or more | 0 to 15 | Nesting depth allowed (0 = off) |
| `analysis.max_return_statements` | `3` | a whole number, 0 or more | 0 to 20 | Return statements allowed per function (0 = off) |
| `analysis.detect_magic_numbers` | `true` | true or false |  | Report numeric literals |
| `analysis.detect_duplicate_errors` | `true` | true or false |  | Report repeated error handling |
| `analysis.detect_non_null_assertions` | `true` | true or false |  | Report `!!` (Kotlin) |
| `analysis.detect_run_blocking` | `true` | true or false |  | Report `runBlocking` outside `main` (Kotlin) |
| `analysis.enable_coverage` | `true` | true or false |  | Run test coverage |
| `analysis.min_coverage_threshold` | `50` | a number, 0 to 100 | 0 to 100 | Lowest coverage percentage |
| `analysis.coverage_timeout_seconds` | `30` | a whole number, 0 or more | 1 to 3600 | Per package for Go; whole run for Python (300 unless you set it), JS, Kotlin and Java |
| `analysis.max_imports` | `10` | a whole number, 0 or more | 1 to 100 | Imports allowed per package |
| `analysis.max_external_dependencies` | `10` | a whole number, 0 or more | 0 to 200 | External dependencies allowed per package |
| `analysis.detect_circular_deps` | `true` | true or false |  | Report circular dependencies |
| `analysis.enable_duplicates` | `true` | true or false |  | Look for [duplicate code](#duplicate-code) |
| `analysis.duplicate_min_lines` | `5` | a whole number, 1 or more | 3 to 500 | Lines that a copy has at least |
| `analysis.duplicate_min_tokens` | `50` | a whole number, 1 or more | 20 to 5000 | Tokens that a copy has at least |
| `analysis.enable_churn` | `true` | true or false |  | Measure [code churn](#code-churn) |
| `analysis.churn_days` | `90` | a whole number, 0 or more | 0 to 3650 | Days of git history to measure (0 = all) |
| `analysis.churn_max_commits` | `0` | a whole number, 0 or more | 0 to 100000 | Latest commits to measure (0 = no limit) |
| `analysis.churn_threshold` | `300` | a whole number, 0 or more | 0 to 5000 | Changed lines before a file is reported, as a percentage of its lines (0 = off) |
| `analysis.churn_exclude_patterns` | `**/migrations/**`, `**/generated/**`, `**/*.generated.*`, `**/*_pb2.py` | a list of text |  | Glob patterns to leave out of churn only |
| `analysis.hotspot_threshold` | `50` | a whole number, 0 to 100 | 0 to 100 | Score before a file is reported as a [hotspot](#hotspots) (0 = off) |
| `analysis.hotspot_count` | `10` | a whole number, 1 or more | 1 to 100 | Hotspots to list |
| `analysis.hotspot_churn_weight` | `1` | a number, 0.1 to 10 | 0.1 to 10 | How much the commits count in the score |
| `analysis.hotspot_complexity_weight` | `1` | a number, 0.1 to 10 | 0.1 to 10 | How much the complexity counts in the score |
| `analysis.suggestions` | `false` | true or false |  | Show how to refactor functions in the issues about them ([suggestions](#refactoring-suggestions)) |
| `analysis.include_blame` | `false` | true or false |  | Show who introduced and last changed each issue ([blame](#blame)) |
| `analysis.include_authors` | `false` | true or false |  | Show what each author changed and owns ([author metrics](#author-metrics)) |
| `analysis.anonymize_authors` | `false` | true or false |  | Show numbers instead of names, for authors and blame |
| `analysis.workers` | `0` | a whole number, 0 or more | 0 to 256 | Files analyzed at once (0 = one per CPU, 1 = sequential) |
| `output.format` | `console` | `console`, `markdown`, `md`, `json`, `html`, `sarif` |  | Report format |
| `output.verbose` | `false` | true or false |  | Show per-file details |
| `output.output_file` | none | text |  | Write the report to this file, unless `--format console` asks for it on stdout |
| `output.json_pretty` | `true` | true or false |  | Indent JSON output |
| `output.quiet` | `false` | true or false |  | Turn off live status |
| `output.show_status` | `false` | true or false |  | Show live status even when output is piped |
| `storage.enabled` | `false` | true or false |  | Turn on report storage |
| `storage.backend` | `file` | `file`, `sqlite` |  | Where reports are stored |
| `storage.path` | none | text |  | Storage directory (default: `~/.cra`) |
| `storage.auto_save` | `false` | true or false |  | Save every report |
| `storage.project_mode` | `false` | true or false |  | Store in `./.cra` instead of `~/.cra` |
| `comparison.enabled` | `false` | true or false |  | Compare with an earlier report |
| `comparison.auto_compare` | `false` | true or false |  | Compare with the latest report automatically |
| `comparison.stable_threshold` | `5` | a number, 0 or more | 0 to 50 | Percentage change still counted as stable |
| `custom_rules.regex` | `[]` | a list of rules |  | Your own rules (see [Custom Rules](#custom-rules)) |
| `custom_rules.ast` | `[]` | a list of rules |  | Your own rules that match code by its structure (see [AST rules](#ast-rules)) |
| `custom_metrics` | `[]` | a list of metrics |  | Your own metrics, from formulas (see [Custom Metrics](#custom-metrics)) |

### Checking the configuration

CRA checks the config file, environment variables and preset file each time it loads them:

- **Errors stop the run** with exit code 3: values of the wrong type, out of range, or not one of the valid options. All of them are listed at once.
- **Warnings go to stderr** and the run continues: unknown settings, which are ignored, and unusual values, which still apply.

```
Warning: .cra.yaml:7: analysis.max_import: unknown setting, ignored (did you mean analysis.max_imports?)
Error: 2 settings can't be used [CRA-E203]
  .cra.yaml:3: analysis.max_imports: must be 0 or more, got -1
    3 |   max_imports: -1
  CRA_OUTPUT_FORMAT: unknown value "jsn" (did you mean json? valid: console, markdown, md, json, html, sarif)
  Fix: correct what is listed, and check it with code-review-assistant config validate
  More: https://github.com/daniel-munoz/code-review-assistant/blob/main/docs/errors.md#cra-e203
```

To check without running an analysis, or to see the values that apply after merging all sources:

```bash
code-review-assistant config validate
code-review-assistant config show
```

### Environment variables

Settings can also come from environment variables. The name is `CRA_` plus the setting's path in the config file, in upper case, with `_` between the parts:

| Setting | Environment variable |
|---|---|
| `language` | `CRA_LANGUAGE` |
| `analysis.complexity_threshold` | `CRA_ANALYSIS_COMPLEXITY_THRESHOLD` |
| `analysis.exclude_patterns` | `CRA_ANALYSIS_EXCLUDE_PATTERNS` |
| `output.format` | `CRA_OUTPUT_FORMAT` |

```bash
CRA_ANALYSIS_COMPLEXITY_THRESHOLD=15 code-review-assistant analyze .
CRA_ANALYSIS_EXCLUDE_PATTERNS="generated/**,**/*.pb.go" code-review-assistant analyze .
```

An environment variable overrides the config file, and a CLI flag overrides both. See [Presets](#presets) for how presets rank. Lists are comma-separated and replace the configured list. Empty variables are ignored. Custom rules and custom metrics can only be set in a config file.

## Custom Rules

Custom rules report code that you describe, in two ways:

- [Regex rules](#regex-rules) match the text of a file. They are the simplest, and also find comments.
- [AST rules](#ast-rules) match the structure of the code. They ignore spacing, and aren't confused by comments and strings.

To check the rules, or try them on a file, use [`validate-rules`](#validate-rules).

### Regex rules

Rules under `custom_rules.regex` in the config file report every match of a regular expression as an issue:

```yaml
custom_rules:
  regex:
    # Leftover work: "Found TODO: handle timeouts"
    - name: todo_comment
      pattern: '\b(TODO|FIXME)\b:?\s*(.*)'
      severity: info
      message: "Found {1}: {2}"

    # Debug output, except in scripts
    - name: console_log
      pattern: 'console\.(?P<method>log|debug)\('
      severity: warning
      message: "Use the logger instead of console.{method}"
      file_patterns:
        exclude: ["scripts/**"]

    # Over several lines: an except block that only passes
    - name: silent_except
      pattern: 'except[^\n]*:\s*pass\b'
      severity: error
      message: "Exception is ignored"
      file_patterns:
        include: ["src/**"]
      enabled: false
```

| Key | Required | Meaning |
|---|---|---|
| `name` | yes | The issue type in reports, in snake_case. It must be unique and can't be a built-in type such as `magic_number` |
| `pattern` | yes | A regular expression in [Go's syntax](https://pkg.go.dev/regexp/syntax). Put it in single quotes, so that YAML keeps the backslashes |
| `severity` | yes | `info`, `warning` or `error`. `--fail-on` and the git hooks treat it like any other issue's severity |
| `message` | yes | Text of the issue. `{1}` is the first capture group, `{name}` is the group `(?P<name>...)`, and `{0}` is the whole match |
| `file_patterns` | no | `include` and `exclude` lists of globs, which work like `analysis.exclude_patterns`. Without `include`, the rule covers every analyzed file |
| `enabled` | no | `false` turns the rule off |

- A pattern is matched against the whole file. `^` and `$` match at every line, `\s` and `[^x]` can match a line break, and `.` does so only with `(?s)`.
- Add `(?i)` to ignore case.
- An issue has the line where the match starts. Comments and strings are searched too.
- Rules only see the files that CRA analyzes: those of the project's language (all of them with `--language all`), without the files that `analysis.exclude_patterns` or the language's defaults skip. By default that leaves out Go test files, for example.
- A mistake in a rule, such as an invalid pattern, stops the run. `config validate` finds it without running an analysis.

### AST rules

Rules under `custom_rules.ast` report every match of a [tree-sitter](https://tree-sitter.github.io/tree-sitter/) query. [Writing AST rules](docs/ast-rules.md) explains queries step by step, and [examples/ast-rules.yaml](examples/ast-rules.yaml) has rules to copy for each language.

```yaml
custom_rules:
  ast:
    # def f(items=[]): "All calls of f share the default value of items"
    - name: mutable_default
      language: python
      query: |
        (function_definition
          name: (identifier) @function
          parameters: (parameters
            (default_parameter
              name: (identifier) @parameter
              value: [(list) (dictionary) (set)]) @issue))
      severity: error
      message: "All calls of {function} share the default value of {parameter}"
```

`name`, `severity`, `file_patterns` and `enabled` work like in a regex rule. The others are:

| Key | Required | Meaning |
|---|---|---|
| `language` | yes | `go`, `python`, `javascript` (also for TypeScript), `kotlin` or `java`. The rule is skipped when that language is not analyzed |
| `query` | yes | A tree-sitter query. `validate-rules --tree <file>` shows the node types and fields it can use |
| `message` | yes | Text of the issue. `{name}` is the code that `@name` captured |

- The issue is on the lines of the capture `@issue`, or on those of all captures when there is none by that name. A query needs at least one capture.
- Names are shared with the regex rules, so each must be unique.
- A mistake in a query, such as a node type that the language doesn't have, stops the run like a mistake in a regex rule.
- Files are parsed once more for these rules, only when a rule applies to them. That takes time in a large project: about 10 more seconds for the 4,800 files of Go's source on 4 cores, for 1 or 10 rules alike.

## Custom Metrics

Custom metrics combine the numbers that CRA measures into new ones, with a formula. Define them under `custom_metrics` in the config file:

```yaml
custom_metrics:
  - name: untested_complexity     # Issue type in reports, too
    description: Complexity that no test runs
    formula: sum(complexity) * (100 - coverage) / 100
    threshold: 30                 # Optional: report files above this
    severity: warning             # info, warning or error

  - name: package_maintainability
    description: Average maintainability index
    formula: maintainability
    level: package                # file (default), package or project
    threshold: 85
    flag_when: below              # above (default) or below
    severity: info

  - name: complex_functions
    description: Percentage of functions with a complexity over 10
    formula: count(complexity > 10) / functions * 100
    level: project                # No threshold: reports only show it
```

Every report then has a section with the metrics:

```
CUSTOM METRICS
------------------------------------------------------------
untested_complexity (per file): Complexity that no test runs
Reported above 30 (warning)
  1.  31.4  internal/language/javascript/parser.go
  2.  28.9  cmd/analyze.go
...
And 221 more. No value for 8 files.

complex_functions (project): Percentage of functions with a complexity over 10
0.52
```

[examples/custom-metrics.yaml](examples/custom-metrics.yaml) has more to copy, such as a risk score. The settings of a metric are:

| Setting | Required | Description |
|---|---|---|
| `name` | yes | Type of its issues, in snake_case. It can't be the name of a built-in issue type, a custom rule or another metric |
| `description` | yes | What the number means |
| `formula` | yes | How to calculate it |
| `level` | no | What there is a value for: each `file` (default), each `package`, which is a directory without those inside it, or the `project` |
| `threshold` | no | Report an issue for a value above this number. A value equal to it is fine |
| `flag_when` | no | `above` (default), or `below` to report low values instead |
| `severity` | with a threshold | `info`, `warning` or `error`, which also counts for `--fail-on` |
| `enabled` | no | `false` turns the metric off |

### Names in formulas

| Name | What it is | Measured for |
|---|---|---|
| `complexity` | Cyclomatic complexity | functions |
| `parameters`, `return_values` | How many a function has | functions |
| `function_lines` | Lines of a function | functions |
| `halstead_volume` | Size by the number of [tokens](#maintainability-index) | functions |
| `maintainability` | [Maintainability index](#maintainability-index), 0 to 100 | functions, with an average for files, packages and the project |
| `lines`, `loc`, `comment_lines`, `blank_lines` | All lines, lines of code, and the others | files, added up for packages and the project |
| `functions`, `imports` | How many there are | files, added up |
| `duplicated_lines` | Lines of code that are also [elsewhere](#duplicate-code) | files, added up |
| `changed_lines` | Lines added and removed in the [churn](#code-churn) period | files, added up |
| `commits`, `churn` | Commits that changed the file, and its changed lines as a percentage of its lines | files |
| `hotspot` | [Hotspot](#hotspots) score, 0 to 100 | files |
| `coverage` | Percentage of the code that tests run | packages in Go, Kotlin and Java, where a file has that of its package, and files in Python and JavaScript/TypeScript. On average for the project |

### Formulas

- **Arithmetic**: `+`, `-`, `*`, `/`, `%` for the remainder, and parentheses.
- **Aggregations**: `avg()`, `min()`, `max()` and `sum()` of a number, and `count()` of what a comparison is true for. They go over functions if one of the names inside is measured for functions, and over files or coverage results otherwise. `sum(complexity * loc)` multiplies the complexity of each function by the lines of its file.
- **Conditions**: `if(coverage < 50, 1, 0)` gives the second value if the comparison is true, and the third if not. The comparisons are `<`, `<=`, `>`, `>=`, `==` and `!=`, which `and`, `or` and `not` combine.

A name that has several values at the level of the metric needs an aggregation. For a file, `loc` works as it is, but `complexity` doesn't, because every function has its own:

```
.cra.yaml:4: custom_metrics[0].formula: complexity is a number per function; use avg(complexity), max(complexity) or sum(complexity)
.cra.yaml:9: custom_metrics[1].formula: unknown name "covrage" (did you mean coverage?)
```

Such mistakes stop every run, and [`config validate`](#config-validate) finds them without one.

### Good to know

- **No value**: a number can be missing, such as the coverage with `--quick` or of a package whose tests fail, or the index of a file without functions. Reports then show `n/a`, JSON has `null`, and there is no issue. The same goes for a division by zero. Aggregations leave out what has no number.
- **Diff runs** only calculate the metrics of files, since they don't see whole packages. They have no churn, and coverage and duplicates only with `--with-coverage` and `--with-duplicates`.
- **Several projects**: with `--project all`, a metric with `level: project` has a value for each project. With `--language all`, it is over all languages together.
- **Issues**: those about a file work like any other. Those about a package or the project have no file, so SARIF leaves them out, and [`.cra-ignore`](#reviewing-issues) covers them by their message.
- **Reports** list the 10 worst values of each metric: the highest, or the lowest with `flag_when: below`. JSON has them all, in `result.custom_metrics`:

```json
{
  "custom_metrics": [
    {
      "name": "untested_complexity",
      "description": "Complexity that no test runs",
      "formula": "sum(complexity) * (100 - coverage) / 100",
      "level": "file",
      "threshold": 30,
      "flag_when": "above",
      "severity": "warning",
      "values": [
        { "path": "internal/language/javascript/parser.go", "value": 31.36 },
        { "path": "internal/coverage/runner.go", "value": null }
      ]
    }
  ]
}
```

`not_measured` lists the names in the formula that the whole run has no numbers for. Issues cut the decimals off in `value` and `threshold`, and have them in `exact_value` and `exact_threshold`.

## Presets

A preset is a named set of analysis thresholds and detector switches, so a CI job or a new project can pick a known rule set without a config file:

```bash
code-review-assistant analyze . --preset=strict
code-review-assistant analyze . --preset=strict --branch=origin/main --format sarif -o cra.sarif
```

| Setting | relaxed | standard | strict |
|---|---|---|---|
| `large_file_threshold` | 1000 | 500 | 300 |
| `long_function_threshold` | 100 | 50 | 30 |
| `complexity_threshold` | 20 | 10 | 7 |
| `min_maintainability` | 50 | 65 | 75 |
| `min_comment_ratio` | 0.05 | 0.15 | 0.20 |
| `max_parameters` | 7 | 5 | 4 |
| `max_nesting_depth` | 6 | 4 | 3 |
| `max_return_statements` | 5 | 3 | 3 |
| `min_coverage_threshold` | 30 | 50 | 80 |
| `max_imports` | 15 | 10 | 7 |
| `max_external_dependencies` | 15 | 10 | 7 |
| `duplicate_min_lines` | 10 | 5 | 5 |
| `duplicate_min_tokens` | 100 | 50 | 50 |
| `churn_threshold` | 500 | 300 | 200 |
| `hotspot_threshold` | 70 | 50 | 40 |
| `detect_magic_numbers` | false | true | true |
| `detect_duplicate_errors` | false | true | true |
| `detect_non_null_assertions` | true | true | true |
| `detect_run_blocking` | true | true | true |
| `detect_circular_deps` | true | true | true |

`standard` is the same as the built-in defaults. A preset sets only these keys: it never changes whether coverage runs or churn is measured, exclude patterns, workers, output, storage or comparison settings.

**Choosing a preset.** Pass `--preset=<name>`, set `CRA_PRESET=<name>`, or put `preset: <name>` in a config file. Names are case-insensitive. Unknown names fail before analysis starts.

**Precedence.** Where the preset comes from decides how it ranks (lowest to highest):

| Preset from | Order |
|---|---|
| `--preset` or `CRA_PRESET` | defaults → config file → env → **preset** → CLI flags |
| `preset:` in a config file | defaults → **preset** → that file's own keys → env → CLI flags |

So `--preset=strict` is never cancelled by a config file that happens to set thresholds, while a config file can say `preset: strict` and then adjust single values. Individual CLI flags (for example `--complexity-threshold=15`) always win. `--preset` beats `CRA_PRESET`, and either one replaces a config file's `preset:`.

**Custom presets.** Any value containing a `/` or ending in `.yaml`/`.yml` is read as a preset file. Relative paths resolve against the config file's directory for `preset:`, and against the working directory for `--preset`/`CRA_PRESET`. A preset file may contain `name`, `description` and any of the keys above under `analysis:`; omitted keys keep their defaults and any other key is an error.

```bash
code-review-assistant list-presets                         # names and descriptions
code-review-assistant show-preset strict > team-preset.yaml  # start from a built-in
code-review-assistant show-preset ./team-preset.yaml         # validate a custom preset
code-review-assistant analyze . --preset=./team-preset.yaml
```

**Reports and history.** The active preset is shown in console, markdown and HTML reports, recorded as `result.preset` in JSON and as `runs[0].properties.preset` in SARIF, and saved with stored reports. When `--compare` compares two runs made with different presets, CRA prints a warning, since the deltas then include rule changes.

## CLI Reference

### analyze

Analyze a codebase and generate a report.

**Usage:**
```bash
code-review-assistant analyze [path] [flags]
```

**Language Flags:**
- `--language, -l` - Language to analyze: auto, go, python, javascript, kotlin, java, or all for [every language in the project](#several-languages-in-one-project) (default: auto)
- `--project` - Project to analyze in a repository with several: its name, or `all` for [one report over every project](#several-projects-in-one-repository) (default: the path as one project)

**Preset Flag:**
- `--preset` - Analysis preset: strict, standard, relaxed, or a path to a preset YAML file (see [Presets](#presets))

**General Flags:**
- `--config, -c` - Path to config file (default: ./.cra.yaml, ./config.yaml or ~/.cra/config.yaml)
- `--verbose, -v` - Show verbose output with per-file and per-package details
- `--log-level`, `--log-file`, `--log-format` - Log what CRA does and how long it takes. See [Debug Logging](#debug-logging)
- `--exclude` - Additional exclude patterns (can be repeated)
- `--quiet, -q` - Disable the live status line. In a terminal it shows the stage, the files or packages done so far and, for a stage that runs longer than a second, about how much time is left: `[COVERAGE] Running tests... (5/23, about 1m10s left) example.com/app/store`
- `--staged` - Analyze only files staged for commit
- `--since` - Analyze only files changed since a ref (e.g. `--since=HEAD~1`)
- `--branch` - Analyze only files changed since the merge-base with a branch (e.g. `--branch=main`)
- `--diff-file` - Analyze only files changed by a patch file (e.g. `--diff-file=patch.diff`)
- `--changed-lines` - With a diff flag, report only issues in changed code. See [Changed Lines Only](#changed-lines-only)
- `--diff-context` - With `--changed-lines`, lines around a change that count as changed (default: 3)
- `--quick` - Per-file checks only: skip coverage, dependency analysis, duplicate code, churn and hotspots. The run isn't saved or compared
- `--with-coverage` - Run coverage analysis in diff mode
- `--with-deps` - Run dependency analysis in diff mode (parses the whole project)
- `--with-duplicates` - Look for duplicate code in diff mode (compares the changed files with the whole project)
- `--no-ignore` - Also report the issues that `.cra-ignore` covers. See [Ignored Issues](#ignored-issues)
- `--fail-on` - Exit non-zero when issues at or above this severity are found: none, warning, error (default: none). See [Exit Codes](#exit-codes)

**Watch Flags** (see [Watch Mode](#watch-mode-analyze-while-you-edit)):
- `--watch, -w` - Keep running, and analyze again when source files change
- `--debounce` - How long files must be unchanged before the next run (default: 500ms)
- `--no-clear` - Don't clear the terminal before each run
- `--notify` - Desktop notification when a change adds issues at or above `--fail-on` (default: warning)

**Analysis Thresholds:**
- `--large-file-threshold` - Override large file threshold in lines (default: 500)
- `--long-function-threshold` - Override long function threshold in lines (default: 50)
- `--complexity-threshold` - Override cyclomatic complexity threshold (default: 10)
- `--min-maintainability` - Lowest [maintainability index](#maintainability-index) of a function that is not reported (default: 65, 0 = off)

**Duplicate Code Flags** (see [Duplicate Code](#duplicate-code)):
- `--enable-duplicates` - Look for code that is in more than one place, in full runs (default: true)
- `--duplicate-min-lines` - Lines that a copy has at least (default: 5)
- `--duplicate-min-tokens` - Tokens that a copy has at least (default: 50)

**Code Churn Flags** (see [Code Churn](#code-churn)):
- `--enable-churn` - Measure how much each file changed in the git history (default: true)
- `--churn-days` - Days of history to measure (default: 90, 0 = all)
- `--churn-max-commits` - Measure at most this many of the latest commits (default: 0 = no limit)
- `--churn-threshold` - Changed lines before a file is reported, as a percentage of its size (default: 300, 0 = off)

**Hotspot Flags** (see [Hotspots](#hotspots)):
- `--hotspot-threshold` - Score from 0 to 100 before a file is reported (default: 50, 0 = off)
- `--hotspot-count` - How many hotspots to list (default: 10)

**Suggestions Flag** (see [Refactoring Suggestions](#refactoring-suggestions)):
- `--suggestions` - Suggest how to refactor functions that are too long, complex or deeply nested, or take too many parameters (default: false)

**Blame Flag** (see [Blame](#blame)):
- `--include-blame` - Show who introduced and last changed each issue, from git blame (default: false)

**Author Flags** (see [Author Metrics](#author-metrics)):
- `--include-authors` - Show what each author changed and owns, from the git history (default: false)
- `--anonymize-authors` - With `--include-authors` or `--include-blame`: show numbers instead of names (default: false)

**Output & Storage Flags:**
- `--format, -f` - Output format: console, markdown, json, html, sarif (default: console)
- `--output-file, -o` - Write output to file instead of stdout. `--format console` without this flag always prints to stdout, also when the config file sets `output_file`
- `--json-pretty` - Pretty-print JSON output (default: true)
- `--dep-graph-format` - Write the dependency graph instead of a report: dot, or svg (needs Graphviz). See [Dependency Graph Export](#dependency-graph-export)
- `--dep-graph-types` - Packages in that graph: internal, external, stdlib (default: internal)
- `--save-report` - Save report to storage for historical tracking
- `--compare` - Compare with previous report from storage
- `--storage-backend` - Storage backend: file or sqlite (default: file)
- `--storage-path` - Custom storage path (default: ~/.cra)

### review

Step through the issues in a terminal, to fix, skip or ignore each one. See [Reviewing Issues](#reviewing-issues).

```bash
code-review-assistant review [path] [flags]
```

- `[path]` - Directory to analyze (default: current directory)
- `--language, -l`, `--project`, `--preset` - As in [`analyze`](#analyze)
- `--since` - Review only files changed since a ref, such as `--since=HEAD` for uncommitted changes
- `--branch` - Review only files changed since the merge-base with a branch
- `--changed-lines`, `--diff-context` - With `--since` or `--branch`, only issues in [changed code](#changed-lines-only)
- `--enable-coverage` - Run the tests for coverage issues too, again after every fix (default: false)
- `--config, -c` - Path to config file

### trends

Show how average complexity, issue count, coverage, lines and functions changed over the runs stored with `analyze --save-report`. Nothing is analyzed again, except with `--commits`, which analyzes [past commits](#trends-over-past-commits) instead.

```bash
code-review-assistant trends [path] [flags]
```

- `[path]` - The analyzed directory, the same one that was passed to `analyze` (default: current directory)
- `--last, -n` - How many of the latest stored runs to show (default: 10)
- `--commits` - Analyze this many of the last commits, or `all`, instead of reading stored runs
- `--every` - With `--commits`, analyze only one in this many commits (`10`), or the last one of each period (`7d`, `4w`)
- `--format, -f` - Output format: console, json, html, csv (default: console)
- `--output-file, -o` - Write output to file instead of stdout
- `--storage-backend` - Storage backend: file or sqlite (default: file)
- `--storage-path` - Custom storage path (default: ~/.cra)
- `--config, -c` - Path to config file

```
        DATE       | COMMIT  | BRANCH | AVG COMPLEXITY | ISSUES | COVERAGE | LINES  | FUNCTIONS
-------------------+---------+--------+----------------+--------+----------+--------+------------
  2026-12-05 09:30 | 46d4ac7 | main   | 4.02           | 167    | 62.8%    | 15,860 | 618
  2026-12-07 09:30 | 0690526 | main   | 3.94           | 171    | -        | 16,290 | 627
  2026-12-11 09:30 | 5f55277 | main   | 3.71           | 177    | 65.5%    | 17,150 | 645
```

- A trend compares the first and the latest run shown that measured the metric. Changes within `comparison.stable_threshold` (default: 5%) are stable.
- Complexity, issues and coverage are improving, stable or worsening. Lines and functions are increasing, stable or decreasing, since a bigger project is neither better nor worse.
- A metric that a run didn't measure, such as coverage when it was off, is shown as `-` and left out of the trend. With fewer than two values the trend is unknown.
- With fewer than two stored runs, the command says so and still exits with 0.
- The `storage` settings of the config file apply. The `output` settings don't, so `trends` never overwrites the report file of `analyze`.
- The HTML page is a single file without scripts or downloads.
- CSV has one row for each run, with the names of the JSON fields as columns. A missing value is empty.

#### Trends over past commits

```bash
code-review-assistant trends --commits 50                # every one of the last 50 commits
code-review-assistant trends --commits 500 --every 10    # one commit in 10
code-review-assistant trends --commits all --every 4w    # the last commit of each 4 weeks
```

Each commit is written to a temporary directory and analyzed there, so your files, index and branch stay as they are, and no git hooks run. The directory is removed at the end.

- **Commits**: those of the current branch. Only the first parent of a merge is followed, so a merged pull request counts once. Uncommitted changes are not included.
- **Settings**: the configuration of today applies to every commit, and so does the language it uses today. A change in the numbers comes from the code.
- **Regressions**: a commit is listed when it makes the average complexity, or the number of issues per 1,000 lines, more than `comparison.stable_threshold` (default: 5%) worse than the commit before. One commit rarely moves an average that much in a large project, so a lower threshold may be needed there.
- **Sampling** with `--every` can hide regressions, because a later commit can offset them before the next sample. When a sample is worse than the one before, the commits in between are searched for the one behind it, by halving the gap. That search can miss it, and the report then says so. The newest commit is always included.
- **Coverage** is not measured, since that would run the tests of every old commit. [Code churn](#code-churn) isn't either, so the issue counts leave out `high_churn`.
- **Nothing is saved**, so the same command analyzes the commits again. `--last` and the storage flags can't be combined with `--commits`.
- In CI, the history has to be there. With `actions/checkout`, set `fetch-depth: 0`.

#### Trends JSON

New fields may be added, but these keep their names and meaning:

```json
{
  "project_path": "/path/to/project",
  "stable_threshold": 5,
  "runs": [
    {
      "id": "0b9f3c1e-6a53-4f0e-9d0c-3f8f5f5c2a11",
      "timestamp": "2026-12-05T09:30:00Z",
      "git_commit": "46d4ac7...",
      "git_branch": "main",
      "preset": "",
      "coverage_incomplete": false,
      "metrics": {
        "average_complexity": 4.02,
        "issue_count": 167,
        "coverage": null,
        "total_lines": 15860,
        "total_functions": 618
      }
    }
  ],
  "trends": {
    "average_complexity": {
      "direction": "improving",
      "runs": 3,
      "first": 4.02,
      "latest": 3.71,
      "change": -0.31,
      "percent_change": -7.7
    }
  },
  "notes": []
}
```

- `runs` is ordered oldest first. A metric that a run didn't measure is `null`. `coverage_incomplete` is true when the coverage covers only part of the project.
- A run made with `--language all` also has `languages`, a list such as `["go", "python"]`. One made with `--project all` has `languages` and `projects`.
- `trends` has the same five keys as `metrics`. `direction` is `improving`, `stable`, `worsening`, `increasing`, `decreasing` or `unknown`, and `runs` counts the runs that measured the metric.
- `first` and `latest` are `null` when no run measured the metric, `change` when the direction is unknown, and `percent_change` also when the first value is 0.
- `notes` holds messages for people, such as too few runs or runs made with different presets.

With `--commits` there are more fields. Without it they are absent:

```json
{
  "source": "commits",
  "runs": [
    {
      "id": "dfe7e8f...",
      "timestamp": "2025-12-20T10:00:00Z",
      "git_commit": "dfe7e8f...",
      "author": "Ann",
      "subject": "Add storage",
      "metrics": { "average_complexity": 3.66, "issue_count": 108 },
      "changes": { "average_complexity": 0.27, "issue_count": 64 }
    }
  ],
  "regressions": [
    {
      "git_commit": "dfe7e8f...",
      "timestamp": "2025-12-20T10:00:00Z",
      "author": "Ann",
      "subject": "Add storage",
      "metric": "issues_per_1000_lines",
      "before": 11.06,
      "after": 17.09,
      "percent_change": 54.5
    }
  ]
}
```

- The example leaves out some fields: `metrics` and `changes` have the same five keys as above. `changes` is the difference from the run before, and the first run has none.
- `id` is the commit, `timestamp` is when it was committed, and `git_branch` is empty. The metrics of a commit without source files are `null`.
- `metric` is `average_complexity` or `issues_per_1000_lines`. `percent_change` is `null` when the value before was 0. With `--every`, a regression can be in a commit that is not in `runs`.

### install-hooks

Install git hooks that check code before each commit and push. See [Git Hooks](#git-hooks).

```bash
code-review-assistant install-hooks [path] [flags]
```

- `[path]` - Directory the hooks analyze (default: current directory)
- `--hook` - Hooks to install: `pre-commit`, `pre-push` (default: both)
- `--fail-on` - What blocks a commit or push: `error`, `warning` (and errors) or `none` (default: `error`)
- `--force` - Overwrite existing hooks, and allow a `core.hooksPath` outside the repository

### completion

Print the completion script for a shell: `bash`, `zsh`, `fish` or `powershell`. See [Shell Completion](#shell-completion).

```bash
code-review-assistant completion <shell>
```

### config validate

Check the config file, environment variables and preset without running an analysis. Exits with 0 when they are valid, even with warnings, and 3 when they are not. See [Checking the configuration](#checking-the-configuration).

```bash
code-review-assistant config validate [--config <file>] [--preset <name|path>]
```

### validate-rules

Check the [custom rules](#custom-rules) and list them. Exits with 3 when a rule, or another setting in the config file, can't be used.

```bash
code-review-assistant validate-rules [file]... [--config <file>] [--preset <name|path>]
code-review-assistant validate-rules --tree <file>...
```

- `[file]...` - Also run the enabled rules on these files and print the matches. A rule's file patterns are relative to the current directory
- `--tree` - Print the syntax tree of the files instead, to see what an AST rule's query can match

### config show

Print the effective configuration as YAML, after applying the preset, config file and environment variables. Other `analyze` flags are not included.

```bash
code-review-assistant config show [--config <file>] [--preset <name|path>]
```

### list-presets

List the built-in presets with their descriptions.

```bash
code-review-assistant list-presets
```

### show-preset

Print a preset's YAML: the embedded file for a built-in, or a custom preset file after validating it.

```bash
code-review-assistant show-preset <name|path>
```

## Example Output

### Console Output

```
Code Review Assistant - Analysis Report
============================================================

Project: /path/to/project
Analyzed: 2026-01-29 10:30:00

SUMMARY
------------------------------------------------------------
         METRIC             VALUE
------------------------+--------------
  Total Files            42
  Total Lines            5,234
  Code Lines             3,845 (73.5%)
  Comment Lines          892 (17.0%)
  Blank Lines            497 (9.5%)
  Total Functions        156
  Maintainability Index  88.3 (high)

AGGREGATE METRICS
------------------------------------------------------------
  Average Function Length       24.6 lines
  Function Length (95th %ile)   68 lines
  Comment Ratio                 17.0%
  Average Complexity            4.2
  Complexity (95th %ile)        12

ISSUES FOUND (15)
------------------------------------------------------------
⚠️  [WARNING] Function has high cyclomatic complexity
  File: internal/processor/transform.py:45
  Function: process_complex_data
  Complexity: 15 (threshold: 10)

⚠️  [WARNING] Function has too many parameters
  File: internal/server/handler.py:123
  Function: handle_request
  Parameters: 7 (threshold: 5)

ℹ️  [INFO] Magic number should be replaced with a named constant: 1000
  File: pkg/utils/helpers.py:42
  Function: calculate_limit

LARGEST FILES
------------------------------------------------------------
  1.  internal/server/handler.py         687 lines
  2.  pkg/database/migrations.py         542 lines
  3.  internal/api/routes.py             498 lines

MOST COMPLEX FUNCTIONS
------------------------------------------------------------
  1.  process_complex_data    CC=15  82 lines   internal/processor/transform.py
  2.  validate_input          CC=12  54 lines   pkg/validator/rules.py
  3.  handle_request          CC=11  95 lines   internal/server/handler.py

MAINTAINABILITY
------------------------------------------------------------
Overall: 88.3 (high)
Functions: 121 high, 33 medium, 2 low

Lowest functions:
  1.  handle_request        58.7 (low)     CC=11  95 lines  internal/server/handler.py:123
  2.  process_complex_data  61.0 (low)     CC=15  82 lines  internal/processor/transform.py:45
  3.  validate_input        68.4 (medium)  CC=12  54 lines  pkg/validator/rules.py:18

DUPLICATE CODE
------------------------------------------------------------
2.5% of the code lines are duplicated (98 of 3,845), in 3 groups

1. similar, 21 lines, 2 places
   internal/processor/transform.py:140-160
   internal/processor/batch.py:33-53
...

Analysis complete.
```

## Architecture

The tool follows a clean, extensible architecture with a language provider system:

```
CLI (Cobra) → Orchestrator → Language Provider → Parser → Analyzer → Reporter
                  ↓                  ↓               ↓         ↓          ↓
              Storage           Detector Runner  FileMetrics  Issues   Multiple
                  ↓                                  ↓                  Formats
              Comparison                         Coverage Runner
                                                 Dependency Analyzer
```

### Components

- **Language Provider**: Abstracts language-specific parsing and analysis
  - **Go Provider**: Uses Go's `go/ast` package
  - **Python Provider**: Uses tree-sitter for parsing
  - **JavaScript/TypeScript Provider**: Uses tree-sitter with TypeScript grammar
  - **Kotlin Provider**: Uses tree-sitter with Kotlin grammar
  - **Java Provider**: Uses tree-sitter with Java grammar
- **Parser**: Extracts metrics (LOC, functions, imports, complexity) per language
- **Analyzer**: Aggregates metrics, applies thresholds, coordinates sub-analyzers
  - **Detector Runner**: Language-specific anti-pattern detection
  - **Coverage Runner**: Language-specific test coverage (Go, Python, JavaScript/TypeScript, Kotlin, Java)
  - **Dependency Analyzer**: Language-specific dependency analysis (Go, Python, JavaScript/TypeScript, Kotlin, Java)
- **Reporter**: Formats and outputs results in console, Markdown, JSON, or HTML
- **Storage**: Persists reports for historical tracking (file or SQLite backend)
- **Comparator**: Compares current and previous reports, detects trends
- **Custom Rules**: Runs the config file's regular expressions and tree-sitter queries next to the detectors
- **Custom Metrics**: Calculates the config file's formulas once everything else is measured
- **Orchestrator**: Coordinates the complete analysis pipeline
- **Config**: Multi-level configuration (defaults → file → env → CLI flags)

All major components implement interfaces for easy testing and extensibility.

## Project Structure

```
code-review-assistant/
├── cmd/                          # CLI commands
│   ├── root.go
│   ├── analyze.go
│   ├── review.go
│   ├── trends.go
│   ├── validate_rules.go
│   └── watch.go
├── internal/
│   ├── language/                 # Language provider system
│   │   ├── language.go           # Core interfaces
│   │   ├── registry.go           # Language registration & detection
│   │   ├── golang/               # Go language support
│   │   │   ├── provider.go
│   │   │   └── detectors.go
│   │   ├── python/               # Python language support
│   │   │   ├── provider.go
│   │   │   ├── parser.go
│   │   │   ├── detectors.go
│   │   │   ├── coverage.go
│   │   │   ├── pytest_reports.go
│   │   │   ├── imports.go        # Import statements of a file
│   │   │   ├── resolver.go       # Finds the module that an import loads
│   │   │   ├── manifest.go       # pyproject.toml and requirements.txt
│   │   │   ├── packages.go       # Package names for imported modules
│   │   │   ├── stdlib.go         # Standard library modules
│   │   │   └── dependencies.go
│   │   ├── javascript/           # JavaScript/TypeScript language support
│   │   │   ├── provider.go
│   │   │   ├── parser.go
│   │   │   ├── detectors.go
│   │   │   ├── coverage.go
│   │   │   └── dependencies.go
│   │   ├── kotlin/               # Kotlin language support
│   │   │   ├── provider.go
│   │   │   ├── parser.go
│   │   │   ├── detectors.go
│   │   │   └── dependencies.go
│   │   ├── java/                 # Java language support
│   │   │   ├── provider.go
│   │   │   ├── parser.go
│   │   │   └── detectors.go
│   │   ├── treescore/            # Halstead volume from tree-sitter, for the maintainability index
│   │   └── jvm/                  # What Java and Kotlin share
│   │       ├── coverage.go       # Runs the tests with Gradle or Maven
│   │       ├── gradle.go
│   │       ├── report_list.go    # Asks Gradle where the reports are
│   │       ├── modules.go        # Modules of a Gradle build
│   │       ├── maven.go
│   │       ├── jacoco.go         # JaCoCo and Kover reports
│   │       ├── dependencies.go
│   │       └── lines.go
│   ├── problem/                  # Error messages with a code and a fix
│   ├── parser/                   # Go AST parsing (legacy, used by Go provider)
│   ├── analyzer/                 # Analysis and aggregation logic
│   │   └── detectors/            # Anti-pattern detectors
│   ├── astquery/                 # Tree-sitter queries and grammars for custom rules
│   ├── coverage/                 # Test coverage analysis (Go)
│   ├── dependencies/             # Dependency analysis (Go)
│   ├── duplicates/               # Finds code that is in more than one place
│   ├── comparison/               # Historical comparison logic
│   ├── reporter/                 # Report formatting
│   ├── formula/                  # Reads and calculates the formulas of custom metrics
│   ├── ignore/                   # The list of ignored issues, .cra-ignore
│   ├── review/                   # Interactive review of the issues
│   ├── maintainability/          # Maintainability index and its categories
│   ├── rules/                    # Custom rules from the config file
│   ├── storage/                  # Persistent storage
│   ├── git/                      # Git diffs, index, history and metadata
│   ├── hooks/                    # Git hook scripts and their installer
│   ├── source/                   # Reads the files to analyze (staged content for --staged)
│   ├── orchestrator/             # Pipeline coordination
│   ├── config/                   # Configuration management
│   ├── status/                   # Live status reporting
│   ├── logging/                  # The debug log
│   ├── watch/                    # Reports changed files for --watch
│   ├── notify/                   # Desktop notifications
│   └── constants/                # Shared constants
├── docs/
│   ├── ast-rules.md              # How to write AST rules
│   └── errors.md                 # Error codes and how to fix each
├── examples/                     # Sample reports, workflows, AST rules and custom metrics
├── testdata/
│   ├── sample/                   # Go test fixtures
│   ├── python/                   # Python test fixtures
│   ├── python-deps/              # Python project with a circular import
│   ├── javascript/               # JavaScript/TypeScript test fixtures
│   ├── kotlin/                   # Kotlin test fixtures
│   └── java/                     # Java test fixtures
├── main.go
└── README.md
```

## Development

### Running Tests

```bash
# Run all tests (fast - skips slow integration tests)
go test -short ./...

# Run all tests including slow integration tests
go test ./...

# Run with coverage
go test -short -cover ./...

# Generate HTML coverage report
go test -short -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

### Adding a New Language

1. Create a new package under `internal/language/<lang>/`
2. Implement the `language.Language` interface:
   - `Name()` - Language identifier (e.g., "typescript")
   - `DisplayName()` - Human-readable name (e.g., "TypeScript")
   - `Extensions()` - File extensions (e.g., []string{".ts", ".tsx"})
   - `DefaultExcludePatterns()` - Language-specific excludes
   - `Parser()` - Returns a `parser.Parser` implementation. Call `treescore.Score` for each function, for its maintainability index
   - `DetectorRunner()` - Returns anti-pattern detector
   - `CoverageRunner()` - Returns coverage analyzer (or nil)
   - `DependencyAnalyzer()` - Returns dependency analyzer (or nil)
3. Register in `init()` via `language.Register(&YourLanguage{})`
4. Import the package in `internal/orchestrator/orchestrator.go`
5. Update language detection in `internal/language/registry.go`
6. Add its tree-sitter grammar to `internal/astquery/grammar.go`, for custom AST rules

## CI/CD Integration

The JSON output format makes it easy to integrate with CI/CD pipelines:

```yaml
# GitHub Actions example
- name: Analyze Code Quality
  run: |
    code-review-assistant analyze . \
      --format json \
      --output-file report.json \
      --save-report \
      --compare
```

## Troubleshooting

### Error Messages

When CRA can't run, it says on stderr what is wrong and how to fix it:

```
Error: invalid --format value "jsn" (did you mean json?) [CRA-E102]
  Fix: use console, markdown, json, html or sarif
  More: https://github.com/daniel-munoz/code-review-assistant/blob/main/docs/errors.md#cra-e102
```

[Error codes](docs/errors.md) explains each code. The codes don't change between versions, but the wording can. `CRA-E900` is for errors that CRA has no advice for, and shows the original error. For the others, the original error is in the [debug log](#debug-logging).

### Debug Logging

A log shows what CRA does and how long each part takes, for when a run is slow, fails or leaves out a file. There is none unless you ask for it. For a bug report, write one to a file:

```bash
code-review-assistant analyze . --log-file cra.log
```

These flags work with every command:

| Flag | Values | Default |
|---|---|---|
| `--log-level` | `error`, `warn`, `info`, `debug`, `trace` | `debug` with `--log-file`, otherwise no log |
| `--log-file` | A path. The file is replaced on each run | The log goes to stderr |
| `--log-format` | `text`, `json` | `text` |

Each level adds to the ones before it:

| Level | Adds |
|---|---|
| `error`, `warn` | The errors and warnings that CRA prints. For an error, the code and the original error from the system or a library too. Warnings are on stderr already, so the log only repeats them in a file |
| `info` | Start and end of each phase, with its duration and counts |
| `debug` | Each parsed file, the total time of each detector, the commands that CRA runs, and its choices, such as the language and config file |
| `trace` | Each file and directory that an exclude pattern leaves out, and the time of the checks on each file |

```
time=2026-12-29T21:51:12.507Z level=INFO msg=end component=parse duration=28.524ms files=207 failed=0
time=2026-12-29T21:51:12.661Z level=DEBUG msg=parsed component=parse file=internal/git/diff.go duration=626µs
time=2026-12-29T21:51:12.696Z level=DEBUG msg=detector component=detectors name=nesting_depth duration=3.257ms calls=1550 issues=0
```

- Files are checked at the same time, so the times of the detectors can add up to more than the phase took. Each custom regex rule has its own time. AST rules have one together, `ast rules`, because they run as one query.
- With `--language all` or `--project all`, `run` names the language or project of a line. With `trends --commits`, `commit` is the commit. Lines about commands have the directory instead, as `dir`.
- In JSON, durations are in milliseconds, as `duration_ms`.
- The report on stdout has no log lines in it. With the log on stderr there is no live status line, and `--watch` doesn't clear the terminal. Warnings are on stderr too, so use `--log-file` for a file with nothing but JSON.
- `review` needs `--log-file`, since it draws on the terminal.
- A log has file paths, commands and settings. It has no source code, except that a copied warning can quote a few words of a file that failed to parse, or the output of tests that failed. Have a look before you attach one to a public issue.

### Language Detection Fails

If auto-detection doesn't find your project language:

```bash
# Use explicit language selection
code-review-assistant analyze . --language python
```

Or add a manifest file (`go.mod`, `requirements.txt`, etc.) to your project root.

### CGO Errors During Build

Python support requires tree-sitter which needs CGO:

```bash
# Ensure CGO is enabled
CGO_ENABLED=1 go build -o code-review-assistant

# On macOS, install Xcode command line tools
xcode-select --install

# On Linux, install build-essential
sudo apt-get install build-essential
```

### Exclude Generated Files

Add to .cra.yaml or use CLI:

```bash
code-review-assistant analyze . --exclude "generated/**" --exclude "**/*.pb.go"
```

### Java, Kotlin and Language Detection

Gradle and Maven projects can hold Java, Kotlin or both. CRA detects the language
with the most source files, not counting tests and build output, and Kotlin if both
have as many. Use `--language java` or `--language kotlin` to choose, or
`--language all` for both.

A project that also has a `package.json` (e.g. for tooling or a frontend in the same
repo) is detected as JavaScript, since that file is checked first.

### Storage Issues

If you encounter storage errors, try using a custom path:

```bash
code-review-assistant analyze . --save-report --storage-path /custom/path
```

## Roadmap

Future enhancements will be prioritized based on user feedback:

- Additional language support (Rust, C#, etc.)
- Multi-repository analysis
- Custom rules engine with plugin support

Have a feature request? [Open an issue](https://github.com/daniel-munoz/code-review-assistant/issues) to let us know!

## Support

For questions, bugs and ideas about the command line tool or the GitHub Action, [open an issue](https://github.com/daniel-munoz/code-review-assistant/issues). For a bug, add the CRA version, the command or workflow step you ran, and a [debug log](#debug-logging) if you can. Issues are public, so check the log for private paths first.

## Contributing

Contributions are welcome! Please feel free to submit issues or pull requests.

## License

MIT License - see LICENSE.md for details

## Author

Daniel Munoz
