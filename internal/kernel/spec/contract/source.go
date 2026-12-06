package contract

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A SourceCase is a Source and what the suite asks it: a Tracker and a CI
// that read, each holding more than one page, and the same two unable to
// read. An adapter that fills one slot only leaves the other nil.
type SourceCase struct {
	Tracker, DownTracker spec.Tracker
	CI, DownCI           spec.CI
}

// Source checks spec.Tracker and spec.CI, one subtest per promise: a
// repeated cursor gives the same answer; the cursor it returns resumes
// after what it returned, and reading on from it ends; and a source that
// cannot read is ErrUnread with a reason and no page, its cursor where it
// was, never an empty page.
// Each promise reads a case of its own, so they run side by side.
func Source(t *testing.T, factory func(*testing.T) SourceCase) {
	t.Helper()
	for _, p := range sourcePromises() {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			c := factory(t)
			if faults := p.check(c); len(faults) > 0 {
				t.Errorf("%d fault(s):\n%s", len(faults), strings.Join(faults, "\n"))
			}
		})
	}
}

// pager is one slot's read, Items or Runs, as the suite walks it.
type pager struct {
	slot string
	read func(spec.Cursor) (any, int, spec.Cursor, error)
}

func pagers(trk spec.Tracker, ci spec.CI) []pager {
	var out []pager
	if trk != nil {
		out = append(out, pager{"Items", func(c spec.Cursor) (any, int, spec.Cursor, error) {
			w, next, err := trk.Items(c)
			return w, len(w), next, err
		}})
	}
	if ci != nil {
		out = append(out, pager{"Runs", func(c spec.Cursor) (any, int, spec.Cursor, error) {
			r, next, err := ci.Runs(c)
			return r, len(r), next, err
		}})
	}
	return out
}

// walkLimit is how many pages the suite reads before it calls a source's
// cursor one that never ends.
const walkLimit = 1000

// sourcePromises are what Source asks, each a name and its check.
func sourcePromises() []sourcePromise {
	return []sourcePromise{
		{"a repeated cursor gives the same answer", sameAnswer},
		{"its cursor resumes after what it returned, and the walk ends", resumes},
		{"a source that cannot read is unread with a reason, never an empty page", unreadWithReason},
	}
}

// sameAnswer: the same cursor read twice gives the same page and the same next cursor.
func sameAnswer(c SourceCase) []string {
	var out []string
	for _, p := range pagers(c.Tracker, c.CI) {
		for cur, i := spec.Cursor(""), 0; i < 2; i++ {
			a, _, na, ea := p.read(cur)
			b, _, nb, eb := p.read(cur)
			if ea != nil || eb != nil {
				out = append(out, fmt.Sprintf("%s(%q) of a readable source: %v, %v", p.slot, cur, ea, eb))
				break
			}
			if !reflect.DeepEqual(a, b) || na != nb {
				out = append(out, fmt.Sprintf("%s(%q) twice: %v then %v, cursors %q and %q", p.slot, cur, a, b, na, nb))
			}
			cur = na
		}
	}
	return out
}

// resumes: the walk from "" moves on each page, ends, and takes more than one page.
func resumes(c SourceCase) []string {
	var out []string
	for _, p := range pagers(c.Tracker, c.CI) {
		cur, pages, got := spec.Cursor(""), 0, 0
		for ; pages < walkLimit; pages++ {
			_, n, next, err := p.read(cur)
			if err != nil {
				out = append(out, fmt.Sprintf("%s(%q) of a readable source: %v", p.slot, cur, err))
				break
			}
			got += n
			if n == 0 {
				break
			}
			if next == cur {
				out = append(out, fmt.Sprintf("%s(%q) returned %d and the same cursor: the next read repeats them", p.slot, cur, n))
				break
			}
			cur = next
		}
		switch {
		case pages == walkLimit:
			out = append(out, fmt.Sprintf("%s: %d pages and no end", p.slot, walkLimit))
		case pages < 2 && len(out) == 0:
			out = append(out, fmt.Sprintf("%s: %d item(s) in one page; the case must hold more than a page", p.slot, got))
		}
	}
	return out
}

// unreadWithReason: a source that cannot read wraps ErrUnread with why, returns no page and hands its cursor back.
func unreadWithReason(c SourceCase) []string {
	var out []string
	for _, p := range pagers(c.DownTracker, c.DownCI) {
		for _, cur := range []spec.Cursor{"", "1"} {
			page, n, next, err := p.read(cur)
			switch {
			case err == nil:
				out = append(out, fmt.Sprintf("%s(%q) = %v and no error: an unread source is unread, not an empty page", p.slot, cur, page))
			case !errors.Is(err, spec.ErrUnread):
				out = append(out, fmt.Sprintf("%s(%q) error %q is not ErrUnread", p.slot, cur, err))
			case err.Error() == spec.ErrUnread.Error():
				out = append(out, fmt.Sprintf("%s(%q) is ErrUnread with no reason", p.slot, cur))
			case n != 0:
				out = append(out, fmt.Sprintf("%s(%q) = %v beside ErrUnread, want no page", p.slot, cur, page))
			case next != cur:
				out = append(out, fmt.Sprintf("%s(%q) unread moved the cursor to %q: what it skipped is never read", p.slot, cur, next))
			}
		}
	}
	if c.DownTracker == nil && c.DownCI == nil {
		out = append(out, "the case has no source that cannot read")
	}
	return out
}

type sourcePromise struct {
	name  string
	check func(SourceCase) []string
}
