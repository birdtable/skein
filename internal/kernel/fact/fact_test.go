package fact

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// Empty counts every kind of fact:
// a stretch of a file that holds only one fact of any kind is not empty.
//
// What it costs when this fails: a feeder takes a stretch holding only a
// fact Empty forgot for nothing said, and the index never writes it.
func TestAFactsHoldingAnyOneFactIsNotEmpty(t *testing.T) {
	if !(Facts{}).Empty() {
		t.Fatal("the zero Facts is not Empty")
	}
	ft := reflect.TypeFor[Facts]()
	n := 0
	for i := range ft.NumField() {
		field := ft.Field(i)
		if field.Type.Kind() != reflect.Slice {
			continue
		}
		n++
		var f Facts
		v := reflect.ValueOf(&f).Elem().Field(i)
		v.Set(reflect.MakeSlice(field.Type, 1, 1))
		if f.Empty() {
			t.Errorf("a Facts holding one %s is Empty", field.Name)
		}
	}
	if n < 24 {
		t.Errorf("Facts has %d kinds of fact, and at least 24 were expected, so this checked too few", n)
	}
}

// TestMachineRequired is #2408's gate: every kind of fact names the machine
// that observed it, and one that names none, or only spaces, fails Validate
// naming its slice, while the same fact with a machine passes. The table is
// every slice of Facts, read from the type, so a kind added later is held
// too, and a check taken out of Validate reds its own row.
//
// What it costs when this fails: two machines' rows in one store cannot be
// told apart, and a fact with no machine is written as if it were anyone's.
func TestMachineRequired(t *testing.T) {
	t.Parallel()
	if err := (Facts{}).Validate(); err != nil {
		t.Fatalf("the zero Facts fails Validate: %v", err)
	}
	ft := reflect.TypeFor[Facts]()
	for i := range ft.NumField() {
		field := ft.Field(i)
		if field.Type.Kind() != reflect.Slice {
			continue
		}
		t.Run(field.Name, func(t *testing.T) {
			t.Parallel()
			if m, ok := field.Type.Elem().FieldByName("Machine"); !ok || m.Type.Kind() != reflect.String {
				t.Fatalf("a %s carries no Machine string", field.Type.Elem().Name())
			}
			for _, machine := range []string{"", "  "} {
				var f Facts
				two(&f, i, machine)
				err := f.Validate()
				if want := field.Name + "[1] names no machine"; err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("a %s with machine %q: Validate = %v, want it to say %q", field.Name, machine, err, want)
				}
			}
			var f Facts
			two(&f, i, "box")
			if err := f.Validate(); err != nil {
				t.Errorf("a %s on box fails Validate: %v", field.Name, err)
			}
		})
	}
	t.Run("FileID", func(t *testing.T) {
		t.Parallel()
		if err := (FileID{Dev: 1, Ino: 2}).Validate(); !errors.Is(err, ErrNoMachine) {
			t.Errorf("a FileID with no machine: Validate = %v, want ErrNoMachine", err)
		}
		if err := (FileID{Machine: " ", Dev: 1, Ino: 2}).Validate(); !errors.Is(err, ErrNoMachine) {
			t.Errorf("a FileID on a machine of spaces: Validate = %v, want ErrNoMachine", err)
		}
		if Named(SourceSpool, "2026-12-06", 0, nil).Validate() == nil {
			t.Error("Named sets a machine nobody gave it")
		}
		if err := (FileID{Machine: "box", Dev: 1, Ino: 2}).Validate(); err != nil {
			t.Errorf("a FileID on box fails Validate: %v", err)
		}
	})
}

// two sets f's i-th slice to two facts of its kind: the first on box, the
// second on machine, so Validate has to look past the first.
func two(f *Facts, i int, machine string) {
	v := reflect.ValueOf(f).Elem().Field(i)
	s := reflect.MakeSlice(v.Type(), 2, 2)
	s.Index(0).FieldByName("Machine").SetString("box")
	s.Index(1).FieldByName("Machine").SetString(machine)
	v.Set(s)
}
