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
// versions between 2.1.306 and 2.1.312 are not taken as read. 2.1.340's
// was read live on 2026-12-09, keys and types only, forty interactive
// sessions: 2.1.312's keys, and waitingFor on the one waiting, "dialog
// open". 2.1.355's was read live on 2026-12-22 on Windows, keys and types
// only, 21 interactive sessions: 2.1.312's keys, statuses busy and idle;
// none was waiting, so waitingFor was not seen. The versions between
// 2.1.340 and 2.1.355 are not taken as read. 2.1.358's was read live on
// 2026-12-31, keys and types only, ten interactive sessions and one in the
// background: the interactive ones have 2.1.355's keys, statuses busy and
// idle; the background one has id and state and neither pid nor status.
// 2.1.356 and 2.1.357 are not taken as read. 2.1.358 is the version the
// release is proven on, the newest here, which status names to a machine
// that runs another (docs/releasing.md).
var Tested = []string{"2.1.304", "2.1.305", "2.1.306", "2.1.312", "2.1.340", "2.1.355", "2.1.358"} //nolint:gochecknoglobals // the versions read, which testdata/compat holds

// IsTested is whether v is one of Tested.
func IsTested(v string) bool { return slices.Contains(Tested, v) }
