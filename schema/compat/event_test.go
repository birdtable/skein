package compat

import (
	"strings"
	"testing"
)

// envelope is a made-up version 1 of the event envelope's schema, after
// 002 D11's keys, which every case of TestEvent changes. The real one is
// the generator's, once it writes it.
const envelope = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "one line of the spool",
  "type": "object",
  "required": ["v", "id", "ts", "kind", "src"],
  "properties": {
    "v": {"const": 1},
    "id": {"type": "string", "minLength": 26, "maxLength": 26},
    "ts": {"type": "string", "format": "date-time"},
    "agent": {"type": ["string", "null"]},
    "session": {"type": "string"},
    "proc": {"type": ["object", "null"], "properties": {"pid": {"type": "integer", "minimum": 1}}},
    "kind": {"enum": ["session.start", "session.end", "turn.start", "turn.end", "native"]},
    "src": {"enum": ["hook", "record", "transcript", "launcher", "reconcile"]},
    "native": {"type": "string"},
    "data": {"type": "object"}
  }
}`

// #2763: Event classes a change to the event envelope as JSONSchema
// classes any schema's: a key removed, retyped or made required breaks,
// a new optional key adds. A kind added is additive, since a reader keeps
// a kind it does not know as native (D11); one removed breaks.
//
// What it costs when this fails: the freeze passes an envelope that an
// older reader of the spool misreads, or holds back one that only adds.
func TestEvent(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		edit []string
		want []string // each change as Change.String says it
	}{
		{"the same", nil, nil},
		{"a key removed", []string{`"session": {"type": "string"},`, ``},
			[]string{`breaking /properties/session: removed ({"type":"string"} -> none)`}},
		{"a key retyped", []string{`"native": {"type": "string"}`, `"native": {"type": "object"}`},
			[]string{`breaking /properties/native/type: retyped ("string" -> "object")`}},
		{"a key made required", []string{`"src"]`, `"src", "session"]`},
			[]string{`breaking /required: required (none -> "session")`}},
		{"a new optional key", []string{`"session": {"type": "string"},`, `"session": {"type": "string"}, "step": {"type": "string"},`},
			[]string{`additive /properties/step: added (none -> {"type":"string"})`}},
		{"v bumped", []string{`"v": {"const": 1}`, `"v": {"const": 2}`},
			[]string{`breaking /properties/v/const: tightened (1 -> 2)`}},
		{"a kind added", []string{`"turn.end", "native"`, `"turn.end", "turn.error", "native"`},
			[]string{`additive /properties/kind/enum: kind added, read as native by an older reader (none -> "turn.error")`}},
		{"a kind removed", []string{`"turn.end", "native"`, `"native"`},
			[]string{`breaking /properties/kind/enum: enum value removed ("turn.end" -> none)`}},
		{"a value added to another closed list", []string{`"reconcile"]`, `"reconcile", "wrapper"]`},
			[]string{`breaking /properties/src/enum: enum value added (none -> "wrapper")`}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			next := envelope
			if c.edit != nil {
				if !strings.Contains(next, c.edit[0]) {
					t.Fatalf("the envelope holds no %q", c.edit[0])
				}
				next = strings.Replace(next, c.edit[0], c.edit[1], 1)
			}
			v, err := Event([]byte(envelope), []byte(next))
			if err != nil {
				t.Fatal(err)
			}
			if got, want := v.String(), strings.Join(c.want, "\n"); got != want && (want != "" || got != "no change") {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
			if wantBreaking := strings.Contains("\n"+strings.Join(c.want, "\n"), "\nbreaking"); v.Breaking() != wantBreaking {
				t.Errorf("Breaking() is %v", v.Breaking())
			}
		})
	}
}

// A side that is not a schema is refused, naming the envelope and the side.
func TestEventRefusesWhatIsNotASchema(t *testing.T) {
	t.Parallel()
	_, err := Event([]byte(envelope), []byte(`{"type":`))
	if err == nil || !strings.Contains(err.Error(), "the event envelope: the new schema") {
		t.Errorf("%v", err)
	}
}
