package orchestrator

import (
	"cmp"
	"crypto/sha256"
	"sync"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/git"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
)

// authorHistory is what author metrics are measured from, at one commit.
type authorHistory struct {
	head    string
	history *git.History
	blamer  *rememberingBlamer
}

// findPeople finds out which names and addresses in the history belong to the
// same person, if this run shows authors. Otherwise people is nil.
func (o *Orchestrator) findPeople(targetPath string) (people *git.People, err error) {
	cfg := &o.config.Analysis
	if !cfg.IncludeAuthors && !(cfg.IncludeBlame && cfg.AnonymizeAuthors) {
		return nil, nil
	}
	signatures, err := git.ReadSignatures(targetPath)
	if err != nil {
		return nil, err
	}
	return git.NewPeople(signatures, cfg.AnonymizeAuthors), nil
}

// addAuthors adds what each author did, if asked for. It runs on the final list
// of files, so that one which several projects share counts once. A problem gets
// a note: the report is still useful without authors. people names the authors,
// and err is why it can't.
func (o *Orchestrator) addAuthors(result *analyzer.AnalysisResult, targetPath string, people *git.People, err error) {
	if !o.config.Analysis.IncludeAuthors || partialRun(o.config) != "" {
		return
	}
	o.status.Update("[AUTHORS] Reading the git history...")
	defer o.log.Phase("authors")()
	if err == nil {
		err = o.readAuthorHistory(targetPath)
	}
	if err != nil {
		o.note("Note: author metrics skipped: %s\n", problem.Line(err))
		return
	}
	from := &analyzer.AuthorSource{Root: targetPath, History: o.authors.history, People: people, Blamer: o.authors.blamer, Now: time.Now()}
	errs := analyzer.AddAuthors(result, from, o.config.Analysis.Workers, func(done, total int) {
		o.status.UpdateProgress("[AUTHORS] Reading who owns each file", done, total, "")
	})
	switch {
	case len(errs) == 1:
		o.note("Note: the owners of one file are missing: %v\n", errs[0])
	case len(errs) > 1:
		o.note("Note: the owners of %d files are missing, such as those of %v\n", len(errs), errs[0])
	case result.Authors.ShallowClone:
		o.note("Note: author metrics leave out what is older than this shallow clone; %s\n", fetchForBlame)
	}
}

// readAuthorHistory reads all commits. When watching, it keeps what it has until
// there is a new commit.
func (o *Orchestrator) readAuthorHistory(targetPath string) error {
	head := git.ExtractInfo(targetPath).Commit
	if o.reuse != nil && o.authors != nil && o.authors.head == head {
		return nil
	}
	o.authors = nil
	history, historyErr := git.ReadHistory(targetPath, git.HistoryOptions{ByCommit: true})
	blamer, err := git.NewBlamer(targetPath)
	if err = cmp.Or(historyErr, err); err != nil {
		return err
	}
	o.authors = &authorHistory{head: head, history: history, blamer: &rememberingBlamer{inner: blamer, files: map[string]blamedFile{}}}
	return nil
}

// rememberingBlamer blames whole files, and one with the same content only once.
type rememberingBlamer struct {
	inner analyzer.LineBlamer
	mu    sync.Mutex
	files map[string]blamedFile
	asked int // How many times it needed git
}

type blamedFile struct {
	hash  [sha256.Size]byte
	lines []git.BlamedLines
}

// Blame implements analyzer.LineBlamer. The lines must not be changed.
func (b *rememberingBlamer) Blame(path string, content []byte, _ []git.LineRange) ([]git.BlamedLines, error) {
	hash := sha256.Sum256(content)
	b.mu.Lock()
	known, ok := b.files[path]
	b.mu.Unlock()
	if ok && known.hash == hash {
		return known.lines, nil
	}
	lines, err := b.inner.Blame(path, content, nil)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.asked++
	if err == nil {
		b.files[path] = blamedFile{hash: hash, lines: lines}
	}
	return lines, err
}
