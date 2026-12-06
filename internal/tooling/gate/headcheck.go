package main

import (
	"strconv"
	"strings"
)

// headTiers are the head check's tiers, in the order it runs them: the ones a
// branch push leaves out (#3836). Each leaves hc-<tier>.start and hc-<tier>.rc
// in the results folder, and hc-done.start notes the last one's end.
func headTiers() []string { return []string{"lint", "repo", "go", "race"} }

// A head is what the head check's line names: the seat that ran it, the pull
// request, the head's commit, main's, and the head's tree.
type head struct{ agent, pr, commit, main, tree string }

// headCheck prints the head check's line from what its tiers left in out, the
// load read before them (hc.load) among it, and writes it to head-check.line
// there, for the seat to copy into the run log. A skipped or refused check
// leaves no tier, and says so: skipped is exit 0, refused 1.
// Every tier green, the line names the tree, shaped as E2E's verdict line is,
// with each tier's seconds and the load key=value to the end, as runlog's
// Times reads them (LC-9): the hub freezes only a head with it.
// A red one names each red tier and its exit and no tree, so it can never be
// read as the proof, and the exit is 1.
func headCheck(out string, h head, o, e *lines) int {
	if why, ok := readIn(out, "head-check.skipped"); ok {
		o.f("head-check: skipped, %s", why)
		return 0
	}
	if r := resultOf(out, "head-check"); r.red {
		e.f("head-check: refused before a tier ran (exit %d): no line\n", r.exit)
		return 1
	}
	load, _ := readIn(out, "hc.load")
	load = strings.TrimSpace(load)
	var times, reds []string
	tiers := headTiers()
	for i, tier := range tiers {
		id := "hc-" + tier
		from, ok1 := unix(out, id)
		next := "hc-done"
		if i+1 < len(tiers) {
			next = "hc-" + tiers[i+1]
		}
		to, ok2 := unix(out, next)
		rc, ok3 := readIn(out, id+".rc")
		if !ok1 || !ok2 || !ok3 {
			e.f("gate head-check: the %s tier left no start, end or exit in %s\n", tier, out)
			return 1
		}
		times = append(times, tier+"="+strconv.FormatInt(to-from, 10))
		if rc = strings.TrimSpace(rc); rc != "0" {
			reds = append(reds, tier+" (exit "+rc+")")
		}
	}
	who := "HEAD-CHECK (" + h.agent + "): " + h.pr + " at " + h.commit + " on main " + h.main + " — "
	line := who + "tree " + h.tree + ": " + strings.Join(times, " ") + " load=" + load
	if len(reds) > 0 {
		line = who + "red: " + strings.Join(reds, ", ") + "; " + strings.Join(times, " ") + " load=" + load
	}
	if err := writeIn(out, "head-check.line", line+"\n"); err != nil {
		e.f("gate head-check: %v\n", err)
		return 1
	}
	o.f("%s\n", line)
	if len(reds) > 0 {
		return 1
	}
	return 0
}

// unix is the second gate start noted for id in out.
func unix(out, id string) (int64, bool) {
	s, ok := readIn(out, id+".start")
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return n, err == nil
}
