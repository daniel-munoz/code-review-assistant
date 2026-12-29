package analyzer

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// FileHotspot says how much a file stands out by changing often and being
// complex, among all files of the run whose churn was measured.
type FileHotspot struct {
	Score          float64 `json:"score"`           // 0 to 100
	ChurnRank      int     `json:"churn_rank"`      // By commits. Files with the same number share a rank
	ComplexityRank int     `json:"complexity_rank"` // By Complexity. Files with the same number share a rank
	Complexity     int     `json:"complexity"`      // Of all functions together

	recommendation string // For the list of the report
}

// HotspotFile is a file in the list of those with the highest score.
type HotspotFile struct {
	Path string `json:"path"`
	FileHotspot
	Commits        int    `json:"commits"`
	Recommendation string `json:"recommendation"`
}

// HotspotReport lists the hotspots. It is nil, and absent from JSON, for runs
// that didn't measure churn.
type HotspotReport struct {
	ChurnWeight      float64        `json:"churn_weight"`
	ComplexityWeight float64        `json:"complexity_weight"`
	FilesRanked      int            `json:"files_ranked"` // In the whole run, also in the report on a part of it
	TopFiles         []*HotspotFile `json:"top_files"`    // By score, without files that score 0

	limit int // of TopFiles
}

// HotspotPart is a result with the settings it was made with. A run over
// several languages or projects has more than one.
type HotspotPart struct {
	Result *AnalysisResult
	Config *config.AnalysisConfig
}

// AddHotspots scores the files of all parts against each other, and reports
// those above the threshold of their part. It needs their churn: without any,
// it does nothing. cfg has the settings for the whole run.
//
// Churn counts as commits here and not as a percentage of the file's lines:
// that would hide large files, which are the most common hotspots.
func AddHotspots(parts []HotspotPart, cfg *config.AnalysisConfig) {
	files := map[string]*FileAnalysis{} // By path, since projects can share files
	for _, p := range parts {
		for _, file := range p.Result.Files {
			if file.Churn != nil {
				files[file.Path] = file
			}
		}
	}
	commits, complexity := make([]int, 0, len(files)), make([]int, 0, len(files))
	for _, file := range files {
		commits = append(commits, file.Churn.Commits)
		complexity = append(complexity, totalComplexity(file))
	}
	scale := hotspotScale{
		commits: descending(commits), complexity: descending(complexity),
		churnWeight: cfg.HotspotChurnWeight, complexityWeight: cfg.HotspotComplexityWeight,
	}
	for _, p := range parts {
		if p.Result.Churn != nil {
			p.addHotspots(scale, cfg.HotspotCount)
		}
	}
}

func (p HotspotPart) addHotspots(scale hotspotScale, limit int) {
	for _, file := range p.Result.Files {
		if file.Churn == nil {
			continue
		}
		file.Hotspot = scale.rate(file)
		file.Hotspot.recommendation = recommend(file, p.Config.ComplexityThreshold)
		if issue := hotspotIssue(file, p.Config); issue != nil {
			p.Result.Issues = append(p.Result.Issues, issue)
		}
	}
	report := &HotspotReport{ChurnWeight: scale.churnWeight, ComplexityWeight: scale.complexityWeight, FilesRanked: len(scale.commits), limit: limit}
	p.Result.Hotspots = report.over(p.Result.Files)
}

// hotspotScale has the numbers of all files, highest first.
type hotspotScale struct {
	commits, complexity           []int
	churnWeight, complexityWeight float64
}

func (s hotspotScale) rate(file *FileAnalysis) *FileHotspot {
	complexity := totalComplexity(file)
	return &FileHotspot{
		Score:          s.score(file.Churn.Commits, complexity),
		ChurnRank:      rank(s.commits, file.Churn.Commits),
		ComplexityRank: rank(s.complexity, complexity),
		Complexity:     complexity,
	}
}

// score multiplies the two numbers, each as a part of the highest one in the
// run. It is their weighted geometric mean, so it stays between 0 and 100, and
// a file needs both to get a high one.
func (s hotspotScale) score(commits, complexity int) float64 {
	if commits == 0 || complexity == 0 {
		return 0
	}
	const decimals = 10 // Round to one
	churnPart := float64(commits) / float64(s.commits[0])
	complexityPart := float64(complexity) / float64(s.complexity[0])
	product := math.Pow(churnPart, s.churnWeight) * math.Pow(complexityPart, s.complexityWeight)
	mean := math.Pow(product, 1/(s.churnWeight+s.complexityWeight))
	return math.Round(mean*constants.PercentageMultiplier*decimals) / decimals
}

