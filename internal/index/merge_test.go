package index

import (
	"reflect"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// TestAFileNotedTwiceKeepsEveryKindOfFact: two notes of one file before
// its round are one note holding both notes' facts, of every kind a feeder
// fills.
//
// What it costs when this fails: a kind of fact added to fact.Facts and
// not to merge is dropped by every feeder, and its table stays empty with
// no error: the forge's calls were, until #3586 added them.
func TestAFileNotedTwiceKeepsEveryKindOfFact(t *testing.T) {
	t.Parallel()
	later := []string{"Steps", "Artifacts", "Proofs", "Decisions", "Links", "CostLines"}
	var one fact.Facts
	for _, f := range reflect.ValueOf(&one).Elem().Fields() {
		if f.Kind() == reflect.Slice {
			f.Set(reflect.MakeSlice(f.Type(), 1, 1))
		}
	}
	for sf, f := range reflect.ValueOf(merge(one, one)).Fields() {
		if f.Kind() != reflect.Slice || slices.Contains(later, sf.Name) {
			continue
		}
		if n := f.Len(); n != 2 {
			t.Errorf("merge keeps %d of two notes' %s, want 2", n, sf.Name)
		}
	}
}
