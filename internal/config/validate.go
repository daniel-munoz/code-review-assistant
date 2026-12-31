package config

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"
)

// Problem is one mistake found in a config file, preset file or environment
// variable.
type Problem struct {
	File    string // file the setting is in ("" for an environment variable)
	Line    int    // line in File, or 0 when unknown
	Name    string // setting key, or the environment variable's name
	Message string
}

// String formats the problem as "file:line: setting: message".
func (p Problem) String() string {
	where := ""
	if p.File != "" {
		where = p.File + ": "
		if p.Line > 0 {
			where = fmt.Sprintf("%s:%d: ", p.File, p.Line)
		}
	}
	return where + p.Name + ": " + p.Message
}

// InvalidError reports every setting whose value can't be used.
type InvalidError struct {
	Problems []Problem
}

func (e *InvalidError) Error() string {
	lines := make([]string, 0, len(e.Problems)+1)
	lines = append(lines, fmt.Sprintf("invalid configuration, %d error(s):", len(e.Problems)))
	for _, p := range e.Problems {
		lines = append(lines, "  "+p.String())
	}
	return strings.Join(lines, "\n")
}

// Problem describes the error with the lines of the files that it is about.
func (e *InvalidError) Problem() *problem.Error {
	count := "1 setting"
	if len(e.Problems) != 1 {
		count = fmt.Sprintf("%d settings", len(e.Problems))
	}
	files := map[string][]byte{}
	var lines []string
	for _, p := range e.Problems {
		content, read := files[p.File]
		if !read && p.File != "" {
			content, _ = os.ReadFile(p.File) // Without it, only the line is missing
			files[p.File] = content
		}
		lines = append(lines, p.String())
		if p.File != "" {
			lines = append(lines, problem.Quote(content, p.Line)...)
		}
	}
	return &problem.Error{
		Code: problem.ConfigSetting, Message: count + " can't be used", Lines: lines, Cause: e,
		Fix: "correct what is listed, and check it with code-review-assistant config validate",
	}
}

// findings collects the problems of one load by severity.
type findings struct {
	errors   []Problem
	warnings []Problem
	unknown  []Problem // the warnings that are about a setting of the file that doesn't exist

	customNames map[string]string // "rule" or "metric", by the names of those checked so far
}

func (f *findings) err() error {
	if len(f.errors) == 0 {
		return nil
	}
	return &InvalidError{Problems: f.errors}
}

// add checks value for s and records what it finds at p's location.
func (f *findings) add(p Problem, s *setting, value any) {
	invalid, unusual := s.check(value)
	switch {
	case invalid != "":
		f.fail(p, invalid)
	case unusual != "":
		f.warn(p, unusual)
	}
}

func (f *findings) fail(p Problem, message string) {
	p.Message = message
	f.errors = append(f.errors, p)
}

func (f *findings) warn(p Problem, message string) {
	p.Message = message
	f.warnings = append(f.warnings, p)
}

// checkFile checks every key the config file sets. file must hold only the
// config file's values, without defaults or environment variables.
func (f *findings) checkFile(file *viper.Viper) {
	path := file.ConfigFileUsed()
	if path == "" {
		return
	}
	lines := fileKeyLines(path)
	keys := file.AllKeys()
	sort.Slice(keys, func(i, j int) bool {
		if a, b := lines[keys[i]], lines[keys[j]]; a != b {
			return a < b
		}
		return keys[i] < keys[j]
	})

	reported := map[string]bool{}
	for _, key := range keys {
		value := file.Get(key)
		if parent := enclosingSetting(key); parent != nil {
			// The file nests keys under a setting that takes a plain value.
			key, value = parent.key, map[string]any{}
		}
		if reported[key] {
			continue
		}
		reported[key] = true
		p := Problem{File: path, Line: lines[key], Name: key}
		if !f.checkEntries(p, value, lines) {
			f.checkKey(p, key, value)
		}
	}
}

// checkEntries checks a list of rules, metrics or projects, and reports whether p is one.
func (f *findings) checkEntries(p Problem, value any, lines map[string]int) bool {
	s := findSetting(p.Name)
	if s == nil || value == nil {
		return false
	}
	switch s.kind {
	case kindRules:
		f.checkRules(p, value, lines)
	case kindMetrics:
		f.checkMetrics(p, value, lines)
	case kindProjects:
		f.checkProjects(p, value, lines)
	default:
		return false
	}
	return true
}

