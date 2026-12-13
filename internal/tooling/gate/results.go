package main

import (
	"cmp"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/tooling/gate/gatefile"
)

// excused is the words hatch budget is handed for an overrun the load forgives:
// the time is not measured, and the member is judged by its command alone.
const excused = "not measured: load"

// readIn is the file name in the results folder out, and whether it was there.
func readIn(out, name string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(out, name)) //nolint:gosec // a file of the gate's own results folder
	return string(b), err == nil
}

// writeIn writes text to the file name in the results folder out.
func writeIn(out, name, text string) error {
	return os.WriteFile(filepath.Join(out, name), []byte(text), 0o600) //nolint:gosec // a file of the gate's own results folder, which the Taskfile names
}

// A result is what one member left in <out>.
type result struct {
	ran, red, over, unmeasured bool
	exit                       int
	skipped, budget            string
}

func resultOf(out, id string) result {
	var r result
	if s, ok := readIn(out, id+".skipped"); ok {
		r.skipped = strings.TrimSpace(s)
		return r
	}
	rc, ok := readIn(out, id+".rc")
	if !ok {
		return r
	}
	r.ran = true
	var err error
	if r.exit, err = strconv.Atoi(strings.TrimSpace(rc)); err != nil {
		r.exit = -1
	}
	r.red = r.exit != 0
	if b, ok := readIn(out, id+".budget"); ok {
		ls := strings.Split(strings.TrimSpace(b), "\n")
		last := ls[len(ls)-1]
		r.budget = strings.Join(ls[:len(ls)-1], "; ")
		r.over = strings.HasPrefix(last, "exit ") && last != "exit 0"
		r.unmeasured = strings.Contains(r.budget, excused)
	}
	return r
}

// start notes in out the second member id's command starts: a member's time
// is its own, never the time it waited on what it needs (the web install).
func start(out, id string, e *lines) int {
	if err := os.MkdirAll(out, 0o750); err != nil {
		e.f("gate start: %v\n", err)
		return 1
	}
	if err := writeIn(out, id+".start", strconv.FormatInt(time.Now().Unix(), 10)+"\n"); err != nil {
		e.f("gate start: %v\n", err)
		return 1
	}
	return 0
}

// started prints the second start noted for id.
func started(out, id string, o, e *lines) int {
	s, ok := readIn(out, id+".start")
	if !ok {
		e.f("gate started: %s noted no start\n", id)
		return 1
	}
	o.f("%s", s)
	return 0
}

// sinceOf prints the second member id's budget counts from: its start, or, where
// the member wrote the seconds its own tests took to <id>.measured (new-tests,
// which leaves out the package builds and TestMain's warm-up), that many
// seconds before now, so hatch budget judges those seconds alone.
func sinceOf(out, id string, o, e *lines) int {
	s, ok := readIn(out, id+".start")
	if !ok {
		e.f("gate since: %s noted no start\n", id)
		return 1
	}
	if m, ok := readIn(out, id+".measured"); ok {
		if secs, err := strconv.ParseFloat(strings.TrimSpace(m), 64); err == nil && secs >= 0 {
			o.f("%d\n", time.Now().Unix()-int64(math.Round(secs)))
			return 0
		}
	}
	o.f("%s", s)
	return 0
}

// reset empties out for a run.
func reset(out string, e *lines) int {
	if err := os.RemoveAll(out); err != nil {
		e.f("gate reset: %v\n", err)
		return 1
	}
	if err := os.MkdirAll(out, 0o750); err != nil {
		e.f("gate reset: %v\n", err)
		return 1
	}
	return 0
}

// A push is what a member is skipped for: its kind, full, branch or proven,
// and whether the change reaches no page.
type push struct {
	kind   string
	nopage bool
}

