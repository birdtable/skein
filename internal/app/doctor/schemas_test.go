package doctor

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Each database is said with its record's version, tables and views; 0
// views is said as 0, and a database that was not open or could not be read
// is said so with no count.
//
// What it costs when this fails: a database nobody read is said to hold no
// tables, or a person can't tell which layout a fleet's database has.
func TestEachDatabaseIsSaidWithItsRecordsVersion(t *testing.T) {
	t.Parallel()
	got := SchemaLines([]spec.HeldSchema{
		{Database: "machine", Open: true, Schema: spec.DatabaseSchema{Version: 5, Tables: 12, Views: 1}},
		{Database: "fleet-acme", Open: true, Schema: spec.DatabaseSchema{Version: 5, Tables: 31}},
		{Database: "fleet-idle"},
		{Database: "fleet-gone", Unread: "its roster is not there"},
		{Database: "fleet-tidy", Open: true, Unread: "the disk is away"},
	})
	want := []string{
		"database machine: record version 5, 12 tables, 1 view",
		"database fleet-acme: record version 5, 31 tables, 0 views",
		"database fleet-idle: not open, so its record's version was not read",
		"database fleet-gone: not open, so its record's version was not read: its roster is not there",
		"database fleet-tidy: record's version unread: the disk is away",
	}
	if !slices.Equal(got, want) {
		t.Errorf("the lines\n%q, want\n%q", got, want)
	}
}
