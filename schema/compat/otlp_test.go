package compat

import (
	"strings"
	"testing"
)

// #2763: OTLP is set containment on the names: each old name missing from
// the new list breaks, with its own change, and each new one adds. Order
// says nothing, and a rename is a removal and an addition.
//
// What it costs when this fails: the freeze passes a renamed attribute,
// and a customer's dashboard that queries the old name goes blank.
func TestOTLP(t *testing.T) {
	t.Parallel()
	old := []string{"skein.project", "skein.agent", "skein.session.id", "skein.tool.name"}
	cases := []struct {
		name string
		next []string
		want []string
	}{
		{"the same", old, nil},
		{"the same, in another order", []string{"skein.tool.name", "skein.session.id", "skein.agent", "skein.project"}, nil},
		{"a name added", append(append([]string{}, old...), "skein.run.id"),
			[]string{`additive /names/skein.run.id: added (none -> "skein.run.id")`}},
		{"a name removed", []string{"skein.project", "skein.agent", "skein.tool.name"},
			[]string{`breaking /names/skein.session.id: removed, so a query of it finds nothing ("skein.session.id" -> none)`}},
		{"two names removed, one change each", []string{"skein.project", "skein.agent"},
			[]string{
				`breaking /names/skein.session.id: removed, so a query of it finds nothing ("skein.session.id" -> none)`,
				`breaking /names/skein.tool.name: removed, so a query of it finds nothing ("skein.tool.name" -> none)`,
			}},
		{"a name renamed", []string{"skein.project", "skein.agent.name", "skein.session.id", "skein.tool.name"},
			[]string{
				`breaking /names/skein.agent: removed, so a query of it finds nothing ("skein.agent" -> none)`,
				`additive /names/skein.agent.name: added (none -> "skein.agent.name")`,
			}},
		{"a name with a slash", append(append([]string{}, old...), "skein.a/b"),
			[]string{`additive /names/skein.a~1b: added (none -> "skein.a/b")`}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			v, err := OTLP(old, c.next)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, ch := range v.Changes {
				got = append(got, ch.String())
			}
			if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
				t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(c.want, "\n"))
			}
			if wantBreaking := strings.Contains("\n"+strings.Join(c.want, "\n"), "\nbreaking"); v.Breaking() != wantBreaking {
				t.Errorf("Breaking() is %v", v.Breaking())
			}
		})
	}
}

// A list with an empty name or a name twice is refused, naming the side.
func TestOTLPRefusesABadList(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		old, next []string
		want      string
	}{
		{[]string{"a", ""}, []string{"a"}, "the old OTLP names: name 2 is empty"},
		{[]string{"a"}, []string{"a", "b", "a"}, "the new OTLP names: a is listed twice"},
	} {
		if _, err := OTLP(c.old, c.next); err == nil || err.Error() != c.want {
			t.Errorf("%v, want %q", err, c.want)
		}
	}
}
