package spec

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"
)

// The Store contract as a suite. A port is held by a
// contract: every adapter, the embedded one and the PostgreSQL one after it,
// runs Suite over its own open function, so nothing is promised twice and
// nothing is promised only by the adapter that happens to exist.

// The named reads a Store answers to Query, and the columns of each row, in
// the order the rows come back: the order the store was given them.
const (
	// ViewFacts holds one row per fact: entity, field, value, source.
	ViewFacts = "facts"
	// ViewClaims holds one row per claim: entity, field, value, source,
	// confidence as a number.
	ViewClaims = "claims"
)

// reporter is what a check needs of *testing.T, so the suite's own test can
// watch a check red without failing.
type reporter interface {
	Helper()
	Errorf(format string, args ...any)
}

// Suite checks the promises of Store over the stores open makes, one fresh
// and empty store for each promise, one subtest per promise:
//
//   - Put of a fact twice is one row, by its natural key (entity, field,
//     source, at).
//   - Claim adds a row and never updates one.
//   - Query returns the rows of a named read in the order they were given,
//     a page at a time, and a view it does not know is an error.
//   - Head of a machine with no chain is the zero Head.
//   - A Put that fails leaves nothing of the round.
//
// A call whose owner has not landed is NotYet's, not this suite's.
func Suite(t *testing.T, open func() Store) {
	t.Helper()
	for _, p := range storePromises {
		t.Run(p.name, func(t *testing.T) { p.check(t, open()) })
	}
}

var storePromises = []struct {
	name  string
	check func(reporter, Store)
}{
	{"Put of a fact twice is one row", putIsIdempotent},
	{"Claim adds a row and never updates one", claimAdds},
	{"Query returns rows in the order given, a page at a time", queryOrders},
	{"Query of a view it does not know is an error", queryRefusesUnknown},
	{"Head of an empty store is the zero head", headIsZero},
	{"a failed Put leaves nothing", putIsAtomic},
}

// NotYet checks that each of ops, named as the Store method is, answers
// ErrNotYet on the stores open makes: a store that returns nil for a call
// it does not do has said it did it. An adapter lists the calls whose owner
// has not landed, and drops one from the list when its owner does (Store).
func NotYet(t *testing.T, open func() Store, ops ...string) {
	t.Helper()
	for _, op := range ops {
		t.Run(op, func(t *testing.T) { answersNotYet(t, open(), op) })
	}
}

// source is who the suite says it read its facts from.
const (
	source = "claude"
	field  = "state"
)

var at = time.Date(2026, 11, 1, 6, 0, 0, 0, time.UTC)

func fact(entity, value string) Fact {
	return Fact{Entity: entity, Field: field, Value: value, Source: source, At: at}
}

// rows reads every row of view, a page at a time.
func rows(t reporter, s Store, view string) [][]string {
	t.Helper()
	var all [][]string
	cursor := ""
	for range 1000 {
		r, err := s.Query(context.Background(), view, nil, Page{Cursor: cursor})
		if err != nil {
			t.Errorf("Query(%q): %v", view, err)
			return all
		}
		all = append(all, r.Rows...)
		if r.Next == "" {
			return all
		}
		cursor = r.Next
	}
	t.Errorf("Query(%q) never reached the end", view)
	return all
}

func putIsIdempotent(t reporter, s Store) {
	t.Helper()
	ctx := context.Background()
	f := fact("acme:builder-2", "idle")
	for i := range 2 {
		if err := s.Put(ctx, []Fact{f}, source, "c1"); err != nil {
			t.Errorf("Put #%d: %v", i+1, err)
			return
		}
	}
	if got := rows(t, s, ViewFacts); len(got) != 1 {
		t.Errorf("Put twice made %d rows, want 1: %v", len(got), got)
	}
}

func claimAdds(t reporter, s Store) {
	t.Helper()
	ctx := context.Background()
	for _, v := range []string{"idle", "busy"} {
		if err := s.Claim(ctx, "acme:builder-2", field, v, source, Reported); err != nil {
			t.Errorf("Claim %q: %v", v, err)
			return
		}
	}
	got := rows(t, s, ViewClaims)
	want := [][]string{
		{"acme:builder-2", field, "idle", source, strconv.Itoa(int(Reported))},
		{"acme:builder-2", field, "busy", source, strconv.Itoa(int(Reported))},
	}
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("two Claims left %v, want both rows, the first untouched: %v", got, want)
	}
}

func queryOrders(t reporter, s Store) {
	t.Helper()
	ctx := context.Background()
	fs := []Fact{fact("acme:c", "1"), fact("acme:a", "2"), fact("acme:b", "3")}
	if err := s.Put(ctx, fs, source, "c1"); err != nil {
		t.Errorf("Put: %v", err)
		return
	}
	var want []string
	for _, f := range fs {
		want = append(want, f.Entity)
	}
	var got []string
	for _, r := range rows(t, s, ViewFacts) {
		got = append(got, r[0])
	}
	if !slices.Equal(got, want) {
		t.Errorf("Query gave entities %v, want the order given: %v", got, want)
	}
	first, err := s.Query(ctx, ViewFacts, nil, Page{Limit: 1})
	if err != nil {
		t.Errorf("Query with a limit: %v", err)
		return
	}
	if len(first.Rows) != 1 || first.Next == "" {
		t.Errorf("a page of 1 over 3 rows gave %d rows and next %q", len(first.Rows), first.Next)
	}
}

func queryRefusesUnknown(t reporter, s Store) {
	t.Helper()
	if _, err := s.Query(context.Background(), "no-such-view", nil, Page{}); err == nil {
		t.Errorf("Query of a view nobody named answered nil")
	}
}

func headIsZero(t reporter, s Store) {
	t.Helper()
	h, err := s.Head(context.Background(), "box")
	if err != nil {
		t.Errorf("Head of an empty store: %v", err)
		return
	}
	if h != (Head{}) {
		t.Errorf("Head of an empty store is %+v, want the zero head", h)
	}
}

func putIsAtomic(t reporter, s Store) {
	t.Helper()
	// A fact with no entity is refused, and the round it came in with.
	fs := []Fact{fact("acme:a", "1"), fact("", "2")}
	if err := s.Put(context.Background(), fs, source, "c1"); err == nil {
		t.Errorf("Put of a fact with no entity answered nil")
	}
	if got := rows(t, s, ViewFacts); len(got) != 0 {
		t.Errorf("a failed Put left %d rows: %v", len(got), got)
	}
}

func answersNotYet(t reporter, s Store, op string) {
	t.Helper()
	ctx := context.Background()
	var err error
	switch op {
	case "Put":
		err = s.Put(ctx, nil, "", "")
	case "Claim":
		err = s.Claim(ctx, "", "", "", "", Unknown)
	case "Append":
		_, err = s.Append(ctx, nil)
	case "Head":
		_, err = s.Head(ctx, "box")
	case "Query":
		_, err = s.Query(ctx, ViewFacts, nil, Page{})
	case "Subscribe":
		_, err = s.Subscribe(ctx, nil, "")
	case "Replicate":
		_, err = s.Replicate(ctx, "box", "")
	case "Tombstone":
		err = s.Tombstone(ctx, "e", "f", "why", "by")
	default:
		t.Errorf("%s is no Store call", op)
		return
	}
	if !errors.Is(err, ErrNotYet) {
		t.Errorf("%s answered %s, want ErrNotYet", op, describe(err))
	}
}

func describe(err error) string {
	if err == nil {
		return "nil"
	}
	return fmt.Sprintf("%q", err)
}
