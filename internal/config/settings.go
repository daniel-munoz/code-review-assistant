package config

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/constants"
	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"gopkg.in/yaml.v3"
)

// settingKind is the type of value a setting takes.
type settingKind int

const (
	kindString settingKind = iota
	kindInt
	kindFloat
	kindBool
	kindList
	kindRules
	kindMetrics
	kindProjects
)

// kindNames says what each kind expects, for error messages.
var kindNames = map[settingKind]string{
	kindString: "text",
	kindInt:    "a whole number",
	kindFloat:  "a number",
	kindBool:   "true or false",
	kindList:   "a list of text",
	kindRules:  "a list of rules",

	kindMetrics:  "a list of metrics",
	kindProjects: "a list of projects",
}

// setting describes one key a config file may set.
type setting struct {
	key   string // dotted path, such as "analysis.max_imports"
	kind  settingKind
	index []int // field path in Config
}

// envVar returns the environment variable that overrides the setting.
func (s setting) envVar() string { return envVarFor(s.key) }

func envVarFor(key string) string {
	return envPrefix + strings.ToUpper(strings.ReplaceAll(key, ".", "_"))
}

// coverageTimeoutKey is the setting behind AnalysisConfig.CoverageTimeoutOr.
const coverageTimeoutKey = "analysis.coverage_timeout_seconds"

// envPrefix starts the name of every environment variable CRA reads.
const envPrefix = "CRA_"

// settings lists every key in Config, in declaration order.
var settings = collectSettings(reflect.TypeOf(Config{}), "", nil)

func collectSettings(typ reflect.Type, prefix string, index []int) []setting {
	var out []setting
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		tag := f.Tag.Get("mapstructure")
		if tag == "-" {
			continue
		}
		path := append(append([]int{}, index...), i)
		if f.Type.Kind() == reflect.Struct {
			out = append(out, collectSettings(f.Type, prefix+tag+".", path)...)
			continue
		}
		out = append(out, setting{key: prefix + tag, kind: kindOf(f.Type), index: path})
	}
	return out
}

func kindOf(typ reflect.Type) settingKind {
	switch typ.Kind() {
	case reflect.Int:
		return kindInt
	case reflect.Float64:
		return kindFloat
	case reflect.Bool:
		return kindBool
	case reflect.Slice:
		return kindOfList(typ.Elem())
	case reflect.String:
		return kindString
	default:
		panic(fmt.Sprintf("config field type %s has no setting kind", typ))
	}
}

func kindOfList(item reflect.Type) settingKind {
	switch {
	case item == reflect.TypeOf(ProjectConfig{}):
		return kindProjects
	case item == reflect.TypeOf(CustomMetric{}):
		return kindMetrics
	case item.Kind() == reflect.Struct:
		return kindRules
	}
	return kindList
}

func findSetting(key string) *setting {
	for i := range settings {
		if settings[i].key == key {
			return &settings[i]
		}
	}
	return nil
}

// isSection reports whether key groups other settings, like "analysis".
func isSection(key string) bool {
	for _, s := range settings {
		if strings.HasPrefix(s.key, key+".") {
			return true
		}
	}
	return false
}

// numberRule limits a numeric setting. Values outside min and max are errors;
// values outside low and high are allowed but unusual.
type numberRule struct {
	min, max  float64
	low, high float64
}

var noLimit = math.Inf(1)

