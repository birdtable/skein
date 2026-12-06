// Package buildname names a build of skein as skein always has: the version,
// and the short commit beside it. go-run's version package reads what the
// toolchain recorded, in the surface; this lays the Makefile's stamp over it
// and keeps skein's mark for a build no release tag reaches, v0.0.0 and its
// commit (#3448).
package buildname

import "strings"

// Build is a build of skein: its version, and its short commit.
type Build struct {
	Version string
	Commit  string
}

// untagged is the mark of a build no release tag reaches: below every release.
const untagged = "v0.0.0-"

// Recorded is what the toolchain recorded in a binary, as go-run's
// version.Read gives it: its version ("(devel)" where Go names none), its full
// commit and whether the tree differed from that commit.
type Recorded struct {
	Version  string
	Commit   string
	Modified bool
}

// From is the build b records, named under the stamp: the stamp where there
// is one; else a release tag Go recorded, kept; else untagged and its commit,
// with -dirty when the tree differed from it. It is never a bare `dev`, nor
// go-run's "(devel)".
func From(b Recorded, stamped, commit string) Build {
	if stamped != "" {
		return Build{Version: stamped, Commit: commit}
	}
	rev := b.Commit[:min(len(b.Commit), 7)]
	if commit == "" {
		commit = rev
	}
	switch {
	case tagged(b.Version):
		return Build{Version: b.Version, Commit: commit}
	case rev == "":
		return Build{Version: untagged + "dev", Commit: commit}
	case b.Modified:
		return Build{Version: untagged + rev + "-dirty", Commit: commit}
	}
	return Build{Version: untagged + rev, Commit: commit}
}

// tagged is whether v is a release, vX.Y.Z and nothing after it.
func tagged(v string) bool {
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if !strings.HasPrefix(v, "v") || len(parts) != 3 {
		return false
	}
	for _, p := range parts {
		if p == "" || strings.Trim(p, "0123456789") != "" {
			return false
		}
	}
	return true
}

// String is the version, and the commit beside it unless the version already
// names it: the line skein version and every other command open on.
func (b Build) String() string {
	if b.Commit == "" || strings.Contains(b.Version, b.Commit) {
		return b.Version
	}
	return b.Version + " (" + b.Commit + ")"
}
