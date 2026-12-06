package repo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// shapesFile is #2664's fixture set: one made-up value of each secret shape,
// which .gitleaks.toml passes by this path alone.
const shapesFile = "internal/kernel/redact/fixtures/shapes.json"

// #2664: the pinned gitleaks, with the repo's own config, finds each of the
// fixture set's made-up values under the gitleaks rule id it lists, when the
// value is in any file but the fixture set; and passes the fixture set at its
// own path. A failure names the fixture by its rule, never its value.
//
// What it costs when this fails: a fixture stands for a shape gitleaks no
// longer takes, so a test of the secrets check passes a value make secrets
// would let through; or the allow entry is gone and every push reds on the
// fixtures, or it is wide and passes a real secret beside them.
func TestGitleaksFindsEachFixtureShape(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join(root(t), shapesFile))
	if err != nil {
		t.Fatal(err)
	}
	var set struct {
		Shapes []struct{ Rule, Gitleaks, Value string }
	}
	if err := json.Unmarshal(b, &set); err != nil {
		t.Fatal(err)
	}
	if len(set.Shapes) == 0 {
		t.Fatal(shapesFile + " holds no shapes")
	}
	loose := isolate.TempDir(t)
	for _, s := range set.Shapes {
		if err := os.WriteFile(filepath.Join(loose, s.Rule+".txt"), []byte(s.Value+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	found := scan(t, loose)
	for _, s := range set.Shapes {
		if !slices.Contains(found[s.Rule+".txt"], s.Gitleaks) {
			t.Errorf("%s: gitleaks did not find it as %s: found %v", s.Rule, s.Gitleaks, found[s.Rule+".txt"])
		}
	}

	tree := isolate.TempDir(t)
	at := filepath.Join(tree, filepath.FromSlash(shapesFile))
	if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := scan(t, tree); len(got) != 0 {
		t.Errorf("%s at its own path: gitleaks found %v, want it passed", shapesFile, got)
	}
}

// scan runs the pinned gitleaks over dir with the repo's config, from inside
// dir as make secrets runs it over the tree, and is each file's rule ids, by
// the file's base name.
func scan(t *testing.T, dir string) map[string][]string {
	t.Helper()
	report := filepath.Join(isolate.TempDir(t), "report.json")
	if out, code := isolate.Exec(t, dir, hostFreeEnv(), "", gitleaks(t), "dir", "--no-banner", "--exit-code", "0",
		"--config", filepath.Join(root(t), ".gitleaks.toml"), "--report-format", "json", "--report-path", report, "."); code != 0 {
		t.Fatalf("gitleaks dir: exit %d\n%s", code, out)
	}
	rb, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	var findings []struct{ RuleID, File string }
	if err := json.Unmarshal(rb, &findings); err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, f := range findings {
		got[filepath.Base(f.File)] = append(got[filepath.Base(f.File)], f.RuleID)
	}
	return got
}
