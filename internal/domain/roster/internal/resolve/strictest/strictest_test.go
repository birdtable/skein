package strictest

import (
	"slices"
	"testing"
)

// cap is a strictest key at its lowest: the machine's 8 and the project's 6
// give 6, and a kind's 10 cannot raise it; the kind is named as one that
// tried to loosen it, and the result says the project set the 6.
//
// What it costs when this fails: a kind's file lifts the machine's or the
// project's cap, and more agents start than the machine was given for.
func TestCapIsTheStrictestOfItsLevels(t *testing.T) {
	t.Parallel()
	d, ok := Is(KeyCap)
	if !ok || d != Lowest {
		t.Fatalf("cap is %v, %v: want a strictest key at its lowest", d, ok)
	}
	r := Resolve(d, []Value[int]{{"machine", 8}, {"project", 6}, {"kind", 10}})
	if !r.Set || r.V != 6 || r.From != 1 || !slices.Equal(r.Loosened, []int{2}) {
		t.Errorf("cap of 8, 6 and 10: %+v, want 6 from the project with the kind's 10 loosening", r)
	}
	if r := Resolve(d, []Value[int]{{"machine", 8}, {"project", 6}, {"kind", 3}}); r.V != 3 || r.From != 2 || r.Loosened != nil {
		t.Errorf("a kind may lower the cap: %+v", r)
	}
	if r := Resolve(d, []Value[int]{{"project", 6}, {"kind", 6}}); r.V != 6 || r.From != 0 || r.Loosened != nil {
		t.Errorf("a repeat keeps the more general level's: %+v", r)
	}
	if r := Resolve[int](d, nil); r.Set {
		t.Errorf("no level set it: %+v", r)
	}
}

// Every strictest key has its direction: the caps and budgets at their
// lowest, the memory floors at their highest, where the larger floor keeps
// more memory free; and a key of another class is not one.
//
// What it costs when this fails: a project's smaller memory floor lowers the
// machine's, and starts run the machine out of memory; or a budget that
// should be strictest is overridden by the narrowest level.
func TestEachStrictestKeyHasItsDirection(t *testing.T) {
	t.Parallel()
	want := map[string]Direction{"cap": Lowest, "context_max": Lowest, "message_max": Lowest, "message_ceiling": Lowest, "max": Lowest, "floor_min": Highest, "floor_fraction": Highest}
	for k, d := range want {
		if got, ok := Is(k); !ok || got != d {
			t.Errorf("%s: %v, %v, want %v", k, got, ok, d)
		}
	}
	if !slices.Equal(Names(), []string{"cap", "context_max", "floor_fraction", "floor_min", "max", "message_ceiling", "message_max"}) {
		t.Errorf("the strictest keys are %v", Names())
	}
	if _, ok := Is("permission_mode"); ok {
		t.Error("permission_mode is an override, not a strictest key")
	}
	r := Resolve(Highest, []Value[float64]{{"machine", 0.1}, {"project", 0.05}, {"kind", 0.2}})
	if r.V != 0.2 || r.From != 2 || !slices.Equal(r.Loosened, []int{1}) {
		t.Errorf("floor_fraction of 0.1, 0.05 and 0.2: %+v, want 0.2 with the project's 0.05 loosening", r)
	}
}