// skip is 0 when member id does not run on goos, on a branch push for a
// member marked full, or on any full push of a tree E2E proved (push is
// "proven": skein proven named it, #195), having said why in out and on o,
// and 1 when it runs: go-task's status, which skips a task whose status
// commands all exit 0.
//
// at.nopage skips a member that reads the page, when the change reaches none.
func skip(c cfg, id, goos string, at push, o, e *lines) int {
	ms, err := gatefile.Members(c.members)
	if err != nil {
		e.f("gate skip: %v\n", err)
		return 1
	}
	i := slices.IndexFunc(ms, func(m gatefile.Member) bool { return m.ID == id })
	if i < 0 {
		e.f("gate skip: %s is not a member of %s\n", id, c.members)
		return 1
	}
	var why string
	switch m := ms[i]; {
	case at.kind == "proven":
		why = "E2E proved this tree (skein proven); the push's check is skipped"
	case !slices.Contains(m.OS, goos):
		why = "it does not run on " + goos + " (it runs on " + strings.Join(m.OS, ", ") + ")"
	case m.Full && at.kind == "branch":
		why = "a branch push; the push to main runs it"
	case m.GoProof && at.kind == "goproven":
		why = "the Linux box proved this tree's Go tiers (go, race, accept, lint, fuzz)"
	case m.Page && at.nopage:
		why = "the change reaches no page (SKEIN_VERIFY=all runs it)"
	default:
		return 1
	}
	if err := writeIn(c.out, id+".skipped", why+"\n"); err != nil {
		e.f("gate skip: %v\n", err)
	}
	o.f("SKIPPED %s: %s\n", id, why)
	return 0
}

// verdict is what a member's result says in the summary, and whether it is red.
func verdict(r result) (string, bool) {
	var said string
	red := false
	switch {
	case r.skipped != "":
		said = "skipped"
	case !r.ran:
		said, red = "red: it left no result", true
	case r.red:
		said, red = "red: exit "+strconv.Itoa(r.exit), true
	case r.over:
		said, red = "red: over its limit", true
	case r.unmeasured:
		said = "ok, " + excused
	default:
		said = "ok"
	}
	if r.budget != "" {
		said += " (" + r.budget + ")"
	}
	return said, red
}

// summary prints each member of tier, the red ones again cheapest first, then
// the skipped ones with their reasons, and is 1 when one is red. A member that
// left no result is red: it did not run, and a tier does not pass on a member
// it never heard from.
func summary(c cfg, tier string, o, e *lines) int {
	all, err := gatefile.Members(c.members)
	if err != nil {
		e.f("gate summary: %v\n", err)
		return 1
	}
	ms := gatefile.In(all, tier)
	type line struct {
		m    gatefile.Member
		said string
	}
	var red, skipped []line
	o.f("\n%s:\n", tier)
	for _, m := range ms {
		r := resultOf(c.out, m.ID)
		said, isRed := verdict(r)
		switch {
		case r.skipped != "":
			skipped = append(skipped, line{m, r.skipped})
		case isRed:
			red = append(red, line{m, said})
		}
		o.f("  %-18s %s\n", m.ID, said)
	}
	slices.SortStableFunc(red, func(a, b line) int { return cmp.Or(cmp.Compare(a.m.Cost, b.m.Cost), cmp.Compare(a.m.ID, b.m.ID)) })
	if len(red) > 0 {
		o.f("red, cheapest first:\n")
		for _, l := range red {
			o.f("  %s (cost %d): %s\n", l.m.ID, l.m.Cost, l.said)
			if f := firstFailing(c.out, l.m.ID); f != "" {
				o.f("    %s\n", f)
			}
			o.f("    task run IDS=%s judges it\n", l.m.ID)
		}
	}
	if len(skipped) > 0 {
		o.f("skipped:\n")
		for _, l := range skipped {
			o.f("  %s: %s\n", l.m.ID, l.said)
		}
	}
	named := ""
	if len(red) > 0 {
		ids := make([]string, len(red))
		for i, l := range red {
			ids[i] = l.m.ID
		}
		named = "; red: " + strings.Join(ids, ", ")
	}
	o.f("%s: %d members, %d red, %d skipped%s\n", tier, len(ms), len(red), len(skipped), named)
	if len(red) > 0 {
		return 1
	}
	return 0
}

