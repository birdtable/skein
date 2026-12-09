package roster

// The deny-glob rule (G-599): a plain Bash deny that puts a flag between
// wildcards is the runtime's glob over the whole command line, so it also
// refuses a commit whose message names the flag, and a commit chained to a
// command that takes a flag of the same letter. The check lives in
// internal/check/denyglob; this file forwards it, so config's warnings ask
// the one definition.

import "github.com/birdtable/skein/internal/domain/roster/internal/check/denyglob"

// A DenyGlob is one pattern of a plain deny list, at the file and line it is
// written on.
type DenyGlob = denyglob.Deny

// A DenyGlobFinding is a deny glob that reads the whole command line, with
// the [rules] table that holds its flag on the argv instead.
type DenyGlobFinding = denyglob.Finding

// DenyGlobText is what check says of such a glob.
const DenyGlobText = denyglob.Text

// CheckDenyGlobs is a finding for each deny in denies, in the order given,
// that is a Bash pattern with a flag between wildcards.
func CheckDenyGlobs(denies []DenyGlob) []DenyGlobFinding { return denyglob.Check(denies) }
