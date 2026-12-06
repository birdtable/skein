package roster

import (
	"testing"

	"github.com/birdtable/skein/internal/domain/roster/internal/version"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// TestRecordedHooksNone holds ruling 10: a run on a runtime with no hooks
// has a version whose hooks part reads none, and an id that differs from the
// same agent on a runtime that holds them.
func TestRecordedHooksNone(t *testing.T) {
	t.Parallel()
	// The recorded runtime declares status alone (its Caps); roster imports
	// no adapter, so the set is written out here.
	statusOnly := spec.CapabilitySet{spec.CapStatus: true}
	hooked := spec.CapabilitySet{spec.CapStatus: true, spec.CapGuardClosed: true}
	in := Inputs{
		Config: map[string]any{"agent": "builder-2"},
		Hooks:  []version.Hook{{Name: "PreToolUse", Digest: "d1", Mode: "block"}},
	}

	rec := in
	rec.Runtime = Runtime{Name: "recorded"}
	cl := in
	cl.Runtime = Runtime{Name: "claude", Version: "1.0"}

	rec, cl = ForCaps(rec, statusOnly), ForCaps(cl, hooked)

	var hooks []version.Part
	for _, p := range version.Parts(rec) {
		if p.Kind == version.KindHook {
			hooks = append(hooks, p)
		}
	}
	if len(hooks) != 1 || hooks[0] != (version.Part{Kind: version.KindHook}) {
		t.Fatalf("recorded hooks part = %+v, want the one empty part (none)", hooks)
	}
	if len(cl.Hooks) != 1 {
		t.Fatalf("a runtime with hooks lost them: %+v", cl.Hooks)
	}
	if VersionID(rec) == VersionID(cl) {
		t.Fatalf("recorded and claude share version id %s", VersionID(rec))
	}
	// Same runtime name, hooks the only difference: the none marker alone moves the id.
	same := in
	same.Runtime = Runtime{Name: "recorded"}
	if VersionID(ForCaps(same, statusOnly)) == VersionID(same) {
		t.Fatal("dropping the hooks left the id as it was")
	}
}
