package runlog

import (
	"reflect"
	"testing"
)

// Every proof's line gives each tier's seconds and the load as key=value, and
// runlog reads them from the Linux box's line, the train's and the seat's head check alike. A
// word in a tier's place, a train fact and prose are not times, an unread load is not 0, and a
// key named twice is no reading.
//
// What it costs when this fails: gate/budgets.yaml has no times from the proofs to judge, or
// judges a time the line never gave.
func TestAProofLineGivesEachTiersSecondsAndTheLoad(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, text string
		secs       map[string]float64
		load       float64
		loadRead   bool
		ok         bool
	}{
		{"the Linux box's five commands", "tree 0123456789abcdef: go=71 race=118 accept=80 lint=30 fuzz=40 load=9.2",
			map[string]float64{"go": 71, "race": 118, "accept": 80, "lint": 30, "fuzz": 40}, 9.2, true, true},
		{"the train's, its facts and words left out", "tree 0123456: train on=linux start=2026-12-04T01:00Z end=2026-12-04T01:09Z go=71s race=118.5s accept=80 lint=30 fuzz=40 secrets=3 vuln=reused schema=1 page=unreached browser=unreached bin=12345 load=4",
			map[string]float64{"go": 71, "race": 118.5, "accept": 80, "lint": 30, "fuzz": 40, "secrets": 3, "schema": 1}, 4, true, true},
		{"the seat's head check", "#1 at abcdef1 on main 1234567 — tree 0123456: lint=12 repo=95 go=71 race=118 load=3.5",
			map[string]float64{"lint": 12, "repo": 95, "go": 71, "race": 118}, 3.5, true, true},
		{"commas between the fields", "tree 0123456: go=71, race=118, load=2",
			map[string]float64{"go": 71, "race": 118}, 2, true, true},
		{"no load: unread, not 0", "tree 0123456: go=71 race=118",
			map[string]float64{"go": 71, "race": 118}, 0, false, true},
		{"control: the old form gives no times", "tree 0123456: go, race, accept, lint, fuzz", nil, 0, false, false},
		{"control: a key twice", "tree 0123456: go=71 go=72 load=1", nil, 0, false, false},
		{"control: a load that is no number", "tree 0123456: go=71 load=high", nil, 0, false, false},
	} {
		got, ok := ReadTimes(c.text)
		if ok != c.ok {
			t.Errorf("%s: ok %v, want %v (%+v)", c.name, ok, c.ok, got)
			continue
		}
		if !ok {
			continue
		}
		if !reflect.DeepEqual(got.Seconds, c.secs) || got.Load != c.load || got.LoadRead != c.loadRead {
			t.Errorf("%s: got %+v, want %v load %v read %v", c.name, got, c.secs, c.load, c.loadRead)
		}
	}
}

// The times are not a proof's: a Linux line with them proves its tree as the five commands
// did, and one without them still does (LC-9 (4), 4 Dec: times optional).
func TestTheTimesNeitherMakeNorBreakAProof(t *testing.T) {
	t.Parallel()
	tree := "0123456789abcdef0123456789abcdef01234567"
	for _, note := range []string{
		"tree " + tree + ": go=71 race=118 accept=80 lint=30 fuzz=40 load=9.2",
		"tree " + tree + ": go, race, accept, lint, fuzz",
	} {
		v, ok := ParseVerdict("E2E (box): proven acme#1 at abcdef1 — " + note)
		if !ok {
			t.Fatalf("not a verdict: %q", note)
		}
		if _, ok := ProvenTree([]Verdict{v}, tree, owed()); !ok {
			t.Errorf("%q does not prove its tree", note)
		}
	}
	v, _ := ParseVerdict("E2E (box): proven acme#1 at abcdef1 — tree " + tree + ": go=71 race=118 accept=80 lint=30 load=9")
	if _, ok := ProvenTree([]Verdict{v}, tree, owed()); ok {
		t.Errorf("a line short of fuzz proves its tree because it gives times")
	}
}
