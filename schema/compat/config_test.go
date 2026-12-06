package compat

import (
	"os"
	"strings"
	"testing"
)

func configFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// #2767: Config classes a change to a configuration table's JSON Schema,
// keys' classes included. A property's class is its x-skein-class: one that
// changes, to any other, is breaking; a property removed is breaking unless
// a new one carries x-skein-alias-of its name or the old one stays; a new
// optional property is additive; a class word outside the set is an error.
// The two documents in testdata hold one of each, and a table below changes
// the old one by a single edit.
//
// What it costs when this fails: a key moves from override to locked, or is
// dropped, and the freeze lets a roster that wrote it through; or a rename
// with an alias holds back a change that breaks no one.
func TestConfig(t *testing.T) {
	t.Parallel()
	old := configFile(t, "config_old.json")
	edit := func(pairs ...string) string {
		t.Helper()
		s := old
		for i := 0; i+1 < len(pairs); i += 2 {
			if !strings.Contains(s, pairs[i]) {
				t.Fatalf("the old document holds no %q", pairs[i])
			}
			s = strings.Replace(s, pairs[i], pairs[i+1], 1)
		}
		return s
	}
	cases := []struct {
		name, new string
		want      []string
	}{
		{"the same", old, nil},
		{"annotations only", edit(`"the guards table"`, `"guards"`), nil},
		{"override to strictest", edit(`"type": "string", "x-skein-class": "override"},
    "plain"`, `"type": "string", "x-skein-class": "strictest"},
    "plain"`),
			[]string{`breaking /properties/mode: class changed ("override" -> "strictest")`}},
		{"grant to accumulate", edit(`"x-skein-class": "grant"`, `"x-skein-class": "accumulate"`),
			[]string{`breaking /properties/allow: class changed ("grant" -> "accumulate")`}},
		{"deny to grant", edit(`"x-skein-class": "deny"`, `"x-skein-class": "grant"`),
			[]string{`breaking /properties/block: class changed ("deny" -> "grant")`}},
		{"a class added where there was none is an override", edit(`"plain": {"type": "string"}`, `"plain": {"type": "string", "x-skein-class": "override"}`), nil},
		{"a class given to a key with none", edit(`"plain": {"type": "string"}`, `"plain": {"type": "string", "x-skein-class": "locked"}`),
			[]string{`breaking /properties/plain: class changed ("override" -> "locked")`}},
		{"a class dropped from a strictest key", edit(`"minimum": 1, "x-skein-class": "strictest"`, `"minimum": 1`),
			[]string{`breaking /properties/cap: class changed ("strictest" -> "override")`}},
		{"a nested key's class changed", edit(`"limit": {"type": "integer", "x-skein-class": "strictest"}`, `"limit": {"type": "integer", "x-skein-class": "deny"}`),
			[]string{`breaking /properties/nested/properties/limit: class changed ("strictest" -> "deny")`}},
		{"a key removed", edit(`    "gone": {"type": "string", "x-skein-class": "override"},
`, ``),
			[]string{`breaking /properties/gone: removed ({"type":"string","x-skein-class":"override"} -> none)`}},
		{"a key renamed with an alias", edit(`"old_name": {"type": "string", "x-skein-class": "override"}`, `"new_name": {"type": "string", "x-skein-class": "override", "x-skein-alias-of": "old_name"}`),
			[]string{
				`additive /properties/new_name: added (none -> {"type":"string","x-skein-alias-of":"old_name","x-skein-class":"override"})`,
				`additive /properties/old_name: renamed ("/properties/old_name" -> "/properties/new_name")`,
			}},
		{"a key renamed with an alias and a new class", edit(`"old_name": {"type": "string", "x-skein-class": "override"}`, `"new_name": {"type": "string", "x-skein-class": "grant", "x-skein-alias-of": "old_name"}`),
			[]string{
				`additive /properties/new_name: added (none -> {"type":"string","x-skein-alias-of":"old_name","x-skein-class":"grant"})`,
				`breaking /properties/new_name: class changed ("override" -> "grant")`,
				`additive /properties/old_name: renamed ("/properties/old_name" -> "/properties/new_name")`,
			}},
		{"a key renamed with no alias", edit(`"old_name": {"type": "string", "x-skein-class": "override"}`, `"new_name": {"type": "string", "x-skein-class": "override"}`),
			[]string{
				`additive /properties/new_name: added (none -> {"type":"string","x-skein-class":"override"})`,
				`breaking /properties/old_name: removed ({"type":"string","x-skein-class":"override"} -> none)`,
			}},
		{"the old name kept beside an alias", edit(`"old_name": {"type": "string", "x-skein-class": "override"}`, `"old_name": {"type": "string", "x-skein-class": "override"}, "new_name": {"type": "string", "x-skein-class": "override", "x-skein-alias-of": "old_name"}`),
			[]string{`additive /properties/new_name: added (none -> {"type":"string","x-skein-alias-of":"old_name","x-skein-class":"override"})`}},
		{"a new optional key", edit(`"plain": {"type": "string"}`, `"plain": {"type": "string"}, "extra": {"type": "string", "x-skein-class": "locked"}`),
			[]string{`additive /properties/extra: added (none -> {"type":"string","x-skein-class":"locked"})`}},
		{"a key retyped, class kept", edit(`"mode": {"type": "string"`, `"mode": {"type": "integer"`),
			[]string{`breaking /properties/mode/type: retyped ("string" -> "integer")`}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			v, err := Config([]byte(old), []byte(c.new))
			if err != nil {
				t.Fatal(err)
			}
			if got, want := strings.Join(lines(v), "\n"), strings.Join(c.want, "\n"); got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
			if wantBreaking := strings.Contains("\n"+strings.Join(c.want, "\n"), "\nbreaking"); v.Breaking() != wantBreaking {
				t.Errorf("Breaking() is %v", v.Breaking())
			}
		})
	}

	t.Run("the two documents", func(t *testing.T) {
		t.Parallel()
		v, err := Config([]byte(old), []byte(configFile(t, "config_new.json")))
		if err != nil {
			t.Fatal(err)
		}
		want := []string{
			`additive /properties/extra: added (none -> {"type":"string","x-skein-class":"accumulate"})`,
			`breaking /properties/gone: removed ({"type":"string","x-skein-class":"override"} -> none)`,
			`breaking /properties/mode: class changed ("override" -> "locked")`,
			`breaking /properties/nested/properties/limit: class changed ("strictest" -> "override")`,
			`additive /properties/new_name: added (none -> {"type":"string","x-skein-alias-of":"old_name","x-skein-class":"override"})`,
			`additive /properties/old_name: renamed ("/properties/old_name" -> "/properties/new_name")`,
		}
		if got := strings.Join(lines(v), "\n"); got != strings.Join(want, "\n") {
			t.Errorf("got:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
		}
	})

	t.Run("a class word outside the set is an error", func(t *testing.T) {
		t.Parallel()
		for name, doc := range map[string]string{
			"a word that is none":         edit(`"x-skein-class": "grant"`, `"x-skein-class": "ceiling"`),
			"the legacy name":             edit(`"x-skein-class": "grant"`, `"x-skein-class": "Grant"`),
			"not a string":                edit(`"x-skein-class": "grant"`, `"x-skein-class": 3`),
			"an alias that is not a name": edit(`"plain": {"type": "string"}`, `"plain": {"type": "string", "x-skein-alias-of": 7}`),
		} {
			if v, err := Config([]byte(old), []byte(doc)); err == nil {
				t.Errorf("%s: a verdict, not an error: %s", name, v)
			}
			if v, err := Config([]byte(doc), []byte(old)); err == nil {
				t.Errorf("%s, in the old document: a verdict, not an error: %s", name, v)
			}
		}
	})

	t.Run("it is JSONSchema's verdict beside the classes", func(t *testing.T) {
		t.Parallel()
		doc := edit(`"minimum": 1,`, `"minimum": 5,`)
		v, err := Config([]byte(old), []byte(doc))
		if err != nil {
			t.Fatal(err)
		}
		base, err := JSONSchema([]byte(old), []byte(doc))
		if err != nil {
			t.Fatal(err)
		}
		if v.String() != base.String() || !v.Breaking() {
			t.Errorf("Config says\n%s\nJSONSchema says\n%s", v, base)
		}
	})
}