func (f *findings) checkKey(p Problem, key string, value any) {
	s := findSetting(key)
	switch {
	case s != nil && value != nil:
		f.add(p, s, value)
	case s != nil:
		// "key:" with no value keeps the default.
	case deprecatedKeys[key] != "":
		f.warn(p, "deprecated and ignored: "+deprecatedKeys[key])
	case isSection(key):
		if value != nil {
			f.fail(p, "expected a section, got "+describe(value))
		}
	default:
		f.warn(p, unknownMessage(suggestKey(key)))
		f.unknown = append(f.unknown, f.warnings[len(f.warnings)-1])
	}
}

// enclosingSetting returns the setting that key is nested under, if any.
func enclosingSetting(key string) *setting {
	for i := range settings {
		if strings.HasPrefix(key, settings[i].key+".") {
			return &settings[i]
		}
	}
	return nil
}

// checkEnv checks the CRA_* environment variables.
func (f *findings) checkEnv() {
	known := map[string]bool{}
	for i := range settings {
		name := settings[i].envVar()
		known[name] = true
		if value := os.Getenv(name); value != "" {
			f.add(Problem{Name: name}, &settings[i], value)
		}
	}
	for key, guidance := range deprecatedKeys {
		name := envVarFor(key)
		known[name] = true
		if os.Getenv(name) != "" {
			f.warn(Problem{Name: name}, "deprecated and ignored: "+guidance)
		}
	}
	f.checkUnknownEnv(known)
}

// checkUnknownEnv warns about CRA_* variables that look like a misspelled
// setting. Others may belong to another tool, since CRA_ is a short prefix.
// known holds the names already checked.
func (f *findings) checkUnknownEnv(known map[string]bool) {
	for _, entry := range os.Environ() {
		name, value, _ := strings.Cut(entry, "=")
		if value == "" || known[name] || !strings.HasPrefix(name, envPrefix) {
			continue
		}
		if suggestion := closest(name, func(s setting) string { return s.envVar() }); suggestion != "" || inEnvSection(name) {
			f.warn(Problem{Name: name}, unknownMessage(suggestion))
		}
	}
}

// inEnvSection reports whether name starts like the variables of a section,
// such as CRA_ANALYSIS_.
func inEnvSection(name string) bool {
	for _, s := range settings {
		if section, _, nested := strings.Cut(s.key, "."); nested && strings.HasPrefix(name, envVarFor(section)+"_") {
			return true
		}
	}
	return false
}

func unknownMessage(suggestion string) string {
	if suggestion == "" {
		return "unknown setting, ignored"
	}
	return fmt.Sprintf("unknown setting, ignored (did you mean %s?)", suggestion)
}

// suggestKey returns the setting an unknown key was probably meant to be: the
// same name in another section, a longer name starting with it, or a close
// spelling.
func suggestKey(key string) string {
	name := lastPart(key)
	for _, s := range settings {
		if lastPart(s.key) == name {
			return s.key
		}
	}
	for _, s := range settings {
		if strings.HasPrefix(s.key, key+"_") {
			return s.key
		}
	}
	return closest(key, func(s setting) string { return s.key })
}

func lastPart(key string) string {
	return key[strings.LastIndex(key, ".")+1:]
}

// closest returns the setting name that name was probably meant to be, or "".
func closest(name string, nameOf func(setting) string) string {
	names := make([]string, 0, len(settings))
	for _, s := range settings {
		names = append(names, nameOf(s))
	}
	return problem.Closest(name, names)
}

// checkPreset checks the values a preset file sets.
func (f *findings) checkPreset(p *Preset, source string, data []byte) {
	lines := keyLines(data)
	for _, field := range presetFields {
		value, ok := field.value(&p.Analysis)
		if !ok {
			continue
		}
		key := "analysis." + field.key
		f.add(Problem{File: source, Line: lines[key], Name: key}, findSetting(key), value)
	}
}

// fileKeyLines returns the line of each key in a config file. It is empty for
// formats other than YAML and JSON.
func fileKeyLines(path string) map[string]int {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return keyLines(data)
}

// keyLines returns the line of each dotted key path in a YAML document, in
// lower case like viper's keys. Items of a list are key[0], key[1] and so on.
func keyLines(data []byte) map[string]int {
	var root yaml.Node
	if yaml.Unmarshal(data, &root) != nil {
		return nil
	}
	lines := map[string]int{}
	walkKeys(&root, "", func(path string, line int) { lines[strings.ToLower(path)] = line })
	return lines
}
