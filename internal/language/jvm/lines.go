package jvm

import "bytes"

// CountLines counts total, code, comment, and blank lines in Java or Kotlin
// source. Handles // line comments and /* */ block comments (including Javadoc
// and KDoc).
func CountLines(content []byte) (total, code, comment, blank int) {
	lines := bytes.Split(content, []byte("\n"))
	total = len(lines)

	inBlockComment := false

	for _, line := range lines {
		trimmed := bytes.TrimSpace(line)

		if inBlockComment {
			comment++
			if bytes.Contains(trimmed, []byte("*/")) {
				inBlockComment = false
			}
			continue
		}

		switch {
		case len(trimmed) == 0:
			blank++
		case bytes.HasPrefix(trimmed, []byte("//")):
			comment++
		case bytes.HasPrefix(trimmed, []byte("/*")):
			comment++
			if !bytes.Contains(bytes.TrimPrefix(trimmed, []byte("/*")), []byte("*/")) {
				inBlockComment = true
			}
		default:
			code++
		}
	}

	return
}
