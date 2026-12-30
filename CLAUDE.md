# CLAUDE.md

Code Review Assistant (CRA) is a Go CLI that analyzes a codebase and reports on size, complexity, anti-patterns, test coverage and dependencies. It supports Go, Python, JavaScript/TypeScript, Kotlin and Java, and writes console, Markdown, JSON, HTML or SARIF reports. It can also save reports and compare runs, or analyze only the files a git diff touches. See `README.md` for flags and configuration.

## Build and test

CGO must be enabled and a C compiler installed (tree-sitter and SQLite need them). The Go version is in `go.mod`.

```bash
go build ./...
go test -short ./...    # skips the slow coverage-runner tests
go test ./...           # everything; this is what CI runs
go test . -run TestIntegration_ErrorHandling    # one test

# Run CRA on this repo, or only on what the branch changed (commit first)
go run . analyze .
go run . analyze . --branch=origin/main --fail-on=error
```

## Package layout

A run goes `cmd` → `orchestrator` → language provider (parse) → `analyzer` → `reporter`, with optional `storage` and `comparison`.

| Path | What it holds |
|------|---------------|
| `main.go`, `cmd/` | Entry point, Cobra commands, flags, exit codes |
| `internal/orchestrator/` | Runs the pipeline, including diff mode, `--language all` (`languages.go`), `--project` (`projects.go`), past commits (`commits.go`) and `--watch` (`watch.go`, with unchanged files kept in memory by `reuse.go`) |
| `internal/language/` | `Language` interface, registry, auto-detection |
| `internal/language/{golang,python,javascript,kotlin,java}/` | One provider per language |
| `internal/language/jvm/` | What Java and Kotlin share: coverage with Gradle and Maven, JaCoCo reports, package dependencies |
| `internal/language/treescore/` | Scores tree-sitter functions for the maintainability index. The Go parser has its own version |
| `internal/maintainability/` | The index's formula, token counter and categories |
| `internal/problem/` | Errors for the user: message, code and fix, "did you mean", and mistakes in YAML |
| `internal/parser/` | Shared file metrics and exclude patterns, plus the Go parser |
| `internal/monorepo/` | Finds the projects of a repository for `--project`, and rebases exclude patterns to them |
| `internal/analyzer/` | Applies thresholds, aggregates metrics, collects issues |
| `internal/analyzer/detectors/` | Shared `Issue` type and the Go detectors |
| `internal/rules/` | Runs the custom rules from the config file next to the detectors |
| `internal/formula/` | Parses, checks and calculates the formulas of `custom_metrics`. The names that they can use are in `names.go`, and `internal/analyzer/metric_scope.go` has their numbers |
| `internal/ignore/` | Reads and extends `.cra-ignore`, and matches issues against it |
| `internal/review/` | The interactive `review` command: its list of issues, keys, code view and editor |
| `internal/astquery/` | Tree-sitter queries for the custom AST rules, with a grammar per language |
| `internal/duplicates/` | Finds statements with the same structure in more than one place. It reads all languages through the grammars of `astquery`; a new one needs its node kinds in `read.go` |
| `internal/suggest/` | Finds what to extract, group or flatten for `--suggestions`. It reads all languages through the grammars of `astquery`; a new one needs its node kinds in `kinds.go`, `handlers.go` and `nesting.go` |
| `internal/coverage/`, `internal/dependencies/` | Shared result types and the Go implementations |
| `internal/config/` | Config loading and presets (`presets/*.yaml`) |
| `internal/constants/` | Default thresholds |
| `internal/reporter/` | One reporter per output format |
| `internal/storage/`, `internal/comparison/` | Report history (file or SQLite) and run-to-run comparison |
| `internal/source/` | Reads the files to analyze, with staged content in place of the disk for `--staged` |
| `internal/hooks/` | Git hook scripts and their installer |
| `internal/git/`, `internal/parallel/`, `internal/status/` | Git diff, metadata, history (for churn and authors), blame, people and past commits, worker pool, live progress |
| `internal/logging/` | The debug log of `--log-level` and `--log-file`. A nil `*Logger` is off |
| `internal/watch/`, `internal/notify/` | File changes with debounce, and desktop notifications, for `--watch` |
| `testdata/` | Fixtures per language (Go is in `sample/`, several languages together in `polyglot/`) |

