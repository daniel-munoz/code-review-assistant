package analyzer

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/daniel-munoz/code-review-assistant/internal/parallel"
	"github.com/daniel-munoz/code-review-assistant/internal/source"
)

// BlameReport counts the issues by the author of the commit that introduced
// them. Issues without a file are not in it. It is nil, and absent from JSON,
// for runs without --include-blame.
type BlameReport struct {
	Authors     []*AuthorIssues `json:"authors"` // Most issues first
	Uncommitted int             `json:"uncommitted_issues,omitempty"`
	Unknown     int             `json:"unknown_issues,omitempty"` // The history doesn't reach back far enough, or can't be read
}

// AuthorIssues is how many issues one author introduced.
type AuthorIssues struct {
	Author   string `json:"author"`
	Issues   int    `json:"issues"`
	Errors   int    `json:"errors"`
	Warnings int    `json:"warnings"`
	Info     int    `json:"info"`
}

// LineBlamer finds the commits behind the lines of a file. git.Blamer is one.
type LineBlamer interface {
	Blame(path string, content []byte, ranges []git.LineRange) ([]git.BlamedLines, error)
}

// AddBlame finds out who introduced and last changed what each issue is about.
// It reads the history of a file once for all issues in it, and of several
// files at a time. progress, if any, is called after each file. It returns an
// error for each file that it can't do; the others are done.
func AddBlame(result *AnalysisResult, blamer LineBlamer, workers int, progress func(done, total int)) []error {
	byFile := map[string][]*Issue{}
	var files []string
	for _, issue := range result.Issues {
		issue.Blame = nil
		if issue.File == "" {
			continue
		}
		if byFile[issue.File] == nil {
			files = append(files, issue.File)
		}
		byFile[issue.File] = append(byFile[issue.File], issue)
	}

	var lock sync.Mutex
	done := 0
	errs := parallel.ProcessAll(workers, files, func(file string) error {
		err := blameFile(file, byFile[file], blamer)
		lock.Lock()
		defer lock.Unlock()
		done++
		if progress != nil {
			progress(done, len(files))
		}
		return err
	})
	result.Blame = newBlameReport(result.Issues)
	return slices.DeleteFunc(errs, func(err error) bool { return err == nil })
}

// blameFile adds the blame to the issues, which are all in the file.
func blameFile(file string, issues []*Issue, blamer LineBlamer) error {
	content, err := source.ReadFile(file)
	if err != nil {
		return err
	}
	total := git.CountLines(content)
	var ranges []git.LineRange
	for _, issue := range issues {
		if r := issueLines(issue, total); r.Start <= r.End {
			ranges = append(ranges, r)
		}
	}
	var lines []git.BlamedLines
	if len(ranges) > 0 { // Without any, git would read the whole file
		lines, err = blamer.Blame(file, content, ranges)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	for _, issue := range issues {
		issue.Blame = blameLines(lines, issueLines(issue, total))
	}
	return nil
}

// issueLines returns the lines that an issue is about, in a file with the
// given number of lines. The range is empty if the file doesn't have them.
func issueLines(issue *Issue, total int) git.LineRange {
	switch {
	case issue.Line == 0:
		return git.LineRange{Start: 1, End: total}
	case issue.EndLine < issue.Line, issue.Type == "too_many_parameters": // The body has no part in it
		return git.LineRange{Start: issue.Line, End: min(issue.Line, total)}
	}
	return git.LineRange{Start: issue.Line, End: min(issue.EndLine, total)}
}

// blameLines finds the commits for the lines in r. It returns nil if they are
// all older than the history.
func blameLines(lines []git.BlamedLines, r git.LineRange) *IssueBlame {
	counts := map[*git.BlameCommit]int{}
	for _, l := range lines {
		if count := min(l.End, r.End) - max(l.Start, r.Start) + 1; count > 0 {
			counts[l.Commit] += count
		}
	}
	commits := slices.Collect(maps.Keys(counts))
	known := slices.DeleteFunc(slices.Clone(commits), func(c *git.BlameCommit) bool { return c.CutOff })
	if len(known) == 0 {
		return nil
	}
	latest := slices.MaxFunc(known, byAge)
	most := slices.MaxFunc(commits, func(a, b *git.BlameCommit) int {
		return cmp.Or(cmp.Compare(counts[a], counts[b]), byAge(b, a)) // The older one wins a tie
	})
	blame := &IssueBlame{LastChanged: lineChange(latest)}
	if !most.CutOff {
		blame.Introduced = lineChange(most)
	}
	return blame
}

// byAge sorts older commits first, and lines that aren't committed last.
func byAge(a, b *git.BlameCommit) int {
	if (a.Hash == "") != (b.Hash == "") {
		return cmp.Compare(b.Hash, a.Hash)
	}
	return cmp.Or(a.Time.Compare(b.Time), cmp.Compare(a.Hash, b.Hash))
}

func lineChange(commit *git.BlameCommit) *LineChange {
	return &LineChange{Commit: commit.Hash, Author: commit.Author, Date: commit.Time, Uncommitted: commit.Hash == ""}
}

func newBlameReport(issues []*Issue) *BlameReport {
	report := &BlameReport{Authors: []*AuthorIssues{}}
	byName := map[string]*AuthorIssues{}
	for _, issue := range issues {
		switch {
		case issue.File == "":
			continue
		case issue.Blame == nil || issue.Blame.Introduced == nil:
			report.Unknown++
			continue
		case issue.Blame.Introduced.Uncommitted:
			report.Uncommitted++
			continue
		}
		name := issue.Blame.Introduced.Author
		author := byName[name]
		if author == nil {
			author = &AuthorIssues{Author: name}
			byName[name] = author
			report.Authors = append(report.Authors, author)
		}
		author.count(issue.Severity)
	}
	slices.SortFunc(report.Authors, func(a, b *AuthorIssues) int {
		return cmp.Or(cmp.Compare(b.Issues, a.Issues), cmp.Compare(a.Author, b.Author))
	})
	return report
}

func (a *AuthorIssues) count(severity string) {
	a.Issues++
	switch severity {
	case "error":
		a.Errors++
	case "warning":
		a.Warnings++
	case "info":
		a.Info++
	}
}

// over returns a report on the given issues, or nil for a run without blame.
func (r *BlameReport) over(issues []*Issue) *BlameReport {
	if r == nil {
		return nil
	}
	return newBlameReport(issues)
}
