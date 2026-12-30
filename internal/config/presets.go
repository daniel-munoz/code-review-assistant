package config

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"
)

// builtinPresetNames lists the embedded presets in display order.
var builtinPresetNames = []string{"strict", "standard", "relaxed"}

//go:embed presets/*.yaml
var builtinPresetFS embed.FS

// Preset is a named set of analysis thresholds and detector switches.
//
// A preset only covers the keys in PresetAnalysis. It never changes whether
// coverage runs, output, storage, workers or exclude patterns.
type Preset struct {
	Name        string         `yaml:"name"`
	Description string         `yaml:"description"`
	Analysis    PresetAnalysis `yaml:"analysis"`

	// Label identifies the preset in reports: the built-in name, or the
	// file path exactly as given.
	Label string `yaml:"-"`

	warnings []Problem // unusual values, reported when the preset is used
}

// PresetAnalysis holds the analysis settings a preset may set. Nil fields are
// left unchanged when the preset is applied.
type PresetAnalysis struct {
	LargeFileThreshold      *int     `yaml:"large_file_threshold"`
	LongFunctionThreshold   *int     `yaml:"long_function_threshold"`
	MinCommentRatio         *float64 `yaml:"min_comment_ratio"`
	ComplexityThreshold     *int     `yaml:"complexity_threshold"`
	MinMaintainability      *int     `yaml:"min_maintainability"`
	MaxParameters           *int     `yaml:"max_parameters"`
	MaxNestingDepth         *int     `yaml:"max_nesting_depth"`
	MaxReturnStatements     *int     `yaml:"max_return_statements"`
	DetectMagicNumbers      *bool    `yaml:"detect_magic_numbers"`
	DetectDuplicateErrors   *bool    `yaml:"detect_duplicate_errors"`
	DetectNonNullAssertions *bool    `yaml:"detect_non_null_assertions"`
	DetectRunBlocking       *bool    `yaml:"detect_run_blocking"`
	MinCoverageThreshold    *float64 `yaml:"min_coverage_threshold"`
	MaxImports              *int     `yaml:"max_imports"`
	MaxExternalDependencies *int     `yaml:"max_external_dependencies"`
	DetectCircularDeps      *bool    `yaml:"detect_circular_deps"`
	DuplicateMinLines       *int     `yaml:"duplicate_min_lines"`
	DuplicateMinTokens      *int     `yaml:"duplicate_min_tokens"`
	ChurnThreshold          *int     `yaml:"churn_threshold"`
	HotspotThreshold        *int     `yaml:"hotspot_threshold"`
}

// presetField maps one preset key to its PresetAnalysis and AnalysisConfig fields.
type presetField struct {
	key   string // key under "analysis." in config files
	value func(*PresetAnalysis) (any, bool)
	apply func(*PresetAnalysis, *AnalysisConfig)
}

func (f presetField) isSet(p *PresetAnalysis) bool {
	_, ok := f.value(p)
	return ok
}

func field[T any](key string, src func(*PresetAnalysis) *T, dst func(*AnalysisConfig) *T) presetField {
	return presetField{
		key: key,
		value: func(p *PresetAnalysis) (any, bool) {
			if v := src(p); v != nil {
				return *v, true
			}
			return nil, false
		},
		apply: func(p *PresetAnalysis, a *AnalysisConfig) {
			if v := src(p); v != nil {
				*dst(a) = *v
			}
		},
	}
}

