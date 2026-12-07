//go:build cgo

package store

import (
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/schema/record"
)

// The store's facts table is the record's: its columns are the record's
// facts, in order, read_at a time with its zone (TIMESTAMPTZ), and a fact
// put at a time in another zone reads back as the same moment. seq is given
// by the store, in the order the rows were taken.
//
// What it costs when this fails: the store keeps a facts table of its own
// shape beside the record's, and a time read in one zone and written in
// another moves.
func TestTheStoresFactsAreTheRecords(t *testing.T) {
	t.Parallel()
	s, err := Open(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	}()
	var want []string
	for _, tb := range record.Tables() {
		if tb.Name == "facts" {
			for _, c := range tb.Columns {
				want = append(want, c.Name)
			}
		}
	}
	rs, err := s.db.QueryContext(t.Context(),
		`SELECT column_name, data_type FROM information_schema.columns WHERE table_name = 'facts' ORDER BY ordinal_position`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	types := map[string]string{}
	for rs.Next() {
		var name, ty string
		if err := rs.Scan(&name, &ty); err != nil {
			t.Fatal(err)
		}
		got, types[name] = append(got, name), ty
	}
	if err := rs.Err(); err != nil {
		t.Fatal(err)
	}
	if err := rs.Close(); err != nil {
		t.Fatal(err)
	}
	if len(want) == 0 || !slices.Equal(got, want) {
		t.Errorf("the store's facts has columns %q, the record's %q", got, want)
	}
	if types["read_at"] != "TIMESTAMP WITH TIME ZONE" {
		t.Errorf("read_at is %q, want a time with its zone", types["read_at"])
	}

	east := time.FixedZone("UTC+9", 9*60*60)
	at := time.Date(2026, 12, 7, 15, 0, 0, 0, east)
	if err := s.Put(t.Context(), []spec.Fact{
		{Entity: "builder-2", Field: "state", Value: "running", Source: "a", At: at},
		{Entity: "hub", Field: "state", Value: "parked", Source: "a", At: at.Add(time.Minute)},
	}, "a", "2"); err != nil {
		t.Fatal(err)
	}
	var read time.Time
	var first, second int64
	if err := s.db.QueryRowContext(t.Context(),
		`SELECT read_at, (SELECT seq FROM facts WHERE entity = 'builder-2'), (SELECT seq FROM facts WHERE entity = 'hub')
		FROM facts WHERE entity = 'builder-2'`).Scan(&read, &first, &second); err != nil {
		t.Fatal(err)
	}
	if !read.Equal(at) {
		t.Errorf("a fact put at %s reads back at %s", at, read)
	}
	if second <= first {
		t.Errorf("the rows' seq are %d then %d, want them in the order taken", first, second)
	}
}