func descending(numbers []int) []int {
	slices.SortFunc(numbers, func(a, b int) int { return cmp.Compare(b, a) })
	return numbers
}

// rank returns the place of a number in a list with the highest first.
func rank(numbers []int, number int) int {
	higher, _ := slices.BinarySearchFunc(numbers, number, func(a, b int) int { return cmp.Compare(b, a) })
	return higher + 1
}

func totalComplexity(file *FileAnalysis) int {
	total := 0
	for _, fn := range file.Metrics.Functions {
		total += fn.Complexity
	}
	return total
}

// functionsOver returns the functions over the complexity limit, and the most
// complex one of them.
func functionsOver(file *FileAnalysis, limit int) (count int, worst *parser.FunctionMetrics) {
	for _, fn := range file.Metrics.Functions {
		if fn.Complexity <= limit {
			continue
		}
		count++
		if worst == nil || fn.Complexity > worst.Complexity {
			worst = fn
		}
	}
	return count, worst
}

// hotspotIssue returns nil for a file within the threshold. The score is
// relative, so even a simple project has a file with a high one. That is why
// the file also has to have changed several times and to have a function over
// the complexity limit. A threshold of 0 turns the check off.
func hotspotIssue(file *FileAnalysis, cfg *config.AnalysisConfig) *Issue {
	score := int(math.Ceil(file.Hotspot.Score)) // Up, so that 50.6 is over 50 and the issue says so
	if cfg.HotspotThreshold <= 0 || score <= cfg.HotspotThreshold || file.Churn.Commits < constants.MinHighChurnCommits {
		return nil
	}
	if count, _ := functionsOver(file, cfg.ComplexityThreshold); count == 0 {
		return nil
	}
	return &Issue{
		Severity: "info",
		Type:     "hotspot",
		File:     file.Path,
		Message: fmt.Sprintf("File is a hotspot: %d commits changed it, and its functions have a total complexity of %d",
			file.Churn.Commits, file.Hotspot.Complexity),
		Value:     score,
		Threshold: cfg.HotspotThreshold,
	}
}

// recommend says what would make the file less of a hotspot.
func recommend(file *FileAnalysis, limit int) string {
	advice := ""
	switch count, worst := functionsOver(file, limit); {
	case count > 0:
		advice = fmt.Sprintf("Split up %s (complexity %d, limit %d)", worst.FullName(), worst.Complexity, limit)
		switch others := count - 1; others {
		case 0:
			advice += "."
		case 1:
			advice += " and 1 other function over the limit."
		default:
			advice += fmt.Sprintf(" and %d other functions over the limit.", others)
		}
	case !file.LargeFile:
		return fmt.Sprintf("Every function is within the limit of %d. Separate the ones that change often from the rest.", limit)
	}
	if file.LargeFile {
		if advice != "" {
			advice += " "
		}
		advice += fmt.Sprintf("Move part of the file elsewhere: it has %d lines.", file.Metrics.TotalLines)
	}
	return advice
}

// over returns a report on the given files, with their scores and ranks in the
// whole run. It returns nil for a run without hotspots.
func (r *HotspotReport) over(files []*FileAnalysis) *HotspotReport {
	if r == nil {
		return nil
	}
	report := *r
	report.TopFiles = []*HotspotFile{}
	for _, file := range files {
		if file.Hotspot == nil || file.Hotspot.Score == 0 {
			continue
		}
		report.TopFiles = append(report.TopFiles, &HotspotFile{
			Path: file.Path, FileHotspot: *file.Hotspot, Commits: file.Churn.Commits, Recommendation: file.Hotspot.recommendation,
		})
	}
	slices.SortFunc(report.TopFiles, func(a, b *HotspotFile) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(b.Commits, a.Commits), cmp.Compare(a.Path, b.Path))
	})
	report.TopFiles = report.TopFiles[:min(len(report.TopFiles), r.limit)]
	return &report
}

// combineHotspots returns the hotspots of the merged files, which AddHotspots
// has scored together.
func combineHotspots(parts []part, files []*FileAnalysis) *HotspotReport {
	for _, p := range parts {
		if p.result.Hotspots != nil {
			return p.result.Hotspots.over(files)
		}
	}
	return nil
}
