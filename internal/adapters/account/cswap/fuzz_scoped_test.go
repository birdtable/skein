package cswap

import (
	"encoding/json"
	"testing"
)

// FuzzScoped: whatever lastGood's scoped list holds, readScoped never panics,
// reads a list or says why it could not, never both, and every window it
// reads has a name.
func FuzzScoped(f *testing.F) {
	f.Add([]byte(`[{"name": "fable", "pct": 99.0, "resets_at": "2026-11-06T08:00:00+00:00"}]`))
	f.Add([]byte(`[]`))
	f.Add([]byte(`null`))
	f.Add([]byte(`{"name": "fable"}`))
	f.Add([]byte(`[{"pct": 1e308}, {"name": ""}]`))
	f.Add([]byte(`[{"name": "x", "pct": "99", "resets_at": 7}]`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		got, why := readScoped(json.RawMessage(raw))
		if why != "" && got != nil {
			t.Fatalf("read %+v and unread %q", got, why)
		}
		for _, s := range got {
			if s.Name == "" {
				t.Fatalf("a window with no name: %+v", s)
			}
		}
	})
}