// numberRules covers every numeric setting. A low of 0 means that 0 is a
// normal choice, usually because it switches the check off.
var numberRules = map[string]numberRule{
	"analysis.large_file_threshold":      {min: 0, max: noLimit, low: 50, high: 5000},
	"analysis.long_function_threshold":   {min: 0, max: noLimit, low: 5, high: 500},
	"analysis.min_comment_ratio":         {min: 0, max: 1, low: 0, high: 0.5},
	"analysis.complexity_threshold":      {min: 0, max: noLimit, low: 2, high: 50},
	"analysis.min_maintainability":       {min: 0, max: 100, low: 0, high: 100},
	"analysis.max_parameters":            {min: 0, max: noLimit, low: 0, high: 20},
	"analysis.max_nesting_depth":         {min: 0, max: noLimit, low: 0, high: 15},
	"analysis.max_return_statements":     {min: 0, max: noLimit, low: 0, high: 20},
	"analysis.min_coverage_threshold":    {min: 0, max: 100, low: 0, high: 100},
	"analysis.coverage_timeout_seconds":  {min: 0, max: noLimit, low: 1, high: 3600},
	"analysis.max_imports":               {min: 0, max: noLimit, low: 1, high: 100},
	"analysis.max_external_dependencies": {min: 0, max: noLimit, low: 0, high: 200},
	"analysis.duplicate_min_lines":       {min: 1, max: noLimit, low: 3, high: 500},
	"analysis.duplicate_min_tokens":      {min: 1, max: noLimit, low: 20, high: 5000},
	"analysis.churn_days":                {min: 0, max: noLimit, low: 0, high: 3650},
	"analysis.churn_max_commits":         {min: 0, max: noLimit, low: 0, high: 100000},
	"analysis.churn_threshold":           {min: 0, max: noLimit, low: 0, high: 5000},
	"analysis.hotspot_threshold":         {min: 0, max: 100, low: 0, high: 100},
	"analysis.hotspot_count":             {min: 1, max: noLimit, low: 1, high: 100},
	"analysis.hotspot_churn_weight":      {min: 0.1, max: 10, low: 0.1, high: 10},
	"analysis.hotspot_complexity_weight": {min: 0.1, max: 10, low: 0.1, high: 10},
	"analysis.workers":                   {min: 0, max: noLimit, low: 0, high: 256},
	"comparison.stable_threshold":        {min: 0, max: noLimit, low: 0, high: 50},
}

// settingOptions lists the values of settings that take one of a fixed set.
var settingOptions = map[string][]string{
	"language":        {"auto", "all", "go", "python", "javascript", "kotlin", "java"},
	"output.format":   {"console", "markdown", "md", "json", "html", "sarif"},
	"storage.backend": {"file", "sqlite"},
}

// Options returns the values a setting accepts, such as "output.format", or nil
// when it isn't limited to a fixed set.
func Options(key string) []string {
	return slices.Clone(settingOptions[key])
}

// deprecatedKeys maps a setting that was removed or renamed to what to do
// instead. Add a key here when removing it from Config.
var deprecatedKeys = map[string]string{}

// check returns why value can't be used for the setting (invalid), or else why
// it looks like a mistake (unusual). Both are empty for a normal value.
func (s setting) check(value any) (invalid, unusual string) {
	if s.kind == kindList {
		return checkList(value), ""
	}
	if s.kind == kindRules || s.kind == kindMetrics || s.kind == kindProjects {
		// Those in a config file go to checkEntries instead.
		return fmt.Sprintf("expected %s, got %s", kindNames[s.kind], describe(value)), ""
	}
	parsed, ok := s.parse(value)
	if !ok {
		return fmt.Sprintf("expected %s, got %s", kindNames[s.kind], describe(value)), ""
	}
	switch v := parsed.(type) {
	case string:
		return s.checkOption(v), ""
	case float64:
		return numberRules[s.key].check(v)
	}
	return "", ""
}

// parse converts value the way loading does, but refuses conversions that
// would change it, such as 12.7 to 12. Numbers are returned as float64.
func (s setting) parse(value any) (any, bool) {
	switch value.(type) {
	case string, bool, int, int64, uint64, float64:
	default:
		return nil, false
	}

	text := fmt.Sprint(value)
	switch s.kind {
	case kindInt:
		return parseWhole(value, text)
	case kindFloat:
		f, err := strconv.ParseFloat(text, 64)
		return f, err == nil
	case kindBool:
		b, err := strconv.ParseBool(text)
		return b, err == nil
	default:
		return text, true
	}
}

