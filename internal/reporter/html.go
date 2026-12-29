package reporter

import (
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/comparison"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/daniel-munoz/code-review-assistant/internal/maintainability"
	"github.com/daniel-munoz/code-review-assistant/internal/storage"
)

// HTMLReporter implements Reporter for HTML dashboard output
type HTMLReporter struct {
	config  *config.OutputConfig
	output  io.Writer
	storage storage.Storage // Optional storage for historical trends
	trends  TrendSettings

	complexityLimit int // For one function. 0 means the default
}

// NewHTMLReporter creates a new HTMLReporter
func NewHTMLReporter(cfg *config.OutputConfig) *HTMLReporter {
	return &HTMLReporter{
		config: cfg,
		output: os.Stdout, // Default to stdout
	}
}

// WithStorage sets the storage for historical trend analysis
func (hr *HTMLReporter) WithStorage(store storage.Storage) *HTMLReporter {
	hr.storage = store
	return hr
}

// WithTrendSettings sets what the trend charts show as stable, and their threshold lines
func (hr *HTMLReporter) WithTrendSettings(settings TrendSettings) *HTMLReporter {
	hr.trends = settings
	return hr
}

// WithComplexityLimit sets the complexity at which the heatmaps turn red
func (hr *HTMLReporter) WithComplexityLimit(limit int) *HTMLReporter {
	hr.complexityLimit = limit
	return hr
}

// Report generates an HTML formatted dashboard report
func (hr *HTMLReporter) Report(result *analyzer.AnalysisResult, comp *comparison.ComparisonResult) error {
	// Sort issues by severity
	analyzer.SortIssuesBySeverity(result.Issues)

	// If output file is specified, write to file instead of stdout
	if hr.config.OutputFile != "" {
		file, err := hr.createOutputFile(hr.config.OutputFile)
		if err != nil {
			return fmt.Errorf("failed to create output file: %w", err)
		}
		defer file.Close()
		hr.output = file
	}

	// Build template data
	data := hr.buildTemplateData(result, comp)

	// Parse and execute template
	tmpl, err := template.New("html").Funcs(hr.templateFuncs()).Funcs(suggestionFuncs).Parse(htmlTemplate)
	if err != nil {
		return fmt.Errorf("failed to parse HTML template: %w", err)
	}

	if err := tmpl.Execute(hr.output, data); err != nil {
		return fmt.Errorf("failed to execute HTML template: %w", err)
	}

	return nil
}

// createOutputFile creates the output file, including any necessary directories
func (hr *HTMLReporter) createOutputFile(path string) (*os.File, error) {
	return CreateOutputFile(path)
}

// TemplateData contains all data needed for the HTML template
type TemplateData struct {
	// Basic info
	ProjectPath string
	ProjectName string
	Timestamp   string
	Duration    string
	Scope       string
	Ignored     string
	Preset      string

	// Summary metrics
	TotalFiles     int
	TotalLines     int
	TotalCodeLines int
	CodePercent    float64
	CommentLines   int
	CommentPercent float64
	BlankLines     int
	BlankPercent   float64
	TotalFunctions int

	// Aggregate metrics
	Metrics *analyzer.AggregateMetrics

	// Issues
	Issues       []*analyzer.Issue
	IssueCount   int
	ErrorCount   int
	WarningCount int
	InfoCount    int
	Detectors    []detectorOption // Choices in the detector filter

	// Blame
	HasBlame      bool
	Authors       [][]string     // Rows of the table with the authors
	AuthorOptions []authorOption // Choices in the author filter

	// Author metrics, only over the whole run
	Contributors *analyzer.AuthorReport

	// Numbers at the top of each section
	Cards StatCards

	// Code churn
	Churn *analyzer.ChurnReport

	// Maintainability index
	Maintainability *analyzer.MaintainabilityReport

	// Duplicate code
	Duplicates *analyzer.DuplicateReport

	// Metrics from the configuration
	CustomMetrics []customMetric

	// Hotspots
	Hotspots     *analyzer.HotspotReport
	HotspotChart *HotspotChart

	// Coverage
	Coverage *analyzer.CoverageReport

	// Dependencies
	Dependencies *analyzer.DependencyReport

	// Comparison
	Comparison *comparison.ComparisonResult

	// Chart data
	ChartData     *ChartData
	ChartDataJSON template.JS

	// Files (verbose mode)
	Files   []*analyzer.FileAnalysis
	Verbose bool

	// Views are what the sections show: this data, followed by the data of each
	// language and of each project if there are several. Only the first has Views.
	Views         []*TemplateData
	View          string            // Identifies a view, empty for the first
	ViewName      string            // Of a view, for people
	Language      string            // The language of a view for one
	Project       string            // The project of a view for one
	LanguageNames map[string]string // By language, nil unless there are several
	HasProjects   bool              // The run was over several projects
	Breakdowns    []breakdown
}

