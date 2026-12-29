package monorepo

import (
	"path"
	"slices"
	"strings"
)

// Excludes returns the exclude patterns for the project's directory, relative
// to it: the configured ones, which are relative to the root, the project's
// own, and the projects inside it.
func (p *Project) Excludes(configured []string) []string {
	return slices.Concat(Rebase(configured, p.Path), p.Config.ExcludePatterns, p.nestedPatterns())
}

// nestedPatterns excludes the projects inside this one.
func (p *Project) nestedPatterns() []string {
	patterns := make([]string, 0, len(p.Nested))
	for _, dir := range p.Nested {
		patterns = append(patterns, escapeGlob(dir)+"/**")
	}
	return patterns
}

func escapeGlob(dir string) string {
	return strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(dir)
}

// everything is the pattern for a directory that is excluded as a whole.
const everything = "**"

// Rebase turns exclude patterns relative to the root into patterns relative to
// dir that match the same files in it. It drops those that can't match there.
func Rebase(patterns []string, dir string) []string {
	if dir == "." {
		return patterns
	}
	segments := strings.Split(dir, "/")
	var rebased []string
	for _, pattern := range patterns {
		trimmed := strings.Trim(pattern, "/")
		if !strings.Contains(trimmed, "/") { // Matches a name at any depth
			if slices.ContainsFunc(segments, func(name string) bool { return matches(trimmed, name) }) {
				pattern = everything
			}
			rebased = append(rebased, pattern)
			continue
		}
		rebased = append(rebased, rebase(strings.Split(trimmed, "/"), segments)...)
	}
	slices.Sort(rebased)
	return slices.Compact(rebased)
}

// rebase takes the segments of dir off the front of an anchored pattern, in
// every way that they match.
func rebase(pattern, dir []string) []string {
	switch {
	case len(pattern) == 0:
		return []string{everything}
	case len(dir) == 0:
		if len(pattern) == 1 && pattern[0] != everything {
			// Without a slash it would match at any depth. "x/**" matches x too.
			return []string{pattern[0] + "/**"}
		}
		return []string{strings.Join(pattern, "/")}
	case pattern[0] == everything:
		return append(rebase(pattern[1:], dir), rebase(pattern, dir[1:])...)
	case matches(pattern[0], dir[0]):
		return rebase(pattern[1:], dir[1:])
	}
	return nil
}

func matches(pattern, name string) bool {
	ok, err := path.Match(pattern, name)
	return ok && err == nil
}
