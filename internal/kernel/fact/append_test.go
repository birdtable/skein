package fact

import (
	"reflect"
	"testing"
)

// Append and Len take every kind of fact: a Facts holding one fact of a
// kind, appended to one holding another of it, holds two, and its Len
// counts each, the same as And gives.
//
// What it costs when this fails: a feeder gathering a file's facts drops a
// kind Append forgot, or flushes later than its bound for a kind Len
// forgot.
func TestAppendAndLenTakeEveryKindOfFact(t *testing.T) {
	t.Parallel()
	ft := reflect.TypeFor[Facts]()
	for i := range ft.NumField() {
		field := ft.Field(i)
		if field.Type.Kind() != reflect.Slice {
			continue
		}
		var f, g Facts
		reflect.ValueOf(&f).Elem().Field(i).Set(reflect.MakeSlice(field.Type, 1, 1))
		reflect.ValueOf(&g).Elem().Field(i).Set(reflect.MakeSlice(field.Type, 1, 1))
		want := f.And(g)
		f.Append(g)
		if n := reflect.ValueOf(f).Field(i).Len(); n != 2 || !reflect.DeepEqual(f, want) {
			t.Errorf("%s: Append holds %d, want 2 as And gives", field.Name, n)
		}
		if f.Len() != 2 {
			t.Errorf("%s: Len is %d, want 2", field.Name, f.Len())
		}
	}
}
