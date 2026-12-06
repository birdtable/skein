package contract

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/source/fake"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// sourceCase is the fake with five work items and three proofs, two to a
// page, and the same fake down.
func sourceCase(*testing.T) SourceCase {
	at := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	up := func() *fake.Source {
		s := &fake.Source{Page: 2}
		for _, id := range []string{"1", "2", "3", "4", "5"} {
			s.Work = append(s.Work, spec.WorkItem{ExternalID: id, TitleHash: "h" + id, State: "open", ExternalVersion: "v1", ReadAt: at})
		}
		for _, v := range []string{"pass", "fail", "unread"} {
			s.Proofs = append(s.Proofs, spec.Proof{Tree: "t-" + v, Claim: "make check", Verdict: v, Checker: "box", Evidence: "example.com/" + v})
		}
		return s
	}
	down := up()
	down.Down = "the tracker answered 503"
	return SourceCase{Tracker: up(), CI: up(), DownTracker: down, DownCI: down}
}

// The suite every Source is held to, run against the fake.
//
// What it costs when this fails: each adapter decides on its own what a
// cursor or an unread answer means, and a tracker that could not be read
// reads as one with no work in it.
func TestSource(t *testing.T) {
	t.Parallel()
	Source(t, sourceCase)
}

// emptyForError answers a read it could not make with an empty page and no
// error, the fault the suite exists to catch.
type emptyForError struct{ *fake.Source }

func (e emptyForError) Items(c spec.Cursor) ([]spec.WorkItem, spec.Cursor, error) {
	w, next, err := e.Source.Items(c)
	if err != nil {
		return nil, "", nil //nolint:nilerr // the fault the suite exists to catch
	}
	return w, next, nil
}

// bareUnread is ErrUnread with no reason.
type bareUnread struct{ *fake.Source }

func (bareUnread) Runs(c spec.Cursor) ([]spec.Proof, spec.Cursor, error) {
	return nil, c, spec.ErrUnread
}

// skipsOnError moves the cursor past a page it could not read.
type skipsOnError struct{ *fake.Source }

func (skipsOnError) Items(spec.Cursor) ([]spec.WorkItem, spec.Cursor, error) {
	return nil, "99", spec.ErrUnread
}

// drifts answers the same cursor differently the second time.
type drifts struct {
	*fake.Source
	n *int
}

func (d drifts) Items(c spec.Cursor) ([]spec.WorkItem, spec.Cursor, error) {
	*d.n++
	w, next, err := d.Source.Items(c)
	if *d.n%2 == 0 && len(w) > 0 {
		w = w[1:]
	}
	return w, next, err
}

// stuck hands back the cursor it was given with a full page.
type stuck struct{ *fake.Source }

func (s stuck) Runs(c spec.Cursor) ([]spec.Proof, spec.Cursor, error) {
	r, _, err := s.Source.Runs(c)
	return r, c, err
}

// The suite fails the adapters it exists to catch: each fault below fails the
// promise named.
//
// What it costs when this fails: the suite passes a Source that reads an
// error as no work, and holds nothing.
func TestSourceFailsTheFaultyAdapter(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		wrap    func(SourceCase) SourceCase
		promise string
	}{
		{"an empty page for an error", func(c SourceCase) SourceCase {
			c.DownTracker = emptyForError{c.DownTracker.(*fake.Source)}
			return c
		}, "a source that cannot read is unread with a reason, never an empty page"},
		{"unread with no reason", func(c SourceCase) SourceCase {
			c.DownCI = bareUnread{c.DownCI.(*fake.Source)}
			return c
		}, "a source that cannot read is unread with a reason, never an empty page"},
		{"an unread read moves the cursor", func(c SourceCase) SourceCase {
			c.DownTracker = skipsOnError{c.DownTracker.(*fake.Source)}
			return c
		}, "a source that cannot read is unread with a reason, never an empty page"},
		{"a cursor answered two ways", func(c SourceCase) SourceCase {
			c.Tracker = drifts{c.Tracker.(*fake.Source), new(int)}
			return c
		}, "a repeated cursor gives the same answer"},
		{"a cursor that never moves", func(c SourceCase) SourceCase {
			c.CI = stuck{c.CI.(*fake.Source)}
			return c
		}, "its cursor resumes after what it returned, and the walk ends"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := tc.wrap(sourceCase(t))
			for _, p := range sourcePromises() {
				if p.name == tc.promise && len(p.check(c)) == 0 {
					t.Errorf("promise %q passed a faulty adapter", p.name)
				}
			}
		})
	}
}
