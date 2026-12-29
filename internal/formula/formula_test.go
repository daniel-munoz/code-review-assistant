package formula

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeScope has values by name. A name without one was not measured.
type fakeScope struct {
	values map[string]float64
	items  map[Kind][]map[string]float64
}

func lookup(values map[string]float64) Values {
	return func(name string) (float64, bool) {
		value, ok := values[name]
		return value, ok
	}
}

func (s fakeScope) Value(name string) (float64, bool) { return lookup(s.values)(name) }

func (s fakeScope) Items(kind Kind) []Values {
	var items []Values
	for _, item := range s.items[kind] {
		items = append(items, lookup(item))
	}
	return items
}

var sample = fakeScope{
	values: map[string]float64{"coverage": 40, "loc": 17, "functions": 3, "maintainability": 80, "imports": 0},
	items: map[Kind][]map[string]float64{
		Functions: {
			{"complexity": 3, "parameters": 0, "loc": 100, "coverage": 50},
			{"complexity": 12, "parameters": 4, "loc": 100, "coverage": 50},
			{"complexity": 6, "parameters": 2, "loc": 10}, // Coverage is not measured here
		},
		Files:     {{"loc": 100, "coverage": 50}, {"loc": 10}},
		Coverages: {{"coverage": 50}, {"coverage": 30}},
	},
}

func TestEval(t *testing.T) {
	for source, want := range map[string]float64{
		"7":                                      7,
		"1.5 + .5":                               2,
		"2 + 3 * 4":                              14,
		"(2 + 3) * 4":                            20,
		"10 - 4 - 3":                             3,
		"100 / 10 / 5":                           2,
		"-2 * -3":                                6,
		"2 - -3":                                 5,
		"loc % 5":                                2,
		"5.5 % 2":                                1.5,
		"loc\n  + 1":                             18,
		"if(coverage < 50, 1, 0)":                1,
		"if(coverage<=39.9,1,0)":                 0,
		"if(coverage >= 40, 1, 0)":               1,
		"if(coverage > 40, 1, 0)":                0,
		"if(loc == 17, 1, 0)":                    1,
		"if(loc != 17, 1, 0)":                    0,
		"if(not loc == 17, 1, 0)":                0,
		"if(loc > 1 and loc < 5, 1, 0)":          0,
		"if(loc > 1 or loc < 0 and loc<0,1,0)":   1, // "and" binds tighter
		"if((loc > 1 or loc < 0) and loc<0,1,0)": 0,
		"if(loc > 1, if(loc > 100, 2, 1), 0)":    1,
		"avg(complexity)":                        7,
		"max(parameters)":                        4,
		"min(complexity)":                        3,
		"sum(loc)":                               110,
		"count(complexity)":                      3,
		"count(complexity > 5)":                  2,
		"count(complexity > 5 and parameters > 2)": 1,
		"sum(complexity * parameters)":             60,
		"sum(complexity * loc)":                    1560, // A function has the values of its file
		"sum(if(complexity > 10, 2, 1))":           4,
		"avg(coverage)":                            40,
		"sum(complexity * (100 - coverage))":       750, // Only what was measured
		"sum(complexity) * (100 - coverage) / 100": 12.6,
		"count(complexity > 10) / functions * 100": 100.0 / 3,
	} {
		f, err := Parse(source, Project)
		if assert.NoError(t, err, source) {
			got, ok := f.Eval(sample)
			assert.True(t, ok, source)
			assert.InDelta(t, want, got, 1e-9, source)
		}
	}
}

func TestEval_NoValue(t *testing.T) {
	for _, source := range []string{
		"1 / 0", "1 / imports", "loc % imports",
		"changed_lines", "changed_lines + 1", "-changed_lines", // Not measured
		"if(changed_lines > 1, 1, 2)",
		"if(loc > 1, changed_lines, 2)",
		"avg(halstead_volume)", "sum(halstead_volume)", "count(halstead_volume > 1)",
		"max(churn)",
	} {
		f, err := Parse(source, Project)
		if assert.NoError(t, err, source) {
			_, ok := f.Eval(sample)
			assert.False(t, ok, source)
		}
	}

	f, err := Parse("if(loc > 1, 2, changed_lines)", Project)
	require.NoError(t, err)
	got, ok := f.Eval(sample)
	assert.True(t, ok, "the part that isn't used doesn't count")
	assert.InDelta(t, 2, got, 0)
}

