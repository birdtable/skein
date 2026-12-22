// Package read reads the roster's files: what a key holds and the line it
// was written on, so a finding can name the line. File reads one TOML file
// into a spec.Doc, and is the one place a file is opened; kernel/tomllines
// parses its bytes. The readers beside it take a Doc's keys, or a file's
// bytes, into their own shapes.
package read
