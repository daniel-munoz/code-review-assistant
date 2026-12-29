package maintainability

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIndex(t *testing.T) {
	tests := []struct {
		name                       string
		volume                     float64
		complexity, lines, comment int
		want                       float64
	}{
		// 171 - 5.2*ln(1000) - 0.23*10 - 16.2*ln(50) = 171 - 35.92 - 2.3 - 63.37 = 69.4
		{"no comments", 1000, 10, 50, 0, 69.4},
		// The same + 50*sin(sqrt(2.4*0.1)) = 69.40 + 23.53 = 92.9
		{"10% comments", 1000, 10, 50, 5, 92.9},
		// 171 - 5.2*ln(5000) - 0.23*30 - 16.2*ln(200) = 171 - 44.29 - 6.9 - 85.83 = 34.0
		{"long and complex", 5000, 30, 200, 0, 34.0},
		{"at most 100", 10, 1, 3, 0, 100},
		{"at least 0", 1e6, 400, 5000, 0, 0},
		{"nothing measured", 0, 0, 0, 0, 100},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.InDelta(t, tt.want, Index(tt.volume, tt.complexity, tt.lines, tt.comment), 1e-9)
		})
	}
}

func TestIndex_MoreCommentsNeverLowerIt(t *testing.T) {
	previous := 0.0
	for comments := range 201 {
		score := Index(5000, 30, 200, comments)
		assert.GreaterOrEqual(t, score, previous, "%d comment lines", comments)
		previous = score
	}
}

func TestCategoryOf(t *testing.T) {
	for score, want := range map[float64]Category{
		0: Low, 64.9: Low, 65: Medium, 85: Medium, 85.1: High, 100: High,
	} {
		assert.Equal(t, want, CategoryOf(score), "%v", score)
	}
}

func TestAverage(t *testing.T) {
	assert.InDelta(t, 66.7, Average([]float64{100, 100, 0}), 1e-9)
	assert.Zero(t, Average(nil))
}

func TestCounter(t *testing.T) {
	c := NewCounter()
	for _, text := range []string{"=", "+", "+"} {
		c.Operator(text)
	}
	for _, text := range []string{"x", "a", "b", "1", "x"} {
		c.Operand(text)
	}
	// 8 tokens, of which 6 differ: 8 * log2(6)
	assert.InDelta(t, 20.7, c.Volume(), 1e-9)

	// The same text as operator and operand counts as two.
	c = NewCounter()
	c.Operator("type")
	c.Operand("type")
	assert.InDelta(t, 2, c.Volume(), 1e-9)
	assert.Zero(t, NewCounter().Volume())
}

func TestCounter_Lines(t *testing.T) {
	c := NewCounter()
	c.Comment(3, 5)
	c.Comment(5, 5) // Two on a line count once
	assert.Equal(t, 3, c.CommentLines())
	c.Documentation(8, 9)
	assert.Equal(t, 2, c.DocumentationLines())
}
