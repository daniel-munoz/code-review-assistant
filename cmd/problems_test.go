package cmd

import (
	"errors"
	"testing"

	"github.com/daniel-munoz/code-review-assistant/internal/problem"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The texts come from cobra and pflag, so an update of those can break this.
func TestExplainUsage(t *testing.T) {
	for _, tt := range []struct {
		args       []string
		validators []cobra.PositionalArgs
		want       string
	}{
		{args: []string{"--=x"}, want: "--=x is not a flag"},
		{args: []string{"--count"}, want: "--count needs a value"},
		{args: []string{"--count=1.5"}, want: `invalid --count value "1.5"`},
		{args: []string{"-c", `a"b`}, want: `invalid --count value "a\"b"`},
		{args: []string{"--conut=1"}, want: "unknown flag --conut (did you mean --count?)"},
		{args: []string{"--secrt"}, want: "unknown flag --secrt"},
		{validators: []cobra.PositionalArgs{cobra.MinimumNArgs(1)}, want: "sub takes at least 1 argument, got 0"},
		{validators: []cobra.PositionalArgs{cobra.RangeArgs(1, 2)}, want: "sub takes between 1 and 2 arguments, got 0"},
		{args: []string{"a", "b"}, validators: []cobra.PositionalArgs{cobra.ExactArgs(3)}, want: "sub takes 3 arguments, got 2"},
		{args: []string{"a"}, validators: []cobra.PositionalArgs{cobra.NoArgs}, want: "sub takes no arguments"},
	} {
		sub := &cobra.Command{Use: "sub", Run: func(*cobra.Command, []string) {}}
		sub.Flags().IntP("count", "c", 0, "")
		sub.Flags().Bool("secret", false, "")
		require.NoError(t, sub.Flags().MarkHidden("secret"))
		for _, validator := range tt.validators {
			sub.Args = validator
		}
		root := &cobra.Command{Use: "cra", SilenceErrors: true, SilenceUsage: true}
		root.AddCommand(sub)
		root.SetArgs(append([]string{"sub"}, tt.args...))

		ran, err := root.ExecuteC()
		require.Error(t, err, tt.args)
		err = explainUsage(ran, err)
		assert.EqualError(t, err, tt.want)
		var found *problem.Error
		require.ErrorAs(t, err, &found)
		assert.NotEmpty(t, found.Fix)
	}
	boom := errors.New("boom")
	assert.Equal(t, boom, explainUsage(rootCmd, boom))
	assert.NoError(t, explainUsage(rootCmd, nil))
}