func TestEval_WithoutItems(t *testing.T) {
	empty := fakeScope{}
	for source, want := range map[string]float64{"sum(complexity)": 0, "count(complexity > 1)": 0, "sum(loc)": 0} {
		f, err := Parse(source, File)
		require.NoError(t, err)
		got, ok := f.Eval(empty)
		assert.True(t, ok, source)
		assert.InDelta(t, want, got, 0, source)
	}
	for _, source := range []string{"avg(complexity)", "max(complexity)", "min(loc)", "sum(coverage)", "count(coverage > 1)"} {
		f, err := Parse(source, File)
		require.NoError(t, err)
		_, ok := f.Eval(empty)
		assert.False(t, ok, source)
	}
}

func TestEval_LogicStopsEarly(t *testing.T) {
	for source, want := range map[string]float64{
		"if(loc > 100 and changed_lines > 1, 1, 0)": 0,
		"if(loc > 1 or changed_lines > 1, 1, 0)":    1,
	} {
		f, err := Parse(source, Project)
		require.NoError(t, err)
		got, ok := f.Eval(sample)
		assert.True(t, ok, source)
		assert.InDelta(t, want, got, 0, source)
	}
}

func TestParse_Errors(t *testing.T) {
	for source, want := range map[string]string{
		"":                          "is empty",
		"1 +":                       "ends too early",
		"(loc":                      `expected ")" at the end`,
		"loc)":                      `unexpected ")" at position 4`,
		"loc loc":                   `unexpected "loc" at position 5`,
		"* 2":                       `unexpected "*" at position 1`,
		"loc $ 2":                   `unexpected "$" at position 5`,
		"é + 1 $":                   `unexpected "é" at position 1`,
		"1.2.3":                     `"1.2.3" is not a number`,
		"loc = 2":                   `unexpected "=" at position 5; use ==`,
		"loc > 1 && loc < 2":        `unexpected "&&" at position 9; use and`,
		"loc > 1 || loc < 2":        `unexpected "||" at position 9; use or`,
		"loc > 1":                   "gives true or false, not a number; use if(..., 1, 0)",
		"if(loc, 1, 0)":             "if needs a comparison first, such as if(loc > 0, 1, 0)",
		"if(loc > 1, 1)":            "if needs 3 values, got 2",
		"if(loc > 1, loc > 2, 0)":   `"if" needs numbers to choose from`,
		"avg()":                     "avg needs 1 value, got 0",
		"avg(loc, loc)":             "avg needs 1 value, got 2",
		"avg(loc > 1)":              "avg needs a number; only count takes a comparison",
		"avg(1)":                    "avg needs a metric inside",
		"sum(max(complexity))":      "max can't be inside sum",
		"loc + (loc > 1)":           `"+" needs numbers`,
		"-(loc > 1)":                `"-" needs a number`,
		"1 < loc < 3":               `"<" needs numbers`,
		"if(not loc, 1, 0)":         `"not" needs a comparison`,
		"if(loc and loc > 1, 1, 0)": `"and" needs comparisons`,
		"avg":                       "avg needs a value in parentheses, such as avg(complexity)",
		"loc(1)":                    `unexpected "(" at position 4`,
		"complexity":                "complexity is a number per function; use avg(complexity), max(complexity) or sum(complexity)",
		"commits + 1":               "commits is a number per file; use avg(commits), max(commits) or sum(commits)",
	} {
		_, err := Parse(source, Package)
		assert.EqualError(t, err, want, source)
	}
	_, err := Parse("commits + churn + hotspot", File)
	assert.NoError(t, err, "a file has these")
}

func TestParse_UnknownNames(t *testing.T) {
	_, err := Parse("covrage * 2", File)
	var unknown *UnknownNameError
	require.True(t, errors.As(err, &unknown))
	assert.EqualError(t, err, `unknown name "covrage"`)
	assert.Equal(t, "covrage", unknown.Name)
	assert.Contains(t, unknown.Known, "coverage")

	_, err = Parse("average(loc)", File)
	require.True(t, errors.As(err, &unknown))
	assert.Contains(t, unknown.Known, "avg")
}

func TestUses(t *testing.T) {
	f, err := Parse("sum(complexity) * (100 - coverage) + coverage", File)
	require.NoError(t, err)
	assert.Equal(t, []string{"complexity", "coverage"}, f.Names())
}
