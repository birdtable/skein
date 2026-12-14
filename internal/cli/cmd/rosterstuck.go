package cmd

import (
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/watch"
)

// rosterStuckRounds is how many rounds in a row a roster clone stays behind
// for one cause before the roster's top agents are told: a lock another
// git holds for a moment, or a push between the read and the merge, has
// cleared by then.
const rosterStuckRounds = 3

// stuckRoster counts a watch's rounds whose step left its roster clone
// behind for one cause: the cause, its first round and how many rounds.
type stuckRoster struct {
	why    string
	since  time.Time
	rounds int
}

// note counts the round's step s at now, and is the finding that tells f's
// top agents once the clone has stayed behind for one cause
// rosterStuckRounds rounds: one episode a cause, dated from its first
// round, so each cause is told once (watch.Finding.Key) and a new one
// again. A step that moved the clone, or had nothing to move, ends the
// count; a reading that failed tried nothing and leaves it as it was.
func (k *stuckRoster) note(s rosterStep, f *formation.Formation, now time.Time) []watch.Finding {
	switch {
	case s.Why == "" && s.Unread != "":
		return nil
	case s.Why == "":
		*k = stuckRoster{}
		return nil
	case s.Why != k.why:
		*k = stuckRoster{why: s.Why, since: now}
	}
	k.rounds++
	tops := topAgents(f)
	if k.rounds < rosterStuckRounds || len(tops) == 0 {
		return nil
	}
	return []watch.Finding{watch.RosterFinding(tops, k.since, stuckDetail(s))}
}

// topAgents are f's agents with no reports_to, in the roster's order.
func topAgents(f *formation.Formation) []string {
	var out []string
	for _, a := range f.Agents {
		if a.Parent() == formation.Operator {
			out = append(out, a.Name)
		}
	}
	return out
}

// stuckDetail is s as its note says it: the clone, the cause, the paths in
// the way and the line that applies the commits once they are out of it.
func stuckDetail(s rosterStep) string {
	fix := "; once that is cleared,"
	if len(s.InWay) > 0 {
		fix = "; in the way: " + strings.Join(s.InWay, ", ") + ": move or remove them, then"
	}
	return fmt.Sprintf("%s stays behind origin/%s: %s%s git -C %s merge --ff-only origin/%s applies them", s.Clone, s.Default, s.Why, fix, s.Clone, s.Default)
}

// untrackedInTheWay are the untracked files a failed merge names as ones
// it would overwrite: git lists each, indented, under the line that says
// so.
func untrackedInTheWay(failure string) []string {
	var out []string
	listing := false
	for line := range strings.SplitSeq(failure, "\n") {
		switch {
		case strings.Contains(line, "untracked working tree files would be overwritten"):
			listing = true
		case listing && strings.TrimSpace(line) != "" && (strings.HasPrefix(line, "\t") || strings.HasPrefix(line, " ")):
			out = append(out, strings.TrimSpace(line))
		default:
			listing = false
		}
	}
	return out
}
