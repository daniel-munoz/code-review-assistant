// Package tests is in a directory that Python's default excludes skip.
package tests

// Run has too many parameters.
func Run(a, b, c, d, e, f int) int {
	return a + b + c + d + e + f
}
