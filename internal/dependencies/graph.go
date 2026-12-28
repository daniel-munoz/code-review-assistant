package dependencies

import (
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/parser"
)

// The kinds of packages in a Graph.
const (
	KindInternal = "internal"
	KindExternal = "external"
	KindStdlib   = "stdlib"
)

// GraphKinds lists every kind, in the order that reports show them.
var GraphKinds = []string{KindInternal, KindExternal, KindStdlib}

// Graph shows which packages import which. Nodes and edges are sorted, so the
// same code always gives the same graph.
type Graph struct {
	Nodes []GraphNode
	Edges []GraphEdge
}

// GraphNode is a package that the project contains or imports.
type GraphNode struct {
	ID    string // Unique. The name, with the kind in front unless it is internal
	Name  string // Full name, such as an import path
	Label string // Short name, unique among packages of the graph where possible
	Kind  string // KindInternal, KindExternal or KindStdlib
}

// GraphEdge is an import, from one node ID to another.
type GraphEdge struct {
	From, To string
	Cyclic   bool // Part of a circular dependency
}

// Filter returns the part of the graph with packages of the given kinds.
func (g *Graph) Filter(kinds []string) *Graph {
	out := &Graph{}
	kept := make(map[string]bool)
	for _, node := range g.Nodes {
		if slices.Contains(kinds, node.Kind) {
			kept[node.ID] = true
			out.Nodes = append(out.Nodes, node)
		}
	}
	for _, edge := range g.Edges {
		if kept[edge.From] && kept[edge.To] {
			out.Edges = append(out.Edges, edge)
		}
	}
	return out
}

// Link is an import between two internal packages, by name.
type Link struct{ From, To string }

// GraphBuilder collects packages and imports into a Graph.
type GraphBuilder struct {
	nodes  map[string]GraphNode
	edges  map[Link]bool
	cyclic map[Link]bool
}

// NewGraphBuilder creates a builder that marks the cyclic links, which can be
// nil, as part of a circular dependency.
func NewGraphBuilder(cyclic map[Link]bool) *GraphBuilder {
	return &GraphBuilder{nodes: make(map[string]GraphNode), edges: make(map[Link]bool), cyclic: cyclic}
}

// AddPackage adds one of the project's own packages.
func (b *GraphBuilder) AddPackage(name string) {
	b.addNode(name, KindInternal)
}

// AddImport adds an import by an internal package. Repeated imports count once,
// and a package's import of itself is left out.
func (b *GraphBuilder) AddImport(from, to, kind string) {
	source, target := b.addNode(from, KindInternal), b.addNode(to, kind)
	if source != target {
		b.edges[Link{source, target}] = true
	}
}

func (b *GraphBuilder) addNode(name, kind string) string {
	id := name
	if kind != KindInternal {
		id = kind + ":" + name
	}
	b.nodes[id] = GraphNode{ID: id, Name: name, Kind: kind}
	return id
}

// Build returns the finished graph.
func (b *GraphBuilder) Build() *Graph {
	g := &Graph{Nodes: make([]GraphNode, 0, len(b.nodes)), Edges: make([]GraphEdge, 0, len(b.edges))}
	for _, node := range b.nodes {
		g.Nodes = append(g.Nodes, node)
	}
	sort.Slice(g.Nodes, func(i, j int) bool { return g.Nodes[i].ID < g.Nodes[j].ID })
	labelNodes(g.Nodes)

	for link := range b.edges {
		g.Edges = append(g.Edges, GraphEdge{From: link.From, To: link.To, Cyclic: b.cyclic[link]})
	}
	sort.Slice(g.Edges, func(i, j int) bool {
		x, y := g.Edges[i], g.Edges[j]
		return x.From < y.From || (x.From == y.From && x.To < y.To)
	})
	return g
}

var versionSuffix = regexp.MustCompile(`^v[0-9]+$`)

