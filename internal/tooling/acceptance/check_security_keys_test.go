package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// A misspelt key in the security class (deny here; allow, scope, rules.*
// and protected_paths with it) is refused, because a guard silently off is
// the dangerous failure. A misspelt key outside it (model here) is a
// warning, and check goes on. Both name the key they likely meant. Each
// roster in testdata is checked beside its control, the same file with the
// key spelt right, which check passes, so the refusal is the typo's alone.
//
// What it costs when this fails: a typo in deny starts an agent with its
// denies off, or a typo in model stops a start as hard as one in deny.
func TestCheckSecurityKeys(t *testing.T) {
	t.Parallel()
	cases := []struct {
		roster, typo, key string
		refused           bool // the key is in the security class
	}{
		{"typo-deny", "denny", "deny", true},
		{"typo-model", "modle", "model", false}, //nolint:misspell // the misspelling is the case
	}
	for _, c := range cases {
		t.Run(c.roster, func(t *testing.T) {
			t.Parallel()
			b, err := os.ReadFile(filepath.Join("testdata", c.roster, "skein.toml"))
			if err != nil {
				t.Fatal(err)
			}
			typo, right := checkRoster(t, string(b)), checkRoster(t, strings.Replace(string(b), c.typo+" =", c.key+" =", 1))
			if right.Code != 0 {
				t.Fatalf("check with %s spelt right: exit %d, want 0: the control is not clean:\n%s", c.key, right.Code, right.Out())
			}
			hint := "Did you mean " + c.key + "?"
			if !strings.Contains(typo.Out(), c.typo) || !strings.Contains(typo.Out(), hint) {
				t.Errorf("check with %s: no %q naming it:\n%s", c.typo, hint, typo.Out())
			}
			switch {
			case c.refused && typo.Code != ending.Code(ending.Failed):
				t.Errorf("check with %s: exit %d, want %d, refused: a misspelt %s leaves a guard off:\n%s", c.typo, typo.Code, ending.Code(ending.Failed), c.key, typo.Out())
			case !c.refused && typo.Code != 0:
				t.Errorf("check with %s: exit %d, want 0, a warning: %s guards nothing:\n%s", c.typo, typo.Code, c.key, typo.Out())
			}
		})
	}
}

// checkRoster runs skein fleet check over roster, written to a temp folder, on a
// machine of its own.
func checkRoster(t *testing.T, roster string) clitest.Result {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "skein.toml")
	if err := os.WriteFile(p, []byte(roster), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"XDG_CONFIG_HOME": t.TempDir(), "XDG_STATE_HOME": t.TempDir(), "XDG_DATA_HOME": t.TempDir()}
	return clitest.Run(t, env, "fleet", "check", "--file", p)
}
