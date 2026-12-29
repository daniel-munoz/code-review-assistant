package reporter

import (
	_ "embed"
	"fmt"
	"html/template"
	"path/filepath"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/analyzer"
	"github.com/daniel-munoz/code-review-assistant/internal/constants"
)

// htmlTreemapJS lays out and draws the treemap. It never touches the page, so
// the tests can run it in Node.
//
//go:embed assets/html_treemap.js
var htmlTreemapJS string

// htmlTreemapPageJS connects the treemap to the page.
//
//go:embed assets/html_treemap_page.js
var htmlTreemapPageJS string

// treemapScript returns the JavaScript for the treemap. It has no dependencies.
func treemapScript() template.JS {
	return template.JS("(function () {\n'use strict';\n" + htmlTreemapJS + htmlTreemapPageJS + "})();\n")
}

// noComplexityColor marks files and directories without functions.
const noComplexityColor = "#d1d5db"

// ComplexityScale colors average complexities, from green at 0 over yellow to
// red at the limit for one function. Averages are far below that limit in most
// projects, so fixed bands would give nearly everything the same color.
type ComplexityScale struct {
	Limit float64     `json:"limit"`
	Stops []ColorStop `json:"stops"` // By value
}

// ColorStop is a complexity with a color of its own.
type ColorStop struct {
	Value float64 `json:"value"`
	Color string  `json:"color"`
	rgb   [3]float64
}

// newComplexityScale returns the scale for a limit, or for the default one.
func newComplexityScale(limit int) *ComplexityScale {
	if limit <= 0 {
		limit = constants.DefaultComplexityThreshold
	}
	high := float64(limit)
	return &ComplexityScale{Limit: high, Stops: []ColorStop{
		newColorStop(0, 0x10, 0xb9, 0x81),
		newColorStop(high/2, 0xfa, 0xcc, 0x15),
		newColorStop(high, 0xef, 0x44, 0x44),
	}}
}

func newColorStop(value, r, g, b float64) ColorStop {
	rgb := [3]float64{r, g, b}
	return ColorStop{Value: value, Color: hexColor(rgb), rgb: rgb}
}

func hexColor(rgb [3]float64) string {
	return fmt.Sprintf("#%02x%02x%02x", int(rgb[0]+0.5), int(rgb[1]+0.5), int(rgb[2]+0.5))
}

// Color returns the color of an average complexity.
func (s *ComplexityScale) Color(complexity float64) string {
	for i, stop := range s.Stops {
		if complexity > stop.Value {
			continue
		}
		if i == 0 {
			return stop.Color
		}
		before := s.Stops[i-1]
		part := (complexity - before.Value) / (stop.Value - before.Value)
		mixed := before.rgb
		for c := range mixed {
			mixed[c] += part * (stop.rgb[c] - mixed[c])
		}
		return hexColor(mixed)
	}
	return s.Stops[len(s.Stops)-1].Color
}

// TreemapData is the directory tree of the treemap, with its color scale.
type TreemapData struct {
	Root  *TreemapDir      `json:"root"`
	Scale *ComplexityScale `json:"scale"`
}

// TreemapStats are the metrics of a file, or of all files in a directory.
type TreemapStats struct {
	LOC        int      `json:"loc"` // Lines of code, without comments and blank lines
	Files      int      `json:"files"`
	Functions  int      `json:"functions"`
	Complexity *float64 `json:"complexity"` // Average per function, nil without functions
	Color      string   `json:"color"`

	complexitySum int
}

// TreemapDir is a directory. Its path is relative to the project.
type TreemapDir struct {
	Name  string         `json:"name"`
	Path  string         `json:"path"`
	Own   TreemapStats   `json:"own"`   // Files directly in it
	Total TreemapStats   `json:"total"` // Including subdirectories
	Dirs  []*TreemapDir  `json:"dirs"`
	Files []*TreemapFile `json:"files"`

	byName map[string]*TreemapDir
}

// TreemapFile is a file in a directory.
type TreemapFile struct {
	Name string `json:"name"`
	TreemapStats
}

// buildTreemapData sorts the files into a directory tree.
func buildTreemapData(result *analyzer.AnalysisResult, scale *ComplexityScale) *TreemapData {
	if len(result.Files) == 0 {
		return nil
	}
	root := newTreemapDir(projectDirName(result.ProjectPath), "")
	for _, file := range result.Files {
		parts := strings.Split(pathInProject(result.ProjectPath, file.Path), "/")
		dir, last := root, len(parts)-1
		for _, name := range parts[:last] {
			dir = dir.child(name)
		}
		dir.Files = append(dir.Files, newTreemapFile(parts[last], file, scale))
	}
	root.finish(scale)
	return &TreemapData{Root: root, Scale: scale}
}

// projectDirName also names a project given as ".".
func projectDirName(projectPath string) string {
	if abs, err := filepath.Abs(projectPath); err == nil {
		projectPath = abs
	}
	return filepath.Base(projectPath)
}

// pathInProject returns a path relative to the project, with slashes. Paths are
// absolute when the project was given as an absolute path.
func pathInProject(projectPath, path string) string {
	if filepath.IsAbs(path) {
		if rel, err := filepath.Rel(projectPath, path); err == nil && filepath.IsLocal(rel) {
			path = rel
		}
	}
	return strings.TrimLeft(filepath.ToSlash(path), "/")
}

func newTreemapFile(name string, file *analyzer.FileAnalysis, scale *ComplexityScale) *TreemapFile {
	stats := TreemapStats{LOC: file.Metrics.CodeLines, Files: 1, Functions: len(file.Metrics.Functions)}
	for _, fn := range file.Metrics.Functions {
		stats.complexitySum += fn.Complexity
	}
	stats.finish(scale)
	return &TreemapFile{Name: name, TreemapStats: stats}
}

// newTreemapDir returns an empty directory. Its lists are not nil, since the
// script expects lists and JSON would make them null.
func newTreemapDir(name, path string) *TreemapDir {
	return &TreemapDir{Name: name, Path: path, Dirs: []*TreemapDir{}, Files: []*TreemapFile{}, byName: make(map[string]*TreemapDir)}
}

func (d *TreemapDir) child(name string) *TreemapDir {
	if dir, ok := d.byName[name]; ok {
		return dir
	}
	dir := newTreemapDir(name, strings.TrimPrefix(d.Path+"/"+name, "/"))
	d.byName[name] = dir
	d.Dirs = append(d.Dirs, dir)
	return dir
}

// finish adds up the metrics of the files and subdirectories.
func (d *TreemapDir) finish(scale *ComplexityScale) {
	for _, file := range d.Files {
		d.Own.add(file.TreemapStats)
	}
	d.Total = d.Own
	for _, dir := range d.Dirs {
		dir.finish(scale)
		d.Total.add(dir.Total)
	}
	d.Own.finish(scale)
	d.Total.finish(scale)
}

func (s *TreemapStats) add(other TreemapStats) {
	s.LOC += other.LOC
	s.Files += other.Files
	s.Functions += other.Functions
	s.complexitySum += other.complexitySum
}

// finish works out the average and its color.
func (s *TreemapStats) finish(scale *ComplexityScale) {
	s.Color = noComplexityColor
	if s.Functions > 0 {
		average := float64(s.complexitySum) / float64(s.Functions)
		s.Complexity, s.Color = &average, scale.Color(average)
	}
}
