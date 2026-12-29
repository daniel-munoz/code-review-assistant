package analyzer

import (
	"cmp"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/daniel-munoz/code-review-assistant/internal/parallel"
	"github.com/daniel-munoz/code-review-assistant/internal/source"
)

// AuthorReport is what each author did to the analyzed files. It is nil, and
// absent from JSON, for runs without --include-authors.
type AuthorReport struct {
	Active  map[int]int    `json:"active"`  // Authors with commits, by the length of the period in days
	Authors []*AuthorStats `json:"authors"` // Most commits first

	// Current lines that belong to nobody
	UncommittedLines int `json:"uncommitted_lines,omitempty"`
	UnknownLines     int `json:"unknown_lines,omitempty"` // Older than a shallow clone

	ShallowClone bool `json:"shallow_clone,omitempty"` // Commits are missing
}

// AuthorStats is what one author did.
type AuthorStats struct {
	Author string `json:"author"`
	AuthorChanges
	LinesOwned       int     `json:"lines_owned"`       // Current lines that the author last changed
	OwnershipPercent float64 `json:"ownership_percent"` // Of all current lines

	// Functions are those where the author wrote more of the current lines than
	// anyone else.
	Functions         int     `json:"functions"`
	AverageComplexity float64 `json:"average_complexity"` // Of those functions

	Periods map[int]AuthorChanges `json:"periods"` // By length in days
}

// AuthorChanges adds up the commits of an author.
type AuthorChanges struct {
	Commits      int `json:"commits"`
	LinesAdded   int `json:"lines_added"`
	LinesRemoved int `json:"lines_removed"`
	FilesTouched int `json:"files_touched"`
}

// FileOwner is an author who last changed some of the current lines of a file.
type FileOwner struct {
	Author  string  `json:"author"`
	Lines   int     `json:"lines"`
	Percent float64 `json:"percent"`
}

// AuthorSource is where author metrics come from.
type AuthorSource struct {
	Root    string       // What the paths in History are relative to
	History *git.History // With ByCommit, and without a limit
	People  *git.People
	Blamer  LineBlamer
	Now     time.Time // The end of the periods
}

// AddAuthors measures what each author did to the files of the result, and who
// owns the lines in them. It reads the blame of several files at a time.
// progress, if any, is called after each file. It returns an error for each file
// without owners.
func AddAuthors(result *AnalysisResult, from *AuthorSource, workers int, progress func(done, total int)) []error {
	totals := &authorTotals{people: from.People, stats: map[*git.Person]*authorTotal{}}
	totals.addCommits(result.Files, from)

	blames := make([][]git.BlamedLines, len(result.Files))
	errs := processFiles(workers, len(result.Files), progress, func(i int) (err error) {
		blames[i], err = blameWholeFile(result.Files[i].Path, from.Blamer)
		return err
	})
	for i, file := range result.Files { // In order, so that people get the same numbers every time
		totals.addOwners(file, blames[i])
	}
	result.Authors = totals.report()
	result.Authors.ShallowClone = from.History.Shallow
	return errs
}

func blameWholeFile(path string, blamer LineBlamer) ([]git.BlamedLines, error) {
	content, err := source.ReadFile(path)
	if err != nil || len(content) == 0 {
		return nil, err
	}
	lines, err := blamer.Blame(path, content, nil)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return lines, nil
}

// processFiles does something with each of count files, several at a time, and
// returns the errors.
func processFiles(workers, count int, progress func(done, total int), do func(i int) error) []error {
	indexes := make([]int, count)
	for i := range indexes {
		indexes[i] = i
	}
	counter := &progressCounter{total: count, report: progress}
	errs := parallel.ProcessAll(workers, indexes, func(i int) error {
		defer counter.add()
		return do(i)
	})
	return slices.DeleteFunc(errs, func(err error) bool { return err == nil })
}

// progressCounter reports how many files are done, one report at a time.
type progressCounter struct {
	lock        sync.Mutex
	done, total int
	report      func(done, total int)
}

func (c *progressCounter) add() {
	c.lock.Lock()
	defer c.lock.Unlock()
	c.done++
	if c.report != nil {
		c.report(c.done, c.total)
	}
}

// authorTotals adds up the numbers of each person.
type authorTotals struct {
	people *git.People
	stats  map[*git.Person]*authorTotal

	lines, uncommitted, unknown int
}

type authorTotal struct {
	all        changeTotal
	periods    map[int]*changeTotal
	owned      int
	functions  int
	complexity int
}

type changeTotal struct {
	AuthorChanges
	files map[string]bool
}

func (c *changeTotal) add(files map[string]git.FileChanges) {
	c.Commits++
	for path, change := range files {
		c.LinesAdded += change.Added
		c.LinesRemoved += change.Removed
		c.files[path] = true
	}
}

func (c *changeTotal) changes() AuthorChanges {
	changes := c.AuthorChanges
	changes.FilesTouched = len(c.files)
	return changes
}

