package config

import (
	"errors"
	"fmt"
	"math"

	"github.com/daniel-munoz/code-review-assistant/internal/formula"
)

// CustomMetric is a number that users define with a formula. With a threshold,
// it also reports issues.
type CustomMetric struct {
	Name        string   `mapstructure:"name" yaml:"name"` // Also the issue type in reports
	Description string   `mapstructure:"description" yaml:"description"`
	Formula     string   `mapstructure:"formula" yaml:"formula"`
	Level       string   `mapstructure:"level" yaml:"level,omitempty"` // See LevelOrDefault
	Threshold   *float64 `mapstructure:"threshold" yaml:"threshold,omitempty"`
	FlagWhen    string   `mapstructure:"flag_when" yaml:"flag_when,omitempty"` // See FlagsBelow
	Severity    string   `mapstructure:"severity" yaml:"severity,omitempty"`   // Set if Threshold is
	Enabled     *bool    `mapstructure:"enabled" yaml:"enabled,omitempty"`     // nil means true
}

const (
	FlagAbove = "above"
	FlagBelow = "below"
)

var (
	metricKeys = []string{"name", "description", "formula", "level", "threshold", "flag_when", "severity", "enabled"}

	// thresholdKeys mean nothing without a threshold.
	thresholdKeys = []string{"severity", "flag_when"}
)

// IsEnabled reports whether the metric is on.
func (m CustomMetric) IsEnabled() bool { return m.Enabled == nil || *m.Enabled }

// FlagsBelow reports whether values below the threshold are the bad ones.
func (m CustomMetric) FlagsBelow() bool { return m.FlagWhen == FlagBelow }

// LevelOrDefault returns what the metric is calculated for: files by default.
func (m CustomMetric) LevelOrDefault() formula.Level {
	if m.Level == "" {
		return formula.File
	}
	return formula.Level(m.Level)
}

// Parse reads the formula of the metric.
func (m CustomMetric) Parse() (*formula.Formula, error) {
	return formula.Parse(m.Formula, m.LevelOrDefault())
}

// checkMetrics checks every metric of the list at p. value is what the file holds.
func (f *findings) checkMetrics(p Problem, value any, lines map[string]int) {
	metrics, ok := value.([]any)
	if !ok {
		f.fail(p, fmt.Sprintf("expected %s, got %s", kindNames[kindMetrics], describe(value)))
		return
	}
	c := ruleChecker{found: f, file: p.File, lines: lines}
	for i, metric := range metrics {
		key := fmt.Sprintf("%s[%d]", p.Name, i)
		if fields, ok := c.section(key, metric, metricKeys); ok {
			c.checkMetric(key, fields)
		}
	}
}

func (c *ruleChecker) checkMetric(key string, fields map[string]any) {
	if name, ok := c.text(key, fields, "name"); ok {
		c.checkName(key+".name", name, metricNames)
	}
	c.text(key, fields, "description")
	level, knownLevel := c.optionalText(key, fields, "level", formula.Levels())
	if source, ok := c.text(key, fields, "formula"); ok && knownLevel {
		c.checkFormula(key+".formula", CustomMetric{Formula: source, Level: level})
	}
	c.checkThreshold(key, fields)
	c.checkEnabled(key, fields)
}

func (c *ruleChecker) checkFormula(key string, metric CustomMetric) {
	_, err := metric.Parse()
	if err == nil {
		return
	}
	message := err.Error()
	var unknown *formula.UnknownNameError
	if errors.As(err, &unknown) {
		if suggestion := closestOf(unknown.Name, unknown.Known); suggestion != "" {
			message += fmt.Sprintf(" (did you mean %s?)", suggestion)
		}
	}
	c.fail(key, message)
}

// checkThreshold checks the threshold and the keys that say what to do with it.
func (c *ruleChecker) checkThreshold(key string, fields map[string]any) {
	threshold := fields["threshold"]
	if threshold == nil {
		for _, name := range thresholdKeys {
			if fields[name] != nil {
				c.found.warn(c.problem(key+"."+name), "has no effect without a threshold")
			}
		}
	} else if number, ok := (setting{kind: kindFloat}).parse(threshold); !ok || !isFinite(number) {
		c.fail(key+".threshold", fmt.Sprintf("expected %s, got %s", kindNames[kindFloat], describe(threshold)))
	} else if fields["severity"] == nil {
		c.fail(key+".severity", "required with a threshold")
	}
	c.optionalText(key, fields, "severity", ruleSeverities)
	c.optionalText(key, fields, "flag_when", []string{FlagAbove, FlagBelow})
}

func isFinite(number any) bool {
	f, ok := number.(float64)
	return ok && !math.IsInf(f, 0) && !math.IsNaN(f)
}

// optionalText returns a field with one of the options, or "" if it isn't set.
func (c *ruleChecker) optionalText(key string, fields map[string]any, name string, options []string) (text string, ok bool) {
	if fields[name] == nil {
		return "", true
	}
	text, ok = c.text(key, fields, name)
	return text, ok && c.checkOption(key+"."+name, text, options)
}