// buildTemplateData constructs the data structure for the HTML template
func (hr *HTMLReporter) buildTemplateData(result *analyzer.AnalysisResult, comp *comparison.ComparisonResult) *TemplateData {
	data := hr.buildView(result)
	data.ProjectName = filepath.Base(result.ProjectPath)
	data.Scope = formatScope(result.Scope)
	data.Ignored = formatIgnored(result)
	data.Preset = result.Preset
	data.Timestamp = time.Now().Format("2006-01-02 15:04:05")
	data.Comparison = comp
	data.Detectors = buildDetectorOptions(result.Issues)
	data.AuthorOptions = buildAuthorOptions(result.Blame)
	data.Contributors = result.Authors

	data.Views = []*TemplateData{data}
	hr.addViews(data, result)
	if len(data.Views) > 1 {
		data.Breakdowns = breakdowns(result)
	}
	hr.addChartJSON(data, result)
	return data
}

// addViews adds a view and the charts of each language and project, where the
// run has several.
func (hr *HTMLReporter) addViews(data *TemplateData, result *analyzer.AnalysisResult) {
	data.HasProjects = result.Projects != nil
	data.ChartData.Views = map[string]*ChartData{}
	add := func(view *TemplateData, id, name string) {
		view.View, view.ViewName = id, name
		data.Views = append(data.Views, view)
		data.ChartData.Views[id] = view.ChartData
	}
	if len(result.Languages) > 1 || len(result.Languages) == 1 && !data.HasProjects {
		data.LanguageNames = make(map[string]string, len(result.Languages))
		for _, l := range result.Languages {
			view := hr.buildView(result.ForLanguage(l.Language))
			view.Language = l.Language
			add(view, l.Language, l.DisplayName)
			data.LanguageNames[l.Language] = l.DisplayName
		}
	}
	for _, p := range result.Projects {
		view := hr.buildView(result.ForProject(p.Name))
		view.Project = p.Name
		add(view, projectView+p.Name, p.Name)
	}
}

// projectView starts the View of a project. The page's script adds it too.
const projectView = "project:"

// buildView prepares the numbers of a result, for the whole run or for a part of it.
func (hr *HTMLReporter) buildView(result *analyzer.AnalysisResult) *TemplateData {
	data := &TemplateData{
		ProjectPath:    result.ProjectPath,
		TotalFiles:     result.TotalFiles,
		TotalLines:     result.TotalLines,
		TotalCodeLines: result.TotalCodeLines,
		TotalFunctions: result.TotalFunctions,
		Metrics:        result.Metrics,
		Issues:         result.Issues,
		IssueCount:     len(result.Issues),
		Churn:          result.Churn,
		Hotspots:       result.Hotspots,
		HotspotChart:   newHotspotChart(result),
		Coverage:       result.Coverage,
		Dependencies:   result.Dependencies,
		Files:          result.Files,
		Verbose:        hr.config.Verbose,
		ChartData:      buildChartData(result, hr.complexityLimit),

		Maintainability: result.Maintainability,
		Duplicates:      result.Duplicates,
		CustomMetrics:   newCustomMetrics(result.CustomMetrics),
	}

	// Calculate percentages
	if result.TotalLines > 0 {
		data.CodePercent = float64(result.TotalCodeLines) / float64(result.TotalLines) * constants.PercentageMultiplier
	}

	// Calculate comment and blank lines
	data.CommentLines = sumCommentLines(result)
	if result.TotalLines > 0 {
		data.CommentPercent = float64(data.CommentLines) / float64(result.TotalLines) * constants.PercentageMultiplier
	}

	data.BlankLines = result.TotalLines - result.TotalCodeLines - data.CommentLines
	if result.TotalLines > 0 {
		data.BlankPercent = float64(data.BlankLines) / float64(result.TotalLines) * constants.PercentageMultiplier
	}

	data.countIssues()
	data.HasBlame = result.Blame != nil
	data.Authors, _ = authorRows(result.Blame, 0)

	data.Cards = buildStatCards(data)
	return data
}