// parseWhole parses a whole number, accepting a float like 12.0 but not 12.7.
func parseWhole(value any, text string) (float64, bool) {
	if f, isFloat := value.(float64); isFloat {
		return f, f == math.Trunc(f) && !math.IsInf(f, 0)
	}
	n, err := strconv.ParseInt(text, 0, strconv.IntSize)
	return float64(n), err == nil
}

func (s setting) checkOption(value string) string {
	options, limited := settingOptions[s.key]
	if !limited {
		return ""
	}
	for _, o := range options {
		if o == value {
			return ""
		}
	}
	return unknownOption(value, options)
}

func unknownOption(value string, options []string) string {
	hint := ""
	if suggestion := problem.Closest(value, options); suggestion != "" {
		hint = fmt.Sprintf("did you mean %s? ", suggestion)
	}
	return fmt.Sprintf("unknown value %q (%svalid: %s)", value, hint, strings.Join(options, ", "))
}

func (r numberRule) check(v float64) (invalid, unusual string) {
	if !(v >= r.min && v <= r.max) { // written so that NaN fails
		want := fmt.Sprintf("between %v and %v", r.min, r.max)
		if r.max == noLimit {
			want = fmt.Sprintf("%v or more", r.min)
		}
		return fmt.Sprintf("must be %s, got %v", want, v), ""
	}
	if v < r.low || v > r.high {
		return "", fmt.Sprintf("%v is unusual (typical: %v to %v)", v, r.low, r.high)
	}
	return "", ""
}

func checkList(value any) string {
	items, ok := value.([]any)
	if !ok {
		if _, isText := value.(string); isText {
			return "" // comma-separated
		}
		return fmt.Sprintf("expected %s, got %s", kindNames[kindList], describe(value))
	}
	for _, item := range items {
		switch item.(type) {
		case []any, map[string]any, nil:
			return fmt.Sprintf("expected %s, got %s inside it", kindNames[kindList], describe(item))
		}
	}
	return ""
}

// describe names a config value in an error message.
func describe(value any) string {
	switch v := value.(type) {
	case nil:
		return "nothing"
	case string:
		return strconv.Quote(v)
	case []any:
		return "a list"
	case map[string]any:
		return "a section"
	default:
		return fmt.Sprint(v)
	}
}

// YAML returns the configuration as a config file that loads back to the same
// values.
func (c *Config) YAML() ([]byte, error) {
	root := &yaml.Node{Kind: yaml.MappingNode}
	sections := map[string]*yaml.Node{"": root}
	comment := "" // goes above the next setting
	for _, s := range settings {
		if s.key == "preset" && c.Preset == "" {
			continue // an empty preset name is not valid
		}
		if s.key == coverageTimeoutKey && !c.Analysis.CoverageTimeoutSet {
			// As a value it would count as chosen when the file is loaded.
			comment = fmt.Sprintf("coverage_timeout_seconds: %d (default; %d for Python)",
				c.Analysis.CoverageTimeout, constants.DefaultPythonCoverageTimeout)
			continue
		}
		value := &yaml.Node{}
		if err := value.Encode(reflect.ValueOf(c).Elem().FieldByIndex(s.index).Interface()); err != nil {
			return nil, fmt.Errorf("failed to write setting %s: %w", s.key, err)
		}

		section, name, nested := strings.Cut(s.key, ".")
		if !nested {
			section, name = "", s.key
		}
		if sections[section] == nil {
			sections[section] = &yaml.Node{Kind: yaml.MappingNode}
			root.Content = append(root.Content, scalarNode(section), sections[section])
		}
		nameNode := scalarNode(name)
		nameNode.HeadComment, comment = comment, ""
		sections[section].Content = append(sections[section].Content, nameNode, value)
	}
	return yaml.Marshal(root)
}

func scalarNode(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Value: value}
}
