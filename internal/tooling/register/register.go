// Package register reads docs/register: one file per bug or gap, named by
// its id, so branches built side by side never edit one table. Check is what
// makes a row whole, and Table prints them all as the one table a person
// reads (make register).
package register

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A Row is one bug or gap.
type Row struct {
	ID    string // B-014 or G-090
	State string // its word first: fixed, open, built, named, parked
	What  string
	By    string // a bug's "Fixed by", a gap's "Where"
}

// unlinked.txt names the fixed rows that had no link when the register became
// a folder: their text is as it was, so a link is not written in. It only
// shrinks: a row there that has a link now is refused until it is taken out,
// and a new fixed row is never added to it.
//
//go:embed unlinked.txt
var unlinkedList string

var unlinked = func() map[string]bool {
	m := map[string]bool{}
	for _, l := range strings.Split(unlinkedList, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			m[l] = true
		}
	}
	return m
}()

// stateFixed is the state of a row whose work is done.
const stateFixed = "fixed"

// States are the words a state starts with.
var States = []string{stateFixed, "open", "built", "named", "parked"}

var (
	idName    = regexp.MustCompile(`^[BG]-\d{3}$`)
	issueLink = regexp.MustCompile(`\]\(https://github\.com/[^/]+/[^/]+/issues/\d+\)`)
	head      = regexp.MustCompile(`^# ([BG]-\d{3})(?: · (.+))?$`)
	link      = regexp.MustCompile(`\]\(https://github\.com/[^/]+/[^/]+/(pull/\d+|commit/[0-9a-f]{7,40})\)`)
)

// placeholder stands for the link of the pull request a row lands in,
// on a branch pushed before the pull request has a number.
const placeholder = "PR_LINK"

// label is the last line's label for a row of id.
func label(id string) string {
	if strings.HasPrefix(id, "B-") {
		return "**Fixed by:** "
	}
	return "**Where:** "
}

// Read is every row in dir, in id order: bugs, then gaps. A file whose name
// is not an id, the index among them, is not a row.
func Read(dir string) ([]Row, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var rows []Row
	var errs []error
	for _, e := range ents {
		id, ok := strings.CutSuffix(e.Name(), ".md")
		if !ok || !idName.MatchString(id) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name())) //nolint:gosec // the repo's own docs
		if err != nil {
			return nil, err
		}
		r, err := Parse(id, string(b))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		rows = append(rows, r)
	}
	slices.SortFunc(rows, func(a, b Row) int { return order(a.ID) - order(b.ID) })
	return rows, errors.Join(errs...)
}

// order puts bugs before gaps, each by number.
func order(id string) int {
	n, _ := strconv.Atoi(id[2:])
	if id[0] == 'G' {
		n += 100000
	}
	return n
}

// Parse is the row in file id.md: a heading of its id and state, one
// paragraph of what, and the label's line last. An old row that the table
// held as one cell, with no state or "fixed by" of its own, is a heading of
// its id alone and its paragraph, kept as it stood (Row.Legacy).
func Parse(id, text string) (Row, error) {
	parts := strings.Split(strings.TrimSpace(text), "\n\n")
	if m := head.FindStringSubmatch(parts[0]); len(parts) == 2 && m != nil && m[2] == "" {
		if m[1] != id {
			return Row{}, fmt.Errorf("%s.md: the heading names %s", id, m[1])
		}
		r := Row{ID: id, What: parts[1]}
		return r, r.Check()
	}
	if len(parts) != 3 {
		return Row{}, fmt.Errorf("%s.md: a heading, a paragraph and the %s line are three blocks, not %d", id, strings.TrimSpace(label(id)), len(parts))
	}
	m := head.FindStringSubmatch(parts[0])
	if m == nil {
		return Row{}, fmt.Errorf("%s.md: the heading is not \"# %s · <state>\": %q", id, id, parts[0])
	}
	if m[1] != id {
		return Row{}, fmt.Errorf("%s.md: the heading names %s", id, m[1])
	}
	by, ok := strings.CutPrefix(parts[2], label(id))
	if !ok {
		return Row{}, fmt.Errorf("%s.md: the last paragraph does not start %q", id, label(id))
	}
	r := Row{ID: id, State: m[2], What: parts[1], By: by}
	return r, r.Check()
}

// Legacy is a row the table held as `| id | text |`: no state, no label.
func (r Row) Legacy() bool { return r.State == "" && r.By == "" }

// Check is whether r is whole: a state from States, one line each, and a fixed
// row that links its pull request or its commit, unless it is one of the old
// rows unlinked.txt names.
func (r Row) Check() error {
	word, _, _ := strings.Cut(r.State, " ")
	switch {
	case r.Legacy():
		if strings.Contains(r.What, "\n") || !unlinked[r.ID] {
			return fmt.Errorf("%s.md: a row of one paragraph is one of the old rows unlinked.txt names, and one line", r.ID)
		}
		return nil
	case !slices.Contains(States, word):
		return fmt.Errorf("%s.md: %q is not a state (%s)", r.ID, r.State, strings.Join(States, ", "))
	case strings.Contains(r.What, "\n") || strings.Contains(r.By, "\n"):
		return fmt.Errorf("%s.md: what and the %s line are one line each", r.ID, strings.TrimSpace(label(r.ID)))
	case strings.Contains(r.By, placeholder) && link.MatchString(r.By):
		return fmt.Errorf("%s.md: %s is left beside the link it stood for", r.ID, placeholder)
	case word == stateFixed && !Linked(r.By) && !issueLinked(r.What) && !unlinked[r.ID]:
		return fmt.Errorf("%s.md: a fixed row links its pull request or issue, in its text or its last line, or the commit before pull requests", r.ID)
	case unlinked[r.ID] && (Linked(r.By) || word != stateFixed):
		return fmt.Errorf("%s.md: the row has a link now, or is no longer fixed: take it out of unlinked.txt", r.ID)
	}
	return nil
}

// Table writes rows as the register's two tables, bugs then gaps. A cell is
// printed as its file holds it: a `|` a row needs in its text is written `\|` there.
func Table(w io.Writer, rows []Row) error {
	var b strings.Builder
	section := func(title, cols string, kind byte) {
		fmt.Fprintf(&b, "## %s\n\n| id | %s |\n| --- | --- | --- | --- |\n", title, cols)
		for _, r := range rows {
			if r.ID[0] == kind && r.Legacy() {
				fmt.Fprintf(&b, "| %s | %s |\n", r.ID, r.What)
			} else if r.ID[0] == kind {
				fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", r.ID, r.What, r.State, r.By)
			}
		}
	}
	section("Bugs", "what it did | state | fixed by", 'B')
	b.WriteString("\n")
	section("Gaps", "what | state | where", 'G')
	_, err := io.WriteString(w, b.String())
	return err
}

// File is the text of r's file: the heading, the paragraph and the label's
// line, which Parse reads back.
func File(r Row) string {
	if r.Legacy() {
		return fmt.Sprintf("# %s\n\n%s\n", r.ID, r.What)
	}
	return fmt.Sprintf("# %s · %s\n\n%s\n\n%s%s\n", r.ID, r.State, r.What, label(r.ID), r.By)
}

// issueLinked is a link to an issue, which a row's text may carry in place of a pull
// request: B-619, B-623 and B-625 landed that way before the rows were files.
func issueLinked(text string) bool {
	return Linked(text) || issueLink.MatchString(text)
}

// Linked is whether a last line links a pull request or a commit, or says
// PR_LINK until it has one.
func Linked(by string) bool {
	return link.MatchString(by) || strings.Contains(by, placeholder)
}
