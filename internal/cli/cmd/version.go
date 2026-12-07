package cmd

// version, what this binary is, with the build read by go-run's version
// package.

import (
	"github.com/birdtable/go-run/version"

	"github.com/birdtable/skein/internal/kernel/buildname"
	"github.com/birdtable/skein/internal/kernel/names"
)

// Report is the --json form. A documented shape, so a scheduled run can record
// what it was without anyone parsing a table.
type Report struct {
	Schema  int    `json:"schema"`
	Version string `json:"version"`
	Commit  string `json:"commit"`
}

// Build is this binary: the Makefile's stamp over what Go recorded in it.
func Build(stamped, commit string) buildname.Build {
	r := version.Read()
	return buildname.From(buildname.Recorded{Version: r.Version, Commit: r.Commit, Modified: r.Modified}, stamped, commit)
}

// thisBuild is the running binary's build, set by SetBuild before any command
// runs: a watch records it, and doctor and status compare it with the watch's.
var thisBuild buildname.Build //nolint:gochecknoglobals // registry: SetBuild records the build before any command runs

// SetBuild records the running binary's build for the commands.
func SetBuild(stamped, commit string) { thisBuild = Build(stamped, commit) }

// Version prints the build. asJSON suppresses the heading, which is not JSON.
func Version(stamped, commit string, asJSON bool) int {
	b := Build(stamped, commit)
	if asJSON {
		return printJSON(Report{Schema: 1, Version: b.Version, Commit: b.Commit}, 0)
	}
	if line := b.String(); !Arrive(line) {
		con.Log("%s", con.Bold(names.Tool+"  "+line))
	}
	return 0
}
