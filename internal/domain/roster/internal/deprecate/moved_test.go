package deprecate

import "testing"

// The table holds the five keys moved into the runtime's block, each told
// with where it went, and a key that never moved is none of the table's.
//
// What it costs when this fails: a refusal of an old key names no place to
// write it.
func TestEachMovedKeyHasItsPlace(t *testing.T) {
	t.Parallel()
	want := []string{"permission_mode", "cross_session_inbound", "remote_control", "chrome", "plugins"}
	keys := 0
	for _, m := range Moved {
		if m.Runtime {
			keys++
		}
	}
	if keys != len(want) {
		t.Errorf("the table holds %d moved runtime keys, want %d", keys, len(want))
	}
	for _, key := range want {
		m, ok := Lookup(key)
		if !ok || m.Place("acme") != "[runtime.acme] "+key || m.Refusal("x") != "" {
			t.Errorf("%s: %+v %v", key, m, ok)
		}
	}
	if _, ok := Lookup("model"); ok {
		t.Error("model never moved")
	}
}

// [phases.<name>] moved whole to [states.<name>]: its row is a table's, and
// its refusal names both tables with the name the roster gave them.
//
// What it costs when this fails: a roster's [phases.build] is refused with
// no word of where its rules go, or read beside [states.build].
func TestAMovedTableNamesItsNewTable(t *testing.T) {
	t.Parallel()
	m, ok := Lookup("phases")
	if !ok || !m.Table {
		t.Fatalf("phases: %+v %v, want a moved table", m, ok)
	}
	if got, want := m.Refusal("build"), "[phases.build] is now [states.build]"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// The old [gate] keys moved to [rules.irreversible]: each row names the key
// to write.
//
// What it costs when this fails: a roster's [gate] commands is refused with
// no word of where its gated lines go.
func TestTheGateKeysNameTheirNewKeys(t *testing.T) {
	t.Parallel()
	for key, now := range map[string]string{"gate.commands": "[rules.irreversible] tags", "gate.allow_paths": "[rules.irreversible] allow_paths"} {
		m, ok := Lookup(key)
		if !ok || m.Runtime || m.Table || m.Place("acme") != now {
			t.Errorf("%s: %+v %v, want %s", key, m, ok, now)
		}
	}
}
