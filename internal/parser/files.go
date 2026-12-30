package parser

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/daniel-munoz/code-review-assistant/internal/parallel"
	"github.com/daniel-munoz/code-review-assistant/internal/status"
)

// parseResult holds the result of parsing a single file.
type parseResult struct {
	metrics *FileMetrics
	err     error
}

// FileFilter picks the files to parse in a directory: those that have one of
// the extensions and match no exclude pattern.
type FileFilter struct {
	Exclude    []string
	Extensions []string

	Excluded func(path string) // Called for each file and directory that matches a pattern; can be nil
}

func (f FileFilter) excludes(path, rootPath string) bool {
	excluded := ShouldExclude(path, rootPath, f.Exclude)
	if excluded && f.Excluded != nil {
		f.Excluded(path)
	}
	return excluded
}

// ParseTree finds the files under rootPath that filter picks and parses them
// with p.
//
// It's the shared implementation of Parser.ParseDirectory. workers and errors
// are handled as in ParseFiles. With one worker, files are parsed in the order
// they are found.
func ParseTree(p Parser, rootPath string, filter FileFilter, workers int, statusReporter status.Reporter) ([]*FileMetrics, []error) {
	statusReporter.Update("[PARSE] Discovering files...")
	paths, errs := FindFiles(rootPath, filter)
	metrics, parseErrs := parseAll(p, paths, workers, "[PARSE] Parsing files", statusReporter)
	return metrics, append(errs, parseErrs...)
}

// FindFiles lists the files to parse under rootPath. Paths that can't be read
// are reported and skipped.
func FindFiles(rootPath string, filter FileFilter) ([]string, []error) {
	var paths []string
	var errs []error

	err := filepath.Walk(rootPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			errs = append(errs, fmt.Errorf("error accessing path %s: %w", path, err))
			return nil
		}
		if info.IsDir() {
			if filter.excludes(path, rootPath) {
				return filepath.SkipDir
			}
			return nil
		}
		if HasMatchingExtension(path, filter.Extensions) && !filter.excludes(path, rootPath) {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		errs = append(errs, fmt.Errorf("error walking directory: %w", err))
	}
	return paths, errs
}

// ParseFiles parses an explicit list of files with p, in parallel.
//
// It's the file-list counterpart of Parser.ParseDirectory, used when the files
// to analyze are already known (diff mode). The caller is responsible for
// extension and exclude filtering. workers follows the usual convention
// (0 = runtime.NumCPU, 1 = sequential). Parse errors are collected and don't
// stop the other files. Result order is not guaranteed.
func ParseFiles(p Parser, paths []string, workers int, statusReporter status.Reporter) ([]*FileMetrics, []error) {
	return parseAll(p, paths, workers, "[PARSE] Parsing changed files", statusReporter)
}

// parseAll parses paths with p and reports progress under the given label.
func parseAll(p Parser, paths []string, workers int, label string, statusReporter status.Reporter) ([]*FileMetrics, []error) {
	progress := parallel.NewProgressReporter(statusReporter, label, len(paths))
	results := parallel.ProcessAll(workers, paths, func(path string) parseResult {
		metrics, err := p.ParseFile(path)
		progress.RecordProgress(filepath.Base(path))
		if err != nil {
			return parseResult{err: fmt.Errorf("error parsing %s: %w", path, err)}
		}
		return parseResult{metrics: metrics}
	})

	var metrics []*FileMetrics
	var errs []error
	for _, r := range results {
		if r.err != nil {
			errs = append(errs, r.err)
		} else if r.metrics != nil {
			metrics = append(metrics, r.metrics)
		}
	}
	return metrics, errs
}
