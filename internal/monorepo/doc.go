// Package monorepo finds the projects of a repository that holds several.
//
// A project is a directory with a manifest file, such as go.mod or
// package.json, or an entry of "projects" in the config file. A file belongs to
// the closest project above it.
package monorepo