// presetFields is the single list of keys a preset may set.
var presetFields = []presetField{
	field("large_file_threshold", func(p *PresetAnalysis) *int { return p.LargeFileThreshold }, func(a *AnalysisConfig) *int { return &a.LargeFileThreshold }),
	field("long_function_threshold", func(p *PresetAnalysis) *int { return p.LongFunctionThreshold }, func(a *AnalysisConfig) *int { return &a.LongFunctionThreshold }),
	field("min_comment_ratio", func(p *PresetAnalysis) *float64 { return p.MinCommentRatio }, func(a *AnalysisConfig) *float64 { return &a.MinCommentRatio }),
	field("complexity_threshold", func(p *PresetAnalysis) *int { return p.ComplexityThreshold }, func(a *AnalysisConfig) *int { return &a.ComplexityThreshold }),
	field("min_maintainability", func(p *PresetAnalysis) *int { return p.MinMaintainability }, func(a *AnalysisConfig) *int { return &a.MinMaintainability }),
	field("max_parameters", func(p *PresetAnalysis) *int { return p.MaxParameters }, func(a *AnalysisConfig) *int { return &a.MaxParameters }),
	field("max_nesting_depth", func(p *PresetAnalysis) *int { return p.MaxNestingDepth }, func(a *AnalysisConfig) *int { return &a.MaxNestingDepth }),
	field("max_return_statements", func(p *PresetAnalysis) *int { return p.MaxReturnStatements }, func(a *AnalysisConfig) *int { return &a.MaxReturnStatements }),
	field("detect_magic_numbers", func(p *PresetAnalysis) *bool { return p.DetectMagicNumbers }, func(a *AnalysisConfig) *bool { return &a.DetectMagicNumbers }),
	field("detect_duplicate_errors", func(p *PresetAnalysis) *bool { return p.DetectDuplicateErrors }, func(a *AnalysisConfig) *bool { return &a.DetectDuplicateErrors }),
	field("detect_non_null_assertions", func(p *PresetAnalysis) *bool { return p.DetectNonNullAssertions }, func(a *AnalysisConfig) *bool { return &a.DetectNonNullAssertions }),
	field("detect_run_blocking", func(p *PresetAnalysis) *bool { return p.DetectRunBlocking }, func(a *AnalysisConfig) *bool { return &a.DetectRunBlocking }),
	field("min_coverage_threshold", func(p *PresetAnalysis) *float64 { return p.MinCoverageThreshold }, func(a *AnalysisConfig) *float64 { return &a.MinCoverageThreshold }),
	field("max_imports", func(p *PresetAnalysis) *int { return p.MaxImports }, func(a *AnalysisConfig) *int { return &a.MaxImports }),
	field("max_external_dependencies", func(p *PresetAnalysis) *int { return p.MaxExternalDependencies }, func(a *AnalysisConfig) *int { return &a.MaxExternalDependencies }),
	field("detect_circular_deps", func(p *PresetAnalysis) *bool { return p.DetectCircularDeps }, func(a *AnalysisConfig) *bool { return &a.DetectCircularDeps }),
	field("duplicate_min_lines", func(p *PresetAnalysis) *int { return p.DuplicateMinLines }, func(a *AnalysisConfig) *int { return &a.DuplicateMinLines }),
	field("duplicate_min_tokens", func(p *PresetAnalysis) *int { return p.DuplicateMinTokens }, func(a *AnalysisConfig) *int { return &a.DuplicateMinTokens }),
	field("churn_threshold", func(p *PresetAnalysis) *int { return p.ChurnThreshold }, func(a *AnalysisConfig) *int { return &a.ChurnThreshold }),
	field("hotspot_threshold", func(p *PresetAnalysis) *int { return p.HotspotThreshold }, func(a *AnalysisConfig) *int { return &a.HotspotThreshold }),
}

// ApplyTo copies the preset's set values onto a, leaving the rest unchanged.
func (p *Preset) ApplyTo(a *AnalysisConfig) {
	for _, f := range presetFields {
		f.apply(&p.Analysis, a)
	}
}

// SetViperDefaults registers the preset's set values as viper defaults, so
// values from a config file still override them.
func (p *Preset) SetViperDefaults(v *viper.Viper) {
	for _, f := range presetFields {
		if val, ok := f.value(&p.Analysis); ok {
			v.SetDefault("analysis."+f.key, val)
		}
	}
}

// applyFilePreset applies the config file's "preset:" to v just above the
// defaults and returns it. An explicit preset replaces it, so then it is nil.
func applyFilePreset(v *viper.Viper, configFile, explicit string) (*Preset, error) {
	if explicit != "" || !v.InConfig("preset") {
		return nil, nil
	}

	preset, err := LoadPreset(v.GetString("preset"), filepath.Dir(configFile))
	if err == nil {
		preset.SetViperDefaults(v)
	}
	return preset, err
}

// withPreset applies an explicit preset over cfg (above the config file and
// env), records the effective preset's label, and returns that preset.
func withPreset(cfg *Config, preset *Preset, explicit string) (*Config, *Preset, error) {
	if explicit != "" {
		var err error
		if preset, err = LoadPreset(explicit, ""); err != nil {
			return nil, nil, err
		}
		preset.ApplyTo(&cfg.Analysis)
	}

	cfg.Preset = ""
	if preset != nil {
		cfg.Preset = preset.Label
	}
	return cfg, preset, nil
}

// IsPresetPath reports whether value names a preset file rather than a
// built-in preset: it contains a path separator or has a YAML extension.
func IsPresetPath(value string) bool {
	if strings.ContainsRune(value, '/') || strings.ContainsRune(value, filepath.Separator) {
		return true
	}
	ext := strings.ToLower(filepath.Ext(value))
	return ext == ".yaml" || ext == ".yml"
}