func (t *authorTotals) of(person *git.Person) *authorTotal {
	total := t.stats[person]
	if total == nil {
		total = &authorTotal{all: changeTotal{files: map[string]bool{}}, periods: map[int]*changeTotal{}}
		for _, days := range constants.AuthorPeriods {
			total.periods[days] = &changeTotal{files: map[string]bool{}}
		}
		t.stats[person] = total
	}
	return total
}

// addCommits counts the commits that changed any of the files.
func (t *authorTotals) addCommits(files []*FileAnalysis, from *AuthorSource) {
	analyzed := map[string]bool{}
	for _, file := range files {
		if rel, err := filepath.Rel(from.Root, file.Path); err == nil {
			analyzed[rel] = true
		}
	}
	for _, commit := range from.History.ByCommit {
		changed := map[string]git.FileChanges{}
		for path, change := range commit.Files {
			if analyzed[path] {
				changed[path] = change
			}
		}
		if len(changed) == 0 {
			continue
		}
		total := t.of(t.people.Of(commit.Name, commit.Email))
		total.all.add(changed)
		for days, period := range total.periods {
			if !commit.Time.Before(from.Now.AddDate(0, 0, -days)) {
				period.add(changed)
			}
		}
	}
}

// addOwners counts the lines and functions of a file for the people who wrote
// them, and sets the owners of the file.
func (t *authorTotals) addOwners(file *FileAnalysis, blamed []git.BlamedLines) {
	whole := git.LineRange{Start: 1, End: math.MaxInt}
	owned := t.linesByPerson(blamed, whole)
	total := 0
	for _, lines := range owned.people {
		total += lines
	}
	total += owned.uncommitted + owned.unknown
	t.lines += total
	t.uncommitted += owned.uncommitted
	t.unknown += owned.unknown

	file.Owners = nil
	for _, person := range owned.ranked() {
		lines := owned.people[person]
		t.of(person).owned += lines
		file.Owners = append(file.Owners, &FileOwner{Author: person.Name, Lines: lines, Percent: percentOf(lines, total)})
	}
	for _, function := range file.Metrics.Functions {
		lines := t.linesByPerson(blamed, git.LineRange{Start: function.StartLine, End: function.EndLine})
		ranked := lines.ranked()
		if len(ranked) == 0 || lines.people[ranked[0]] < max(lines.uncommitted, lines.unknown) {
			continue
		}
		author := t.of(ranked[0])
		author.functions++
		author.complexity += function.Complexity
	}
}

// lineCounts is how many lines each person wrote, and how many have no author.
type lineCounts struct {
	people               map[*git.Person]int
	uncommitted, unknown int
}

func (t *authorTotals) linesByPerson(blamed []git.BlamedLines, r git.LineRange) lineCounts {
	counts := lineCounts{people: map[*git.Person]int{}}
	for _, l := range blamed {
		count := min(l.End, r.End) - max(l.Start, r.Start) + 1
		switch {
		case count <= 0:
		case l.Commit.Hash == "":
			counts.uncommitted += count
		case l.Commit.CutOff:
			counts.unknown += count
		default:
			counts.people[t.people.Of(l.Commit.Author, l.Commit.Email)] += count
		}
	}
	return counts
}

// ranked returns the people with the most lines first.
func (c lineCounts) ranked() []*git.Person {
	people := make([]*git.Person, 0, len(c.people))
	for person := range c.people {
		people = append(people, person)
	}
	slices.SortFunc(people, func(a, b *git.Person) int {
		return cmp.Or(cmp.Compare(c.people[b], c.people[a]), cmp.Compare(a.Number, b.Number))
	})
	return people
}

func (t *authorTotals) report() *AuthorReport {
	report := &AuthorReport{Active: map[int]int{}, Authors: []*AuthorStats{}, UncommittedLines: t.uncommitted, UnknownLines: t.unknown}
	for _, days := range constants.AuthorPeriods {
		report.Active[days] = 0
	}
	numbers := map[*AuthorStats]int{}
	for person, total := range t.stats {
		stats := &AuthorStats{
			Author: person.Name, AuthorChanges: total.all.changes(),
			LinesOwned: total.owned, OwnershipPercent: percentOf(total.owned, t.lines),
			Functions: total.functions, Periods: map[int]AuthorChanges{},
		}
		if total.functions > 0 {
			stats.AverageComplexity = float64(total.complexity) / float64(total.functions)
		}
		for days, period := range total.periods {
			stats.Periods[days] = period.changes()
			if period.Commits > 0 {
				report.Active[days]++
			}
		}
		numbers[stats] = person.Number
		report.Authors = append(report.Authors, stats)
	}
	slices.SortFunc(report.Authors, func(a, b *AuthorStats) int {
		return cmp.Or(cmp.Compare(b.Commits, a.Commits), cmp.Compare(b.LinesOwned, a.LinesOwned), cmp.Compare(numbers[a], numbers[b]))
	})
	return report
}

// percentOf returns the percentage with one decimal.
func percentOf(part, total int) float64 {
	const decimals = 10
	return math.Round(float64(part)*constants.PercentageMultiplier*decimals/float64(max(total, 1))) / decimals
}
