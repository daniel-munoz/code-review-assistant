package jvm

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCategorizeImport(t *testing.T) {
	analyzer := NewDependencyAnalyzer("kotlin.", "java.", "javax.")
	declared := map[string]bool{
		"com.example.alpha": true,
		"com.example.beta":  true,
	}

	cases := []struct {
		imp  string
		want string
	}{
		{"com.example.alpha.Alpha", "internal"},
		{"com.example.alpha.*", "internal"},
		{"com.example.alpha", "internal"}, // package-level facade import
		{"kotlin.math.abs", "stdlib"},
		{"java.util.UUID", "stdlib"},
		{"javax.inject.Inject", "stdlib"},
		{"kotlinx.coroutines.flow.Flow", "external"},
		{"com.thirdparty.http.Client", "external"},
		{"com.example.alpha.Alpha.Companion", "internal"}, // nested member resolves via longest declared prefix
		{"com.example.alphax.Thing", "external"},          // prefix similarity is not a match
	}

	for _, tc := range cases {
		assert.Equal(t, tc.want, analyzer.categorizeImport(tc.imp, declared), tc.imp)
	}
}
