package compat

import (
	"strings"
	"testing"
)

// base is the old version every case changes: a ledger line, as a schema
// of it might read.
const base = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "a ledger line",
  "type": "object",
  "required": ["project", "action"],
  "properties": {
    "project": {"type": "string", "minLength": 1, "maxLength": 64},
    "action": {"enum": ["started", "stopped", "queued"]},
    "agent": {"type": "string"},
    "seq": {"type": "integer", "minimum": 1},
    "kind": {"anyOf": [{"enum": ["sent", "held"]}, {"type": "string"}]},
    "tags": {"type": "array", "items": {"type": "string"}, "maxItems": 8}
  },
  "additionalProperties": true,
  "$defs": {"hash": {"type": "string", "pattern": "^[0-9a-f]{64}$"}}
}`

// edit is base with each old text in turn replaced by the new one after it.
func edit(t *testing.T, pairs ...string) string {
	t.Helper()
	s := base
	for i := 0; i+1 < len(pairs); i += 2 {
		if !strings.Contains(s, pairs[i]) {
			t.Fatalf("the base holds no %q", pairs[i])
		}
		s = strings.Replace(s, pairs[i], pairs[i+1], 1)
	}
	return s
}

// #2761: JSONSchema classes each difference between two versions of a JSON
// Schema for whoever holds the old one, at the JSON pointer of the keyword:
// a property removed or retyped, one made required, an enum value taken
// from a closed list, a bound tightened are breaking; a new optional
// property, a wider bound and a new value in an open list are additive.
//
// What it costs when this fails: the freeze passes a change that fails
// every document or reader of the version before it, or holds back one
// that only adds.
func TestJSONSchema(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, new string
		want      []string // each change as Change.String says it
	}{
		{"the same", base, nil},
		{"an annotation only", edit(t, `"title": "a ledger line"`, `"title": "one line of the ledger"`), nil},
		{"a property removed", edit(t, `"agent": {"type": "string"},`, ``),
			[]string{`breaking /properties/agent: removed ({"type":"string"} -> none)`}},
		{"a property retyped", edit(t, `"agent": {"type": "string"}`, `"agent": {"type": "integer"}`),
			[]string{`breaking /properties/agent/type: retyped ("string" -> "integer")`}},
		{"a type widened", edit(t, `"seq": {"type": "integer"`, `"seq": {"type": "number"`),
			[]string{`additive /properties/seq/type: type widened ("integer" -> "number")`}},
		{"an old property made required", edit(t, `"required": ["project", "action"]`, `"required": ["project", "action", "agent"]`),
			[]string{`breaking /required: required (none -> "agent")`}},
		{"a required property made optional", edit(t, `"required": ["project", "action"]`, `"required": ["project"]`),
			[]string{`additive /required: optional ("action" -> none)`}},
		{"a new optional property", edit(t, `"agent": {"type": "string"},`, `"agent": {"type": "string"}, "machine": {"type": "string"},`),
			[]string{`additive /properties/machine: added (none -> {"type":"string"})`}},
		{"a new required property", edit(t, `"agent": {"type": "string"},`, `"agent": {"type": "string"}, "machine": {"type": "string"},`,
			`"required": ["project", "action"]`, `"required": ["project", "action", "machine"]`),
			[]string{`breaking /properties/machine: added, required (none -> {"type":"string"})`}},
		{"an enum value removed from a closed list", edit(t, `["started", "stopped", "queued"]`, `["started", "stopped"]`),
			[]string{`breaking /properties/action/enum: enum value removed ("queued" -> none)`}},
		{"an enum value added to a closed list", edit(t, `["started", "stopped", "queued"]`, `["started", "stopped", "queued", "parked"]`),
			[]string{`breaking /properties/action/enum: enum value added (none -> "parked")`}},
		{"an enum value added to an open list", edit(t, `["sent", "held"]`, `["sent", "held", "dropped"]`),
			[]string{`additive /properties/kind/anyOf/0/enum: enum value added (none -> "dropped")`}},
		{"a lower bound tightened", edit(t, `"minimum": 1`, `"minimum": 2`),
			[]string{`breaking /properties/seq/minimum: tightened (1 -> 2)`}},
		{"an upper bound widened", edit(t, `"maxLength": 64`, `"maxLength": 128`),
			[]string{`additive /properties/project/maxLength: widened (64 -> 128)`}},
		{"an upper bound tightened", edit(t, `"maxItems": 8`, `"maxItems": 4`),
			[]string{`breaking /properties/tags/maxItems: tightened (8 -> 4)`}},
		{"a bound added", edit(t, `"agent": {"type": "string"}`, `"agent": {"type": "string", "maxLength": 40}`),
			[]string{`breaking /properties/agent/maxLength: tightened (none -> 40)`}},
		{"a bound dropped", edit(t, `"minLength": 1, `, ``),
			[]string{`additive /properties/project/minLength: loosened (1 -> none)`}},
		{"an items schema retyped", edit(t, `"items": {"type": "string"}`, `"items": {"type": "integer"}`),
			[]string{`breaking /properties/tags/items/type: retyped ("string" -> "integer")`}},
		{"additional properties closed", edit(t, `"additionalProperties": true`, `"additionalProperties": false`),
			[]string{`breaking /additionalProperties: tightened (true -> false)`}},
		{"a pattern changed in a definition", edit(t, `{64}$`, `{40}$`),
			[]string{`breaking /$defs/hash/pattern: tightened ("^[0-9a-f]{64}$" -> "^[0-9a-f]{40}$")`}},
		{"a key that needs escaping", edit(t, `"agent": {"type": "string"},`, `"a/b~c": {"type": "string"},`),
			[]string{`breaking /properties/agent: removed ({"type":"string"} -> none)`, `additive /properties/a~1b~0c: added (none -> {"type":"string"})`}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			v, err := JSONSchema([]byte(base), []byte(c.new))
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
			if wantBreaking := strings.HasPrefix(strings.Join(c.want, "\n"), "breaking") || strings.Contains(strings.Join(c.want, "\n"), "\nbreaking"); v.Breaking() != wantBreaking {
				t.Errorf("Breaking() is %v", v.Breaking())
			}
		})
	}
}

// A document that is not a schema is refused, naming which side it is.
func TestJSONSchemaRefusesWhatIsNotASchema(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ old, new, side string }{
		{`[1]`, base, "the old schema"},
		{base, `{"type":`, "the new schema"},
	} {
		if _, err := JSONSchema([]byte(c.old), []byte(c.new)); err == nil || !strings.Contains(err.Error(), c.side) {
			t.Errorf("%s: %v", c.side, err)
		}
	}
}
