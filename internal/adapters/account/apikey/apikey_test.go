package apikey

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// keyVar is the made-up key's variable, and madeUpValue the value it holds.
const (
	keyVar      = "ACME_MODEL_KEY"
	madeUpValue = "sk-acme-made-up-0123456789abcdef"
)

// strs is every string inside v: its own, its fields', its elements' and,
// for an error, its text.
func strs(v any) []string {
	if err, ok := v.(error); ok {
		return []string{err.Error()}
	}
	var out []string
	var walk func(reflect.Value)
	walk = func(r reflect.Value) {
		switch r.Kind() {
		case reflect.String:
			out = append(out, r.String())
		case reflect.Struct:
			for i := range r.NumField() {
				walk(r.Field(i))
			}
		case reflect.Slice, reflect.Array:
			for i := range r.Len() {
				walk(r.Index(i))
			}
		case reflect.Pointer, reflect.Interface:
			if !r.IsNil() {
				walk(r.Elem())
			}
		}
	}
	walk(reflect.ValueOf(v))
	return out
}

// answers is everything a reads back for its class and a session.
func answers(a *Accounts) []any {
	q, qerr := a.Reading(string(a.Class()))
	b, berr := a.Basis("s1")
	out := []any{a.Classes(), q, b, *a}
	for _, err := range []error{qerr, berr} {
		if err != nil {
			out = append(out, err)
		}
	}
	return out
}

// R6: with ACME_MODEL_KEY set to a made-up value the class apikey:
// ACME_MODEL_KEY is present, Reading is none (no quota to read) and a
// session's basis is the class in tokens; no string anything returns holds
// the value, or any eight bytes of it, nor does the reader keep it.
// Unset or empty, the class is absent and both reads are unread, naming
// the variable (R5).
//
// What it costs when this fails: a key's value reaches the spool, a log or
// the view; or a start is counted against a key that is not there.
func TestAPIKeyClassIsItsName(t *testing.T) {
	t.Setenv(keyVar, madeUpValue)
	a := &Accounts{Env: keyVar}
	if got := a.Classes(); !slices.Equal(got, []spec.Class{"apikey:ACME_MODEL_KEY"}) {
		t.Errorf("set: Classes = %v", got)
	}
	if q, err := a.Reading("apikey:ACME_MODEL_KEY"); err != nil || q != (spec.Quota{None: true}) {
		t.Errorf("set: Reading = %+v, %v, want none", q, err)
	}
	if b, err := a.Basis("s1"); err != nil || b != (spec.Basis{Class: "apikey:ACME_MODEL_KEY", Units: "tokens"}) {
		t.Errorf("set: Basis = %+v, %v", b, err)
	}
	if q, err := a.Reading("subscription:a1"); !errors.Is(err, spec.ErrUnread) || q != (spec.Quota{}) {
		t.Errorf("another label: %+v, %v", q, err)
	}
	for _, v := range answers(a) {
		for _, s := range strs(v) {
			for i := 0; i+8 <= len(madeUpValue); i++ {
				if strings.Contains(s, madeUpValue[i:i+8]) {
					t.Errorf("%q holds bytes of the key's value (%q)", s, madeUpValue[i:i+8])
					break
				}
			}
		}
	}

	for name, lookup := range map[string]func(string) (string, bool){
		"unset": func(string) (string, bool) { return "", false },
		"empty": func(string) (string, bool) { return "", true },
	} {
		a := &Accounts{Env: keyVar, Lookup: lookup}
		if got := a.Classes(); len(got) != 0 {
			t.Errorf("%s: Classes = %v, want none", name, got)
		}
		q, qerr := a.Reading("apikey:ACME_MODEL_KEY")
		b, berr := a.Basis("s1")
		for _, err := range []error{qerr, berr} {
			if !errors.Is(err, spec.ErrUnread) || !strings.Contains(err.Error(), keyVar+" is not set") {
				t.Errorf("%s: %v, want unread naming %s", name, err, keyVar)
			}
		}
		if q != (spec.Quota{}) || b != (spec.Basis{}) {
			t.Errorf("%s: %+v %+v beside unread", name, q, b)
		}
	}
}

// A reader that names no variable has no class, and reads nothing as none.
//
// What it costs when this fails: apikey: with no name is counted as a key
// that is there.
func TestAReaderWithNoVariableHasNoClass(t *testing.T) {
	a := &Accounts{Lookup: func(string) (string, bool) { return "anything", true }}
	if got := a.Classes(); len(got) != 0 {
		t.Errorf("Classes = %v", got)
	}
	if _, err := a.Reading("apikey:"); !errors.Is(err, spec.ErrUnread) {
		t.Errorf("Reading = %v", err)
	}
	if _, err := a.Basis("s1"); !errors.Is(err, spec.ErrUnread) || !strings.Contains(err.Error(), "names no variable") {
		t.Errorf("Basis = %v", err)
	}
}
