package spec

import (
	"testing"
	"time"
)

// One binding read twice is the same one, its time held to the microsecond
// and its pid by value; a turn more, another pid or none is another.
//
// What it costs when this fails: every start is refused over a binding that
// never moved, or one that did move is written over.
func TestSameBindingIsTheRecordsOwnEquality(t *testing.T) {
	t.Parallel()
	pid, same, other := 42, 42, 43
	at := time.Date(2026, 12, 9, 8, 0, 0, 1500, time.UTC)
	b := Binding{Schema: 2, Project: "acme", Agent: "hub", SessionID: "s-1", PID: &pid, At: at, Step: 3}
	with := func(change func(*Binding)) *Binding {
		c := b
		change(&c)
		return &c
	}
	for name, c := range map[string]struct {
		b    *Binding
		want bool
	}{
		"itself":             {&b, true},
		"another pointer":    {with(func(c *Binding) { c.PID = &same }), true},
		"to the microsecond": {with(func(c *Binding) { c.At = at.Truncate(time.Microsecond).In(time.FixedZone("", 3600)) }), true},
		"another schema":     {with(func(c *Binding) { c.Schema = 1 }), true},
		"another pid":        {with(func(c *Binding) { c.PID = &other }), false},
		"no pid":             {with(func(c *Binding) { c.PID = nil }), false},
		"a turn more":        {with(func(c *Binding) { c.Step++ }), false},
		"another session":    {with(func(c *Binding) { c.SessionID = "s-2" }), false},
		"none":               {nil, false},
	} {
		if got := SameBinding(&b, c.b); got != c.want {
			t.Errorf("%s: the same is %v, want %v", name, got, c.want)
		}
		if got := SameBinding(c.b, &b); got != c.want {
			t.Errorf("%s, turned round: the same is %v, want %v", name, got, c.want)
		}
	}
	if !SameBinding(nil, nil) {
		t.Error("no binding is not the same as no binding")
	}
}
