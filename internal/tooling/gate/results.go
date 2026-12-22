package main

import (
	"cmp"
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

// unjudged is what the summary says of an overrun where the system keeps no load
// average, which noLoad finds in hatch budget's words: no load can excuse it.
const (
	unjudged = "over budget, load unknown on this system, not judged"
	noLoad   = "load unknown: load: no load average: unsupported operation"
)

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
	ran, red, over, unmeasured, noLoad bool
	exit                               int
	skipped, budget                    string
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
		if r.over && strings.Contains(r.budget, "is over its budget") && strings.Contains(r.budget, noLoad) {
			r.over, r.noLoad = false, true
		}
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

// A push is what a member is skipped for: its kind, full, branch, hookPush
// (a branch push the hook runs), proven or goproven.
type push struct {
	kind string
}

// hookPush is the kind of a branch push the hook runs, where this machine's
// push gate applies; a branch run by hand is "branch".
const hookPush = "push"

// skipFailed is skip's exit where it could not say: go-task runs a member
// whose status fails, so on a hook's branch push the status then asks left.
const skipFailed = 2

// testMembers are the branch members that run tests, named here for the push
// whose members file can't say which members compile.
var testMembers = []string{"new-tests", "repo-checks"}

// left is 0, the member left out, when a failed gate skip on a hook's branch
// push is for a member marked compiles; where the members file can't be read
// it is for the members that run tests alone, so the scans and the names
// check still run. Else 1, and the member runs.
func left(c cfg, id, kind string, o, e *lines) int {
	if kind != hookPush {
		return 1
	}
	why := hostedCI + ": gate skip failed"
	ms, err := gatefile.Members(c.members)
	leave := slices.Contains(testMembers, id)
	if err == nil {
		leave = slices.ContainsFunc(ms, func(m gatefile.Member) bool { return m.ID == id && m.Compiles })
	}
	if !leave {
		return 1
	}
	if err := writeIn(c.out, id+".skipped", why+"\n"); err != nil {
		e.f("gate left: %v\n", err)
	}
	o.f("SKIPPED %s: %s\n", id, why)
	return 0
}

// skip is 0 when member id does not run on goos, on a branch push for a
// member marked full, on a branch push the hook runs for a member this
// machine's light push leaves to the hosted run (weight.go), or on any full
// push of a tree E2E proved (push is "proven": skein proven named it, #195),
// having said why in out and on o, and 1 when it runs: go-task's status,
// which skips a task whose status commands all exit 0.
func skip(c cfg, id, goos string, at push, o, e *lines) int {
	ms, err := gatefile.Members(c.members)
	if err != nil {
		e.f("gate skip: %v\n", err)
		return skipFailed
	}
	i := slices.IndexFunc(ms, func(m gatefile.Member) bool { return m.ID == id })
	if i < 0 {
		e.f("gate skip: %s is not a member of %s\n", id, c.members)
		return skipFailed
	}
	var why string
	switch m := ms[i]; {
	case at.kind == "proven":
		why = "E2E proved this tree (skein proven); the push's check is skipped"
	case !slices.Contains(m.OS, goos) && !m.Required:
		why = "it does not run on " + goos + " (it runs on " + strings.Join(m.OS, ", ") + ")"
	case m.Full && (at.kind == "branch" || at.kind == hookPush):
		why = "a branch push; the push to main runs it"
	case at.kind == hookPush && m.Compiles:
		w := hereWeight(ms)
		switch {
		case w.unread != "":
			why = hostedCI + ": the push gate is unread (" + w.unread + ")"
		case w.light(id):
			why = hostedCI + ": this machine's push is light (" + w.from + ")"
		default:
			return 1
		}
	case m.GoProof && at.kind == "goproven":
		why = "the Linux box proved this tree's Go tiers (go, race, accept, lint, fuzz)"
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
	case r.noLoad:
		said = "ok, " + unjudged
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
	var hosted []string
	why := ""
	for _, l := range skipped {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(l.said), hostedCI+": "); ok {
			hosted, why = append(hosted, l.m.ID), rest
		}
	}
	if len(hosted) > 0 {
		o.f("%s: %s; %s\n", hostedCI, strings.Join(hosted, ", "), why)
	}
	if said, ok := readIn(c.out, newTestsLeft); ok {
		o.f("%s", said)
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
