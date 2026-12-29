package orchestrator

import (
	"crypto/sha256"
	"slices"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/duplicates"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/daniel-munoz/code-review-assistant/internal/parallel"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
	"github.com/daniel-munoz/code-review-assistant/internal/source"
)

// addDuplicates looks for code that is in several places, and adds an issue for
// each group of them. It compares the files of the whole run, so that it finds
// what projects have in common. In a diff-based run it reads the unchanged
// files too, and reports the groups that the change has a part in.
func (o *Orchestrator) addDuplicates(result *analyzer.AnalysisResult, targetPath string) {
	if !o.wantsDuplicates() || len(result.Files) == 0 {
		return
	}
	o.status.Update("[DUPLICATES] Comparing the code...")
	files := o.filesOf(result)
	if o.config.Analysis.Diff.Enabled() {
		var err error
		if files, err = o.projectFiles(targetPath); err != nil {
			o.note("Note: duplicates skipped: %v\n", err)
			return
		}
	}
	files = o.readCode(files)

	cfg := &o.config.Analysis
	opts := analyzer.DuplicateOptions{
		Limits:    duplicates.Limits{Lines: cfg.DuplicateMinLines, Tokens: cfg.DuplicateMinTokens},
		Root:      targetPath,
		Functions: o.functionsOf(),
		Ignore: func(issues []*analyzer.Issue) (kept, ignored []*analyzer.Issue) {
			return o.ignore.Filter(issues, o.Origin(targetPath))
		},
	}
	if result.Scope != nil && result.Scope.Lines != nil {
		scope := result.Scope.Lines
		opts.Touches = func(issue *analyzer.Issue) bool { return isInChangedLines(issue, scope.Changed, scope.Context) }
	}
	analyzer.AddDuplicates(result, files, opts)
}

func (o *Orchestrator) wantsDuplicates() bool {
	switch cfg := &o.config.Analysis; partialRun(o.config) {
	case "":
		return cfg.EnableDuplicates
	case "diff":
		return cfg.Diff.WithDuplicates && o.config.Output.DepGraphFormat == ""
	}
	return false
}

// allRuns returns the runs that parse files: those that this one holds, or itself.
func (o *Orchestrator) allRuns() []*Orchestrator {
	if o.runs != nil {
		return o.runs
	}
	return []*Orchestrator{o}
}

// filesOf returns the files in the result, without their code.
func (o *Orchestrator) filesOf(result *analyzer.AnalysisResult) []analyzer.SourceFile {
	files := make([]analyzer.SourceFile, 0, len(result.Files))
	for _, file := range result.Files {
		language := file.Language
		if language == "" {
			language = o.lang.Name()
		}
		files = append(files, analyzer.SourceFile{Path: file.Path, Language: language, Projects: file.Projects})
	}
	return files
}

// projectFiles returns all the files that a full run would analyze, without
// their code. With --staged, those are the files in the index.
func (o *Orchestrator) projectFiles(targetPath string) ([]analyzer.SourceFile, error) {
	find := func(run *Orchestrator) []string { return run.findFiles(targetPath) }
	if git.Mode(o.config.Analysis.Diff.Mode) == git.ModeStaged {
		tracked, err := git.IndexFiles(targetPath)
		if err != nil {
			return nil, err
		}
		find = func(run *Orchestrator) []string { return run.filterChanged(targetPath, tracked) }
	}
	var files []analyzer.SourceFile
	index := map[string]int{}
	for _, run := range o.allRuns() {
		for _, path := range find(run) {
			i, seen := index[path]
			if !seen {
				i = len(files)
				index[path] = i
				files = append(files, analyzer.SourceFile{Path: path, Language: run.lang.Name()})
			}
			if o.allProjects() && !slices.Contains(files[i].Projects, run.project.Name) {
				files[i].Projects = append(files[i].Projects, run.project.Name)
			}
		}
	}
	return files, nil
}

func (o *Orchestrator) findFiles(targetPath string) []string {
	var files []string
	for _, dir := range o.sourceDirs(targetPath) {
		// What can't be read is in no report on the whole project either
		found, _ := parser.FindFiles(dir.path, parser.FileFilter{Exclude: dir.exclude, Extensions: o.lang.Extensions()})
		files = append(files, found...)
	}
	return files
}

// readCode returns the files with their code. It leaves out those that can't be
// read or parsed, which the rest of the run reports.
func (o *Orchestrator) readCode(files []analyzer.SourceFile) []analyzer.SourceFile {
	read := parallel.ProcessAll(o.config.Analysis.Workers, files, func(file analyzer.SourceFile) analyzer.SourceFile {
		if content, err := source.ReadFile(file.Path); err == nil {
			file.Code = o.codeOf(file, content)
		}
		return file
	})
	return slices.DeleteFunc(read, func(file analyzer.SourceFile) bool { return file.Code == nil })
}

// codeOf parses the content of a file, or returns what the last run found if
// this is for watching and the file is the same. Nil means a failure.
func (o *Orchestrator) codeOf(file analyzer.SourceFile, content []byte) *duplicates.Code {
	key, hash := fileKey{file.Language, file.Path}, sha256.Sum256(content)
	if o.reuse != nil {
		if code := o.reuse.codeOf(key, hash); code != nil {
			return code
		}
	}
	code, err := duplicates.Read(file.Language, file.Path, content)
	if err != nil {
		return nil
	}
	if o.reuse != nil {
		o.reuse.keepCode(key, hash, code)
	}
	return code
}

// functionsOf returns a function that parses files which are not in the result,
// to name the functions in them. It parses each one once.
func (o *Orchestrator) functionsOf() func(analyzer.SourceFile) []*parser.FunctionMetrics {
	parsed := map[string][]*parser.FunctionMetrics{}
	return func(file analyzer.SourceFile) []*parser.FunctionMetrics {
		functions, done := parsed[file.Path]
		if done {
			return functions
		}
		for _, run := range o.allRuns() {
			if run.lang.Name() != file.Language {
				continue
			}
			if metrics, err := run.parser.ParseFile(file.Path); err == nil {
				functions = metrics.Functions
			}
			break
		}
		parsed[file.Path] = functions
		return functions
	}
}
