package claude

import (
	"os"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/permission"
)

const permissionGolden = "testdata/permission.golden"

// The settings file holds Edit, Write and a Bash redirect deny for each
// protected path, beside the agent's own deny, as the golden holds it; the
// mode is a flag; with the hook not registered CannotHold names every
// closed guard, the irreversible gate first, and with it only what Claude
// lacks. SKEIN_GOLDEN=write rewrites the golden.
//
// What it costs when this fails: a crashed or missing hook lets an agent
// write skein's folder or the hooks, or a launch says its gate holds when
// nothing is there to hold it.
func TestPermission(t *testing.T) {
	t.Parallel()
	p := Permit{Protected: []string{"skein/**", "hooks/**", "secrets/token.env"}}
	g, err := p.Permission(Bypass, []string{"Bash(make check)"}, []string{"Bash(rm -rf:*)"})
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(permissionGolden, g.Settings, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(permissionGolden)
	if err != nil {
		t.Fatal(err)
	}
	if string(g.Settings) != string(want) {
		t.Errorf("the settings differ from %s:\n%s\nwant:\n%s", permissionGolden, g.Settings, want)
	}
	if !slices.Equal(g.Flags, []string{"--permission-mode", Bypass}) {
		t.Errorf("flags: %v", g.Flags)
	}
	if !slices.Equal(g.CannotHold, permission.Closed()) || g.CannotHold[0] != spec.CapGuardClosed {
		t.Errorf("no hook: cannotHold %v, want %v", g.CannotHold, permission.Closed())
	}

	p.Hook = true
	g, err = p.Permission("", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Flags) != 0 || slices.Contains(g.CannotHold, spec.CapGuardClosed) {
		t.Errorf("with the hook: flags %v, cannotHold %v", g.Flags, g.CannotHold)
	}
}