With `--language all` or `--project all`, each language of each project gets its own pipeline and `internal/analyzer/combine.go` merges the results. A new field in `AnalysisResult`, or in one of its reports, has to be merged there too, unless it is added to the merged result, like blame, authors and duplicates.

Tests sit next to the code. The CLI and end-to-end tests are the `*_test.go` files in the root.

## Adding an error

An error that the user can fix is a `problem.Error`, with what went wrong, a code and what to do. `cmd/root.go` prints it. Any other error gets `CRA-E900` and looks like a bug to the user.

1. Use `problem.New` with the closest code in `internal/problem/codes.go`, and `Because` for the original error, which only goes to the log. `problem.UnknownValue`, `Unwritable` and `Unreadable` cover the common cases.
2. For a new code, add it to `Codes` and a section to `docs/errors.md`. Never change or reuse a code.
3. Add a case to `errors_cli_test.go`.

A notice that doesn't stop the run has no code. Print the error in it with `problem.Line`, which includes the fix.

## Adding a detector

Detectors are written per language because each works on its own AST.

1. Write the detector.
   - **Go:** implement `Detector` in a new file in `internal/analyzer/detectors/` and add it to `NewRegistry` in `detector.go`.
   - **Other languages:** add a function to `internal/language/<lang>/detectors.go` and call it from that file's `RunDetectors` flow.
2. Return `detectors.Issue` values with a snake_case `Type`. Reuse the existing type if another language already has the same check. For an issue about a whole function, set `EndLine` too: `--changed-lines` needs it to match edits in the body.
   Call the check through `timings.Run`, which gives it a time in the debug log. Go detectors get that from the registry.
3. For a new issue type, add it to `BuiltinIssueTypes` in `internal/constants/issue_types.go` (custom rules can't use those names), to `sarifRuleCatalog` in `internal/reporter/sarif.go` (rule IDs must stay stable across releases) and to the label maps in `console_formatters.go` and `html_data.go`.
4. For a new setting, add:
   - the default in `internal/constants/thresholds.go`
   - the field, default and override merge in `internal/config/config.go`
   - its limits or valid options in `internal/config/settings.go` (required for numbers)
   - the field in `internal/config/presets.go` and a value in all three `internal/config/presets/*.yaml`
   - the documented option in `config/config.yaml`, the template in `cmd/init.go`, and `README.md`
5. Add a case to the language's `testdata/` fixture and a test that covers both a hit and a near miss.

## Adding a language

`internal/language/kotlin/` is the most complete tree-sitter example to copy.

1. Create `internal/language/<lang>/` and implement `language.Language` from `internal/language/language.go`. `CoverageRunner` and `DependencyAnalyzer` may return nil if unsupported. Read source files with `source.ReadFile`, not `os.ReadFile`, or `--staged` will analyze the wrong content. Call `treescore.Score` once the other metrics of a function are set, or it has no maintainability index.
2. Call `language.Register` in the package's `init()`.
3. Add a blank import in `internal/orchestrator/orchestrator.go`. Without it the language is never registered.
4. Add its manifest files to `DetectLanguage` in `internal/language/registry.go`, and to `manifests` in `internal/monorepo/finder.go` if one makes a directory a project. Order is priority: the first match wins. Java and Kotlin share their manifest files, so `detectJVMLanguages` counts source files.
5. Add the name to the lists in `internal/config/settings.go`, `cmd/analyze.go`, `cmd/init.go`, `config/config.yaml`, `action.yml` and `README.md`.
6. Add its tree-sitter grammar to `grammars` and `Languages` in `internal/astquery/grammar.go`, for the custom AST rules and duplicate code, its extensions to `docs/ast-rules.md`, and the kinds of nodes that are literals, blocks and imports to `roles` in `internal/duplicates/read.go`. For `--suggestions`, add its nodes to `internal/suggest/` and its fixtures to `TestMeasuresLikeTheReports`, which compares complexity and nesting with the parser and detector. If its coverage results are for packages and not for files, implement `language.CoverageLocator`, or custom metrics have no `coverage` for its files.
7. Add fixtures under `testdata/<lang>/` and tests for the parser, detectors and detection.
