package reporter

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/comparison"
	"github.com/daniel-munoz/code-review-assistant/internal/config"
	"github.com/daniel-munoz/code-review-assistant/internal/dependencies"
	"github.com/daniel-munoz/code-review-assistant/internal/logging"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
)

// DepGraphFormats lists what the dependency graph can be exported as.
var DepGraphFormats = []string{"dot", "svg"}

// cycleColor marks circular dependencies.
const cycleColor = "#ef4444"

// graphStyle is how one kind of package looks, in the HTML report and exports.
type graphStyle struct{ label, border, fill string }

var graphStyles = map[string]graphStyle{
	dependencies.KindInternal: {"Internal", "#10b981", "#d1fae5"},
	dependencies.KindExternal: {"External", "#f59e0b", "#fef3c7"},
	dependencies.KindStdlib:   {"Standard library", "#3b82f6", "#dbeafe"},
}

// DepGraphReporter writes the dependency graph on its own, instead of a report.
type DepGraphReporter struct {
	config   *config.OutputConfig
	output   io.Writer
	graphviz string // Path of the dot command, for SVG
}

// newDepGraphReporter fails right away when SVG was asked for without Graphviz,
// rather than after the analysis.
func newDepGraphReporter(cfg *config.OutputConfig) (*DepGraphReporter, error) {
	r := &DepGraphReporter{config: cfg, output: os.Stdout}
	if cfg.DepGraphFormat != "svg" {
		return r, nil
	}
	path, err := exec.LookPath("dot")
	if err != nil {
		return nil, problem.New(problem.MissingTool, "SVG export needs the dot command of Graphviz, which was not found in PATH", "install Graphviz from https://graphviz.org/download/, or use --dep-graph-format dot")
	}
	r.graphviz = path
	return r, nil
}

// Report writes the graph. It leaves an existing output file alone if the graph
// can't be drawn.
func (r *DepGraphReporter) Report(result *analyzer.AnalysisResult, _ *comparison.ComparisonResult) error {
	content, err := r.render(result.Dependencies)
	if err != nil {
		return err
	}
	return r.write(content)
}

func (r *DepGraphReporter) write(content []byte) error {
	if r.config.OutputFile != "" {
		file, err := CreateOutputFile(r.config.OutputFile)
		if err != nil {
			return CantWrite(r.config.OutputFile, err)
		}
		defer file.Close()
		r.output = file
	}
	if _, err := r.output.Write(content); err != nil {
		return fmt.Errorf("failed to write the dependency graph: %w", err)
	}
	return nil
}

func (r *DepGraphReporter) render(deps *analyzer.DependencyReport) ([]byte, error) {
	if deps == nil || deps.Graph == nil {
		return nil, problem.New(problem.NoGraph, "there is no dependency graph to export", "see the warnings above for the reason, and correct that first")
	}
	dot := []byte(dependencyGraphDOT(deps.Graph.Filter(r.config.DepGraphTypes)))
	if r.config.DepGraphFormat == "svg" {
		return r.renderSVG(dot)
	}
	return dot, nil
}

func (r *DepGraphReporter) renderSVG(dot []byte) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(r.graphviz, "-Tsvg")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(dot), &stdout, &stderr
	done := logging.Command("report", cmd)
	err := cmd.Run()
	done(err)
	if err != nil {
		return nil, fmt.Errorf("Graphviz failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// dependencyGraphDOT writes a graph in the Graphviz DOT language.
func dependencyGraphDOT(graph *dependencies.Graph) string {
	var b strings.Builder
	b.WriteString("digraph dependencies {\n  rankdir=LR;\n")
	b.WriteString("  node [shape=box, style=\"rounded,filled\", fontname=\"Helvetica\"];\n")
	b.WriteString("  edge [color=\"#6b7280\"];\n")
	for _, node := range graph.Nodes {
		style := graphStyles[node.Kind]
		fmt.Fprintf(&b, "  %s [label=%s, tooltip=%s, color=%q, fillcolor=%q];\n",
			dotQuote(node.ID), dotQuote(node.Label), dotQuote(node.Name), style.border, style.fill)
	}
	for _, edge := range graph.Edges {
		attributes := ""
		if edge.Cyclic {
			attributes = fmt.Sprintf(" [color=%q, penwidth=2]", cycleColor)
		}
		fmt.Fprintf(&b, "  %s -> %s%s;\n", dotQuote(edge.From), dotQuote(edge.To), attributes)
	}
	b.WriteString("}\n")
	return b.String()
}

var dotEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", " ", "\r", " ")

// dotQuote returns text as a quoted DOT string. A backslash starts an escape
// sequence in labels, so it is doubled.
func dotQuote(text string) string {
	return `"` + dotEscaper.Replace(text) + `"`
}
