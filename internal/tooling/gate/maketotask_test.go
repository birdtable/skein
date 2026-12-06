package main

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/gate/gatefile"
)

// tableRow is a row of docs/make-to-task.md: the make target, the gate line
// that replaces it ("" when the row is dropped), and its note.
type tableRow struct{ target, line, note string }

var tableLine = regexp.MustCompile("^\\| `make ([a-z][a-z0-9-]*)` \\| (`([^`]+)`|\\*dropped\\*) \\|(.*)\\|$")

// tableRows reads the table's rows; a line in the table that is not a row is
// a fault, so a row written wrong is never skipped.
func tableRows(text string) ([]tableRow, []string) {
	var rows []tableRow
	var faults []string
	in := false
	for l := range strings.SplitSeq(text, "\n") {
		switch {
		case strings.HasPrefix(l, "| make target |"), strings.HasPrefix(l, "| --- |"):
			in = true
		case in && strings.HasPrefix(l, "|"):
			m := tableLine.FindStringSubmatch(l)
			if m == nil {
				faults = append(faults, "not a row: "+l)
				continue
			}
			rows = append(rows, tableRow{target: m[1], line: m[3], note: strings.TrimSpace(m[4])})
		case in:
			in = false
		}
	}
	return rows, faults
}

// tableFaults is each row whose gate line names a member or a task that is
// not there, or a member by its own task, which never fails.
func tableFaults(rows []tableRow, members, tasks []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.target] {
			out = append(out, "make "+r.target+" has two rows")
		}
		seen[r.target] = true
		switch ids, ok := strings.CutPrefix(r.line, "task run IDS="); {
		case r.line == "":
			if r.note == "" {
				out = append(out, "make "+r.target+" is dropped with no note of what holds its fact")
			}
		case ok:
			for id := range strings.FieldsSeq(strings.Trim(ids, `"`)) {
				if !slices.Contains(members, id) {
					out = append(out, "make "+r.target+": "+id+" is not a member")
				}
			}
		default:
			name, rest, _ := strings.Cut(strings.TrimPrefix(r.line, "task "), " ")
			switch {
			case !strings.HasPrefix(r.line, "task ") || rest != "":
				out = append(out, "make "+r.target+": "+r.line+" is not a task by its name")
			case slices.Contains(members, name):
				out = append(out, "make "+r.target+": task "+name+" is a member's own task, which never fails: task run IDS="+name)
			case !slices.Contains(tasks, name) && !strings.HasPrefix(r.note, "a task the issue that names it adds"):
				out = append(out, "make "+r.target+": task "+name+" is not a task")
			}
		}
	}
	return out
}

// #3459: docs/make-to-task.md maps each make target the plan tickets' gate
// lines named to what runs its check now, and the pass over the tickets read
// it. Each line names a member that is in gate/members.yaml, by task run,
// which judges it, or a tier or a person's task that the Taskfile has; a
// member's own task never fails, so a line never names one. A dropped row
// says what holds its fact.
//
// What it costs when this fails: a ticket's gate line names a task that is
// gone, or one that passes whatever its member found.
func TestTheMakeToTaskTableNamesOnlyTasksThatExist(t *testing.T) {
	t.Parallel()
	ms, err := gatefile.Members(filepath.Join(root(t), "gate", "members.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var members []string
	for _, m := range ms {
		members = append(members, m.ID)
	}
	names := tasks(t)
	rows, faults := tableRows(read(t, "docs/make-to-task.md"))
	for _, f := range append(faults, tableFaults(rows, members, names)...) {
		t.Error(f)
	}
	for _, want := range []string{"check", "accept", "page-tests", "test", "goldens-check", "layers", "docs-tests", "e2e-chromium", "fuzz-smoke", "schema"} {
		if !slices.ContainsFunc(rows, func(r tableRow) bool { return r.target == want }) {
			t.Errorf("the table has no row for make %s, which the tickets' gate lines name most", want)
		}
	}
	// Planted: each kind of wrong row is refused.
	for line, want := range map[string]string{
		"| `make accept` | `task accept` | |":                                  "never fails",
		"| `make accept` | `task run IDS=gone` | |":                            "gone is not a member",
		"| `make check` | `task nothing` | |":                                  "task nothing is not a task",
		"| `make clean` | *dropped* |  |":                                      "dropped with no note",
		"| `make check` | `make check` | |":                                    "not a task by its name",
		"| make accept | task run IDS=accept | |":                              "not a row",
		"| `make check` | `task check` | |\n| `make check` | `task check` | |": "two rows",
	} {
		rows, faults := tableRows("| make target | gate line now | note |\n| --- | --- | --- |\n" + line + "\n")
		got := strings.Join(append(faults, tableFaults(rows, members, names)...), "\n")
		if !strings.Contains(got, want) {
			t.Errorf("planted %q: want a fault naming %q, got %q", line, want, got)
		}
	}
}
