package read

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// A roster with two levels is read with its keys, each with its line at
// project level, a list over several lines at the line its key starts on;
// the first sets all eight, the second leaves approvals out, so they are
// off; a key outside the eight is a finding naming its line and the
// nearest key, and leaves the level's other keys read.
//
// What it costs when this fails: a level drops a key it was written with,
// drop_on above all, and an agent keeps a level the roster says a red main
// takes away; or a typo in a key is read as nothing and nobody is told.
func TestLevels(t *testing.T) {
	src, err := os.ReadFile("testdata/levels.toml")
	if err != nil {
		t.Fatal(err)
	}
	levels, finds, err := Levels("skein.toml", src)
	if err != nil {
		t.Fatal(err)
	}
	at := func(line int) Source { return Source{Level: Project, File: "skein.toml", Line: line} }
	want := []Level{{
		Name: "supervised", At: at(4),
		Approve: []string{"hub"}, Prove: []string{"go", "race", "accept"}, Commit: []string{}, DropOn: []string{"red-main", "revert"},
		IndependentCheck: true, ReviewBudget: 30 * time.Minute, EarnedAfter: 0, Approvals: true,
		Sources: map[string]Source{KeyApprove: at(5), KeyProve: at(6), KeyCommit: at(7), KeyIndependentCheck: at(8), KeyReviewBudget: at(9), KeyEarnedAfter: at(10), KeyDropOn: at(11), KeyApprovals: at(12)},
	}, {
		Name: "trusted", At: at(13),
		Approve: []string{"hub", "shop-lead"}, Prove: []string{"go"}, Commit: []string{"docs/**", "*.md"}, DropOn: []string{"red-main", "revert", "secret"},
		IndependentCheck: false, ReviewBudget: 2 * time.Hour, EarnedAfter: 20,
		Sources: map[string]Source{KeyApprove: at(14), KeyProve: at(15), KeyCommit: at(16), KeyIndependentCheck: at(17), KeyReviewBudget: at(18), KeyEarnedAfter: at(19), KeyDropOn: at(20)},
	}}
	if !reflect.DeepEqual(levels, want) {
		t.Errorf("levels\n got %+v\nwant %+v", levels, want)
	}
	for i, n := range []int{len(LevelKeys()), len(LevelKeys()) - 1} {
		if i < len(levels) && len(levels[i].Sources) != n {
			t.Errorf("%s: %d keys read with a line, want %d of %v", levels[i].Name, len(levels[i].Sources), n, LevelKeys())
		}
	}
	if len(finds) != 1 {
		t.Fatalf("findings %v, want the unknown key alone", finds)
	}
	f := finds[0]
	if f.At != at(25) || f.Level != "trusted" || f.Key != "approver" ||
		f.String() != "skein.toml:25: levels.trusted.approver: a level holds no key approver; its keys are approve, prove, commit, independent_check, review_budget, earned_after, drop_on, approvals. Did you mean approve?" {
		t.Errorf("the unknown key: %+v, %q", f, f.String())
	}
}

// A value of the wrong shape is a finding at its line and the key is left
// unread; a roster with no levels reads none; a file TOML cannot parse is an
// error naming its line.
//
// What it costs when this fails: review_budget = 30 is read as 30
// nanoseconds, or a broken roster reads as one with no levels.
func TestLevelsRefuseAWrongShape(t *testing.T) {
	src := "[levels.x]\nreview_budget = 30\nearned_after = -1\napprove = \"hub\"\nindependent_check = \"yes\"\n"
	levels, finds, err := Levels("skein.toml", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(levels) != 1 || len(levels[0].Sources) != 0 {
		t.Errorf("levels %+v, want x with no key read", levels)
	}
	var got []string
	for _, f := range finds {
		got = append(got, f.String())
	}
	for i, w := range []string{
		`skein.toml:2: levels.x.review_budget: a duration in quotes`,
		`skein.toml:3: levels.x.earned_after: a count of clean outcomes`,
		`skein.toml:4: levels.x.approve: a list of the agents and kinds who may approve`,
		`skein.toml:5: levels.x.independent_check: true or false`,
	} {
		if i >= len(got) || !strings.HasPrefix(got[i], w) {
			t.Errorf("finding %d: %q, want %q", i, got, w)
		}
	}
	if l, f, err := Levels("skein.toml", []byte("cap = 3\n")); l != nil || f != nil || err != nil {
		t.Errorf("no levels: %v %v %v", l, f, err)
	}
	if _, _, err := Levels("skein.toml", []byte("[levels.x]\napprove = [\n")); err == nil || !strings.HasPrefix(err.Error(), "skein.toml:") {
		t.Errorf("a broken file: %v", err)
	}
}