// addChartJSON writes the chart data for the page, with the trends if there is a storage.
func (hr *HTMLReporter) addChartJSON(data *TemplateData, result *analyzer.AnalysisResult) {
	if hr.storage != nil {
		data.ChartData.Trends = buildTrendChartData(hr.storage, result, hr.trends)
	}
	data.ChartDataJSON = template.JS(data.ChartData.toJSON())
}

// countIssues fills in the number of issues per severity.
func (data *TemplateData) countIssues() {
	for _, issue := range data.Issues {
		switch issue.Severity {
		case "error":
			data.ErrorCount++
		case "warning":
			data.WarningCount++
		case "info":
			data.InfoCount++
		}
	}
}

// templateFuncs returns the template functions for HTML rendering
func (hr *HTMLReporter) templateFuncs() template.FuncMap {
	return template.FuncMap{
		"formatNumber":            formatNumber,
		"formatFloat":             formatFloat,
		"formatChurn":             formatChurn,
		"allMaintainable":         func() string { return allMaintainable },
		"maintainabilityNote":     func() string { return maintainabilityNote },
		"describeDuplicates":      describeDuplicates,
		"largestDuplicates":       largestDuplicates,
		"formatPlace":             formatPlace,
		"describeScore":           describeScore,
		"maintainabilityCategory": maintainability.CategoryOf,
		"noChurn":                 func() string { return noChurn },
		"noHotspots":              func() string { return noHotspots },
		"hotspotBasis":            hotspotBasis,
		"hotspotDotRadius":        func() float64 { return hotspotDotRadius },
		"formatChurnRank":         formatChurnRank,
		"formatComplexityRank":    formatComplexityRank,
		"BlameDetails":            BlameDetails,
		"blameNote":               func() string { return blameNote },
		"introducedBy":            introducedBy,
		"authorColumns":           func() []string { return authorColumns },
		"authorLink":              authorLink,
		"contributorTitle":        contributorTitle,
		"contributorNote":         func() string { return contributorNote },
		"contributorFacts":        contributorFacts,
		"contributorColumns":      contributorColumns,
		"contributorRows":         func(r *analyzer.AuthorReport) [][]string { rows, _ := contributorRows(r, 0); return rows },
		"describeOwners":          describeOwners,
		"severityIcon":            severityIcon,
		"severityClass":           severityClass,
		"issueTypeLabel":          formatIssueType,
		"hasValue":                hasValue,
		"issueNumbers":            compareWithThreshold,
		"detectorLabel":           formatIssueTypeForChart,
		"dashboardScript":         dashboardScript,
		"dashboardStyles":         dashboardStyles,
		"graphScript":             graphScript,
		"viewChartsScript":        viewChartsScript,
		"jsonList":                jsonList,
		"joinNames":               joinNames,
		"treemapScript":           treemapScript,
		"trendsScript":            trendsScript,
		"trendIcon":               trendIcon,
		"trendClass":              trendClass,
		"formatDelta":             formatDelta,
		"add":                     add,
		"slice":                   slice,
		"sortValue":               sortValue,
	}
}

// jsonList returns one name or several as a JSON array, for the page's script.
func jsonList(names any) (string, error) {
	if name, ok := names.(string); ok {
		names = []string{name}
	}
	data, err := json.Marshal(names)
	return string(data), err
}

func joinNames(names []string) string { return strings.Join(names, ", ") }

// severityIcon returns an icon for the given severity
func severityIcon(severity string) string {
	switch severity {
	case "error":
		return "❌"
	case "warning":
		return "⚠️"
	case "info":
		return "ℹ️"
	default:
		return ""
	}
}

// severityClass returns a CSS class for the given severity
func severityClass(severity string) string {
	switch severity {
	case "error":
		return "severity-error"
	case "warning":
		return "severity-warning"
	case "info":
		return "severity-info"
	default:
		return ""
	}
}

// formatFloat formats a float with 1 decimal place
func formatFloat(f float64) string {
	return fmt.Sprintf("%.1f", f)
}

// trendIcon returns an icon for a trend direction
func trendIcon(trend comparison.TrendDirection) string {
	return trend.Icon()
}

// trendClass returns a CSS class for a trend direction
func trendClass(trend comparison.TrendDirection) string {
	switch trend {
	case comparison.TrendImproving:
		return "trend-improving"
	case comparison.TrendWorsening:
		return "trend-worsening"
	case comparison.TrendStable:
		return "trend-stable"
	default:
		return ""
	}
}

// add adds two integers (template helper)
func add(a, b int) int {
	return a + b
}

// slice returns a slice from index start to end (template helper)
func slice(arr []string, start int) []string {
	if start >= len(arr) {
		return []string{}
	}
	return arr[start:]
}
