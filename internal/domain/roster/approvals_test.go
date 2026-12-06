package roster

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster/internal/version"
	"github.com/birdtable/skein/internal/facts/roster/read"
)

// check reads levels.<name>.approvals as true or false, a level that
// leaves it out has approvals off, and a value of another shape is a
// finding; the key table lists it as proposed with its default, false; and
// plan says "approvals off" until a level with approvals on governs an
// agent, then names each agent it governs.
//
// What it costs when this fails: a developer who never asked for approvals
// meets a key and an identity step (ruling 56), or a roster that turned
// them on is told they are off.
func TestApprovalsKey(t *testing.T) {
	t.Parallel()
	src := []byte("[levels.reviewed]\napprove = [\"hub\"]\napprovals = true\n\n[levels.trusted]\napprove = [\"hub\"]\n\n[levels.broken]\napprovals = \"yes\"\n")
	levels, finds, err := read.Levels("skein.toml", src)
	if err != nil {
		t.Fatal(err)
	}
	on := map[string]bool{}
	for _, l := range levels {
		on[l.Name] = l.Approvals
	}
	if !on["reviewed"] || on["trusted"] != DefaultApprovals || on["broken"] {
		t.Errorf("approvals read as %v, want reviewed on and the others off", on)
	}
	if len(finds) != 1 || finds[0].Key != read.KeyApprovals || finds[0].At.Line != 9 {
		t.Errorf("findings %v, want approvals at line 9 alone", finds)
	}

	row := approvalsRow()
	if !slices.Contains(ProposedKeys(), row) || row.Default != "false" || !row.Proposed || row.Type != "bool" {
		t.Errorf("the key table's row %+v, want a proposed bool defaulting to false", row)
	}

	autonomy := map[string]string{"hub": "trusted", "builder-2": "reviewed", "builder-1": "reviewed", "e2e": ""}
	if got := ApprovalsLine(Governed(map[string]bool{}, autonomy)); got != "approvals off" {
		t.Errorf("by default plan says %q, want approvals off", got)
	}
	if got := ApprovalsLine(Governed(map[string]bool{"trusted": false}, autonomy)); got != "approvals off" {
		t.Errorf("with every level off plan says %q, want approvals off", got)
	}
	if got := ApprovalsLine(Governed(on, autonomy)); got != "approvals on for builder-1, builder-2" {
		t.Errorf("with reviewed on plan says %q", got)
	}
}

// The key is in the effective config the version hashes, written false as
// well as true, so turning approvals on is a new version and the same
// setting is the same version; the config handed in is left as it was.
//
// What it costs when this fails: a fleet that turned approvals on records
// the version it had before, and a before-and-after comparison sees no
// change.
func TestApprovalsInVersion(t *testing.T) {
	t.Parallel()
	cfg := map[string]any{"kind": "builder", "model": "opus"}
	in := func(on bool) version.Inputs {
		return version.Inputs{Config: WithApprovals(cfg, on), Runtime: version.Runtime{Name: "claude", Version: "2.1.0"}}
	}
	off, onID := version.ID(in(false)), version.ID(in(true))
	if off == onID {
		t.Errorf("turning approvals on kept the version %s", off)
	}
	if again := version.ID(in(false)); again != off {
		t.Errorf("approvals off twice: %s, then %s", off, again)
	}
	if bare := version.ID(version.Inputs{Config: cfg, Runtime: version.Runtime{Name: "claude", Version: "2.1.0"}}); bare == off {
		t.Error("the key written false hashes as a config without it: it is not in the hash")
	}
	if _, ok := cfg[ApprovalsConfigKey]; ok || len(cfg) != 2 {
		t.Errorf("WithApprovals changed the config it was handed: %v", cfg)
	}
}