// withVersion is how many parts a label like blackfriday/v2 has.
const withVersion = 2

// labelNodes labels each package with the end of its path: the last part, or
// as many as it takes to tell it from the others.
func labelNodes(nodes []GraphNode) {
	parts := make([]int, len(nodes))
	for i, node := range nodes {
		parts[i] = initialLabelParts(node)
	}

	for changed := true; changed; {
		changed = false
		count := make(map[string]int)
		for i := range nodes {
			nodes[i].Label = lastParts(nodes[i].Name, parts[i])
			count[nodes[i].Label]++
		}
		for i := range nodes {
			if count[nodes[i].Label] > 1 && nodes[i].Label != nodes[i].Name {
				parts[i]++
				changed = true
			}
		}
	}
}

func initialLabelParts(node GraphNode) int {
	segments := strings.Split(node.Name, "/")
	last := segments[len(segments)-1]
	switch {
	case node.Kind == KindStdlib, strings.HasPrefix(node.Name, "@"): // net/http, @babel/core
		return len(segments)
	case versionSuffix.MatchString(last):
		return withVersion
	default:
		return 1
	}
}

func lastParts(name string, n int) string {
	segments := strings.Split(name, "/")
	return strings.Join(segments[max(0, len(segments)-n):], "/")
}

// CyclicLinks returns the imports that are part of any circular dependency.
// Unlike FindCycles, which reports a sample, it finds them all: an import is
// part of a cycle if its two ends can reach each other.
func CyclicLinks(graph map[string][]string) map[Link]bool {
	s := &componentSearch{graph: graph, index: make(map[string]int), low: make(map[string]int), component: make(map[string]int)}
	for node := range graph {
		if s.index[node] == 0 {
			s.visit(node)
		}
	}

	links := make(map[Link]bool)
	for from, targets := range graph {
		for _, to := range targets {
			if from != to && s.component[from] == s.component[to] {
				links[Link{from, to}] = true
			}
		}
	}
	return links
}

// componentSearch is Tarjan's algorithm. Nodes that can all reach each other
// get the same component number.
type componentSearch struct {
	graph      map[string][]string
	index, low map[string]int // Order of the visits, from 1
	component  map[string]int // Set once complete, from 1
	stack      []string
	components int
}

func (s *componentSearch) visit(node string) {
	s.index[node] = len(s.index) + 1
	s.low[node] = s.index[node]
	s.stack = append(s.stack, node)

	for _, next := range s.graph[node] {
		if s.index[next] == 0 {
			s.visit(next)
		}
		if s.component[next] == 0 { // still on the stack
			s.low[node] = min(s.low[node], s.low[next])
		}
	}

	if s.low[node] != s.index[node] {
		return
	}
	s.components++
	start := slices.Index(s.stack, node)
	for _, member := range s.stack[start:] {
		s.component[member] = s.components
	}
	s.stack = s.stack[:start]
}

// DependencyGraph returns the graph of the project's Go packages, by import
// path. Package names would not do, since two directories can share one.
func (a *Analyzer) DependencyGraph(files []*parser.FileMetrics) (*Graph, error) {
	b := NewGraphBuilder(CyclicLinks(a.buildDependencyGraph(files)))
	for _, file := range files {
		pkg := a.graphPackage(file)
		b.AddPackage(pkg)
		for _, imp := range file.Imports {
			b.AddImport(pkg, imp, a.categorizeImport(imp))
		}
	}
	return b.Build(), nil
}

// graphPackage names the package of a file. Without a go.mod there are no
// import paths, so the directory has to do.
func (a *Analyzer) graphPackage(file *parser.FileMetrics) string {
	if path := a.getImportPathForFile(file); path != "" {
		return path
	}
	dir, err := filepath.Rel(a.projectPath, filepath.Dir(file.FilePath))
	if err != nil || dir == "." {
		return file.PackageName
	}
	return filepath.ToSlash(dir)
}