// LoadPreset loads a built-in preset by name (case-insensitive) or a preset
// file by path. Relative paths resolve against baseDir (the working directory
// when baseDir is empty).
func LoadPreset(value, baseDir string) (*Preset, error) {
	value = strings.TrimSpace(value)
	if IsPresetPath(value) {
		return loadPresetFile(value, baseDir)
	}

	name := strings.ToLower(value)
	data, err := BuiltinPresetYAML(name)
	if err != nil {
		return nil, err
	}
	return parsePreset(data, name, name)
}

func loadPresetFile(value, baseDir string) (*Preset, error) {
	path := value
	if !filepath.IsAbs(path) && baseDir != "" {
		path = filepath.Join(baseDir, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, problem.Unreadable(problem.BadPreset, "the preset "+value, value, "check the path, or use a built-in preset; show-preset strict prints one to start from", err)
	}
	return parsePreset(data, path, value)
}

// parsePreset decodes preset YAML, rejecting any key a preset may not set.
// source names the preset in error messages; label becomes its Label.
func parsePreset(data []byte, source, label string) (*Preset, error) {
	p := Preset{Label: label}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&p); err != nil && !errors.Is(err, io.EOF) {
		return nil, unusablePreset(source, data, err)
	}

	var found findings
	found.checkPreset(&p, source, data)
	if err := found.err(); err != nil {
		return nil, err
	}
	p.warnings = found.warnings
	return &p, nil
}

// unusablePreset explains why the YAML of a preset can't be read, with the key of
// each mistake.
func unusablePreset(source string, data []byte, err error) error {
	keys := map[int]string{}
	var root yaml.Node
	if yaml.Unmarshal(data, &root) == nil {
		walkKeys(&root, "", func(path string, line int) { keys[line] = path })
	}
	p := &problem.Error{Code: problem.BadPreset, Cause: err, Fix: "correct the file; show-preset strict prints a preset with every setting it can have"}
	var texts []string
	for _, mistake := range problem.YAMLMistakes(data, err) {
		text := mistake.Text
		if mistake.Key != "" {
			text = "not a setting of presets" + problem.DidYouMean(mistake.Key, presetKeys())
		}
		if key := keys[mistake.Line]; key != "" {
			text = key + ": " + text
		}
		texts = append(texts, fmt.Sprintf("line %d: %s", mistake.Line, text))
		p.Lines = append(p.Lines, problem.Quote(data, mistake.Line)...)
		if mistake.Fix != "" {
			p.Fix = mistake.Fix
		}
	}
	p.Message = fmt.Sprintf("invalid preset %q: %s", source, strings.Join(texts, "; "))
	return p
}

func presetKeys() []string {
	names := make([]string, 0, len(presetFields))
	for _, field := range presetFields {
		names = append(names, field.key)
	}
	return names
}

// walkKeys calls visit with the dotted path and line of every mapping key and
// list item.
func walkKeys(n *yaml.Node, prefix string, visit func(path string, line int)) {
	if n.Kind == yaml.DocumentNode {
		for _, c := range n.Content {
			walkKeys(c, prefix, visit)
		}
		return
	}
	if n.Kind == yaml.SequenceNode {
		for i, item := range n.Content {
			path := fmt.Sprintf("%s[%d]", prefix, i)
			visit(path, item.Line)
			walkKeys(item, path, visit)
		}
		return
	}
	if n.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		path := k.Value
		if prefix != "" {
			path = prefix + "." + k.Value
		}
		visit(path, k.Line)
		walkKeys(v, path, visit)
	}
}

// BuiltinPresetYAML returns the embedded YAML of a built-in preset.
func BuiltinPresetYAML(name string) ([]byte, error) {
	for _, n := range builtinPresetNames {
		if n == name {
			return builtinPresetFS.ReadFile("presets/" + n + ".yaml")
		}
	}
	return nil, problem.New(problem.BadPreset, fmt.Sprintf("unknown preset %q%s", name, problem.DidYouMean(name, builtinPresetNames)),
		"use "+problem.Or(builtinPresetNames)+", or the path of a preset file")
}

// BuiltinPresets returns the built-in presets in display order.
func BuiltinPresets() []*Preset {
	presets := make([]*Preset, 0, len(builtinPresetNames))
	for _, name := range builtinPresetNames {
		p, err := LoadPreset(name, "")
		if err != nil {
			panic(fmt.Sprintf("embedded preset %s is invalid: %v", name, err)) // covered by tests
		}
		presets = append(presets, p)
	}
	return presets
}
