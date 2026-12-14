package main

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/tooling/gate/gatefile"
	"github.com/birdtable/skein/internal/tooling/r7names"
)

// readFile is the file at p, a path the Taskfile hands the helper: a budgets
// file or a change file, all the clone's own.
func readFile(p string) ([]byte, error) {
	return os.ReadFile(p) //nolint:gosec // a path of the clone's, from the Taskfile
}

// budgetRise is 1 when a limit in head is above base's for the same unit and
// the change files under changes hold no line "budget <id>: <reason>" for it
// a squash with a blank body drops a commit trailer, so the reason is
// a line of the change file, which lands with the code.
func budgetRise(base, head, changes string, o, e *lines) int {
	read := func(p string) (map[string]gatefile.Budget, bool) {
		b, err := readFile(p)
		if err == nil {
			var m map[string]gatefile.Budget
			if m, err = gatefile.ParseBudgets(string(b)); err == nil {
				return m, true
			}
		}
		e.f("gate budget-rise: %s: %v\n", p, err)
		return nil, false
	}
	was, ok1 := read(base)
	now, ok2 := read(head)
	if !ok1 || !ok2 {
		return 1
	}
	text := changeText(changes)
	red := 0
	for _, id := range slices.Sorted(maps.Keys(now)) {
		b, before := now[id], was[id]
		if before.ID == "" || b.Limit <= before.Limit {
			continue
		}
		if regexp.MustCompile(`(?m)\bbudget ` + regexp.QuoteMeta(id) + `: \S`).MatchString(text) {
			o.f("budget %s rose from %gs to %gs, and a change file says why\n", id, before.Limit, b.Limit)
			continue
		}
		o.f("budget %s rose from %gs to %gs, and no change file holds a line \"budget %s: <reason>\"\n", id, before.Limit, b.Limit, id)
		red = 1
	}
	return red
}

// changeText is every change file's text under dir, joined. An unreadable
// file holds no reason, so it adds nothing.
func changeText(dir string) string {
	var b strings.Builder
	walked := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error { //nolint:gosec // the change files' folder, which the Taskfile names
		if err == nil && !d.IsDir() {
			if t, err := readFile(p); err == nil {
				b.Write(t)
				b.WriteByte('\n')
			}
		}
		return nil
	})
	if walked != nil {
		return ""
	}
	return b.String()
}

// parityTable is where the acceptance suite's command parity goldens live.
const parityTable = "internal/tooling/acceptance/testdata/command_parity/table/"

// ticketID is a ticket the change text may name: an issue, a register row.
func ticketID() *regexp.Regexp { return regexp.MustCompile(`#\d+|\b[BGAX]-\d+\b`) }

// goldenTicket is 1 when paths change a command parity golden and the change
// text names no ticket. It takes the paths and the text as given, and
// asks neither gh nor git.
func goldenTicket(changes string, paths []string, o *lines) int {
	var goldens []string
	for _, p := range paths {
		if strings.HasPrefix(filepath.ToSlash(p), parityTable) {
			goldens = append(goldens, p)
		}
	}
	if len(goldens) == 0 || ticketID().MatchString(changeText(changes)) {
		return 0
	}
	o.f("a command parity golden changed (%s), and no change file names its ticket (#<issue> or a register id)\n", strings.Join(goldens, ", "))
	return 1
}

// r7list writes R7's list of hashed names, with roster's names when it names a
// skein.toml, to skein's state folder, outside every clone, since hatch names
// refuses a list inside the tree it scans, and prints the file's path.
func r7list(roster string, o, e *lines) int {
	state, err := stateFolder()
	if err == nil {
		dir := filepath.Join(state, "gate")
		if err = os.MkdirAll(dir, 0o700); err == nil {
			p := filepath.Join(dir, "r7.list")
			if err = r7names.Write(p, roster, r7names.OwnModule("go.mod")); err == nil {
				o.f("%s\n", p)
				return 0
			}
		}
	}
	e.f("gate r7list: %v\n", err)
	return 1
}
