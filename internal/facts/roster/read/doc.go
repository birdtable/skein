// Package read reads the roster's files: what a key holds and the line it
// was written on, so a finding can name the line. File reads one TOML file
// into a spec.Doc, and is the one place a file is opened and parsed; the
// readers beside it take a Doc's keys, or a file's bytes, into their own
// shapes. It is the TOML home: go-toml is imported here and in
// facts/roster/edit, and nowhere else but the baseline's legacy lines
// (internal/tooling/repo, TestTomlImports).
package read
