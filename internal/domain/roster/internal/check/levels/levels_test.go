package levels

import (
	"slices"
	"testing"
)

func at(n int) At { return At{File: "skein.toml", Line: n} }

func roster() []Level {
	return []Level{
		{
			Name:         "supervised",
			ReviewBudget: Written[string]{V: "30m", Set: true, At: at(5)},
			EarnedAfter:  Written[int64]{V: 1, Set: true, At: at(6)},
			DropOn:       Written[[]string]{V: []string{"model_change", "revert"}, Set: true, At: at(7)},
		},
		{Name: "trusted", EarnedAfter: Written[int64]{V: 20, Set: true, At: at(10)}},
	}
}

func lines(fs []Finding) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		s := f.String()
		if f.Note {
			s = "note " + s
		}
		out = append(out, s)
	}
	return out
}

// check refuses an autonomy that names no level of the roster, with the
// nearest name, and each level key out of its range, at its line; a
// failed_audit drop is taken with a note, since nothing feeds it.
//
// What it costs when this fails: autonomy = "suprvised" runs the agent at a
// level nobody wrote, or a level that drops on an event skein never sees
// reads as guarded when it is not.
func TestCheckLevels(t *testing.T) {
	t.Parallel()
	bad := roster()
	bad[0].ReviewBudget.V = "half an hour"
	bad[0].DropOn.V = []string{"model-change", "failed_audit", "lunch"}
	bad[1].EarnedAfter.V = 0
	cases := []struct {
		name  string
		names []Autonomy
		lv    []Level
		want  []string
	}{
		{"a roster that names no level is the base level", []Autonomy{{}}, roster(), nil},
		{"the base level needs no table", []Autonomy{{Name: "base", At: at(1)}}, nil, nil},
		{"a level the roster holds", []Autonomy{{Name: "trusted", At: at(1)}, {Name: "supervised", At: at(2)}}, roster(), nil},
		{"a misspelt level", []Autonomy{{Name: "suprvised", At: at(1)}}, roster(), []string{
			`skein.toml:1: autonomy: "suprvised" is not one of the roster's levels. Did you mean supervised?`,
		}},
		{"a name nowhere near", []Autonomy{{Name: "anarchy", At: at(1)}}, roster(), []string{
			`skein.toml:1: autonomy: "anarchy" is not one of the roster's levels; they are supervised, trusted`,
		}},
		{"a roster with no levels", []Autonomy{{Name: "trusted", At: at(1)}}, nil, []string{
			`skein.toml:1: autonomy: "trusted" is not one of the roster's levels: skein.toml has no [levels.<name>]`,
		}},
		{"keys out of range", nil, bad, []string{
			`skein.toml:5: levels.supervised.review_budget: "half an hour" is no duration: write one such as "30m" or "2h"`,
			`skein.toml:7: levels.supervised.drop_on: "model-change" is not an event skein knows; they are model_change, revert, failed_audit. Did you mean model_change?`,
			`note skein.toml:7: levels.supervised.drop_on: failed_audit is taken, but skein has no source for it, so it never drops the level`,
			`skein.toml:7: levels.supervised.drop_on: "lunch" is not an event skein knows; they are model_change, revert, failed_audit`,
			`skein.toml:10: levels.trusted.earned_after: 0 clean outcomes earns nothing: write a count of 1 or more`,
		}},
		{"failed_audit alone is taken with a note", nil, []Level{{Name: "x", DropOn: Written[[]string]{V: []string{"failed_audit"}, Set: true, At: at(3)}}}, []string{
			`note skein.toml:3: levels.x.drop_on: failed_audit is taken, but skein has no source for it, so it never drops the level`,
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := lines(Check(c.names, c.lv)); !slices.Equal(got, c.want) {
				t.Errorf("Check:\n got %q\nwant %q", got, c.want)
			}
		})
	}
}