// failing is what a member's output says of what failed: go test's FAIL,
// a linter's or compiler's error, a refusal, a check's red.
var failing = regexp.MustCompile(`(?i)(^|[^a-z])(fail|failed|error|refused|red|would change|still hold)([^a-z]|$)`)

// maxFailing is the longest first failing line the summary prints.
const maxFailing = 160

// firstFailing is the first line of member id's output that says what failed,
// else the first line it printed, cut to maxFailing; "" where it printed none
// or left no log. A line is what a person finds the member by, not a verdict:
// the member's exit code is.
func firstFailing(out, id string) string {
	text, ok := readIn(out, id+".log")
	if !ok {
		return ""
	}
	first := ""
	for l := range strings.SplitSeq(text, "\n") {
		l = strings.TrimSpace(l)
		switch {
		case l == "":
		case failing.MatchString(l):
			return "first failing line: " + cut(l)
		case first == "":
			first = l
		}
	}
	if first == "" {
		return ""
	}
	return "first line: " + cut(first)
}

// cut is l, shortened to maxFailing runes with an ellipsis.
func cut(l string) string {
	if r := []rune(l); len(r) > maxFailing {
		return string(r[:maxFailing]) + "…"
	}
	return l
}

// overrun says, where a tier's members took longer than its row in budgets allows, how long
// they took and which ran longest. It is the wall time from the first member's start to the
// last one's end, printed whatever the load, since a member's own overrun is forgiven under it.
// It colours nothing: the members' results alone decide the tier.
func overrun(c cfg, tier, budgets string, o, e *lines) {
	rows, err := gatefile.Budgets(budgets)
	if err != nil {
		e.f("gate summary: %v\n", err)
		return
	}
	all, err := gatefile.Members(c.members)
	if err != nil {
		e.f("gate summary: %v\n", err)
		return
	}
	var first, last, longest int64
	name := ""
	for _, m := range gatefile.In(all, tier) {
		s, ok := readIn(c.out, m.ID+".start")
		start, perr := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		info, serr := os.Stat(filepath.Join(c.out, m.ID+".rc"))
		if !ok || perr != nil || serr != nil {
			continue
		}
		end := info.ModTime().Unix()
		if first == 0 || start < first {
			first = start
		}
		last = max(last, end)
		if name == "" || end-start > longest {
			name, longest = m.ID, end-start
		}
	}
	limit := rows["tier-"+tier].Limit
	if wall := last - first; limit > 0 && float64(wall) > limit {
		o.f("\n*** OVER BUDGET: %s took %d s, its budget is %g s (tier-%s in gate/budgets.yaml); the longest was %s, %d s ***\n",
			tier, wall, limit, tier, name, longest)
	}
}

// judge prints the result of each member ids names and is 1 when one is red,
// as summary is for a tier: a run of members by themselves (task run, for the
// release workflow and goreleaser's before hook), where no tier sums them up.
// tell is a member task's last line: a red member says so, with its exit,
// and names task run as its judge. The member's own task still ends 0, so
// its tier runs every member and the summary lists the red ones, but a
// person who ran the member by itself sees red, not a silent 0.
func tell(c cfg, id string, e *lines) int {
	if said, red := verdict(resultOf(c.out, id)); red {
		e.f("%s is %s; this task ends 0 so a tier runs on, and task run IDS=%s judges it\n", id, said, id)
	}
	return 0
}

func judge(c cfg, ids []string, o, e *lines) int {
	ms, err := gatefile.Members(c.members)
	if err != nil {
		e.f("gate judge: %v\n", err)
		return 1
	}
	red := 0
	for _, id := range ids {
		if !slices.ContainsFunc(ms, func(m gatefile.Member) bool { return m.ID == id }) {
			e.f("gate judge: %s is not a member of %s\n", id, c.members)
			red = 1
			continue
		}
		said, isRed := verdict(resultOf(c.out, id))
		o.f("  %-18s %s\n", id, said)
		if isRed {
			red = 1
		}
	}
	return red
}
