package fact

import (
	"reflect"
	"testing"
)

// And keeps every slice of Facts, the first's and then the second's, and
// writes into neither: each field of Facts, a field added later too, is
// filled in both and must hold two.
//
// What it costs when this fails: a file read in two stretches loses the
// first stretch's facts of a kind And forgot.
func TestAndKeepsEveryKindOfFactOfBoth(t *testing.T) {
	t.Parallel()
	one := func() Facts {
		var f Facts
		v := reflect.ValueOf(&f).Elem()
		for i := range v.NumField() {
			s := reflect.MakeSlice(v.Field(i).Type(), 1, 1)
			v.Field(i).Set(s)
		}
		return f
	}
	a, b := one(), one()
	got := reflect.ValueOf(a.And(b))
	for i := range got.NumField() {
		if n := got.Field(i).Len(); n != 2 {
			t.Errorf("%s holds %d, want 2", got.Type().Field(i).Name, n)
		}
	}
	if reflect.ValueOf(a).Field(0).Len() != 1 {
		t.Error("And wrote into its receiver")
	}
	if !(Facts{}).And(Facts{}).Empty() {
		t.Error("nothing and nothing is not empty")
	}
}
