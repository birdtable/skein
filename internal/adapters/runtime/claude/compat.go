package claude

import "slices"

// Tested are the Claude Code versions whose `claude agents --json` shape
// skein has read, keys and types, and holds in testdata/compat. A version
// outside it is read the same way, tolerantly, and doctor says it is
// untested, since the list's shape may change between versions.
// 2.1.306's list was read live on 2026-10-21: the keys and types of
// 2.1.304, statuses busy, idle and waiting. 2.1.305, between the two, is
// taken as theirs without a list of its own read. 2.1.312's was read live
// on 2026-10-29, keys and types only, six interactive sessions:
// sessionId, pid, cwd, name, kind, status and startedAt, as 2.1.304's,
// statuses busy and idle; none was waiting or in the background, so
// waitingFor, id and state, which only those carry, were not seen. The
// versions between 2.1.306 and 2.1.312 are not taken as read.
var Tested = []string{"2.1.304", "2.1.305", "2.1.306", "2.1.312"}

// IsTested is whether v is one of Tested.
func IsTested(v string) bool { return slices.Contains(Tested, v) }
