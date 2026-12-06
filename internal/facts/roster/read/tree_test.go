package read

import (
	"strings"
	"testing"
)

// #3535: Tree reads a roster whole, keys no schema holds included, and a
// broken file is an error naming it and its line (A-17's go-toml/v2, where an
// array of tables is a []any of maps).
func TestTreeReadsARosterWhole(t *testing.T) {
	t.Parallel()
	tr, err := Tree("skein.toml", []byte("project = \"acme\"\n[r7]\nwords = [\"box\"]\n[[agent]]\nrepo = \"acme/web\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	agents, _ := tr["agent"].([]any)
	first, _ := func() (map[string]any, bool) {
		if len(agents) == 0 {
			return nil, false
		}
		m, ok := agents[0].(map[string]any)
		return m, ok
	}()
	if tr["project"] != "acme" || tr["r7"].(map[string]any)["words"].([]any)[0] != "box" || first["repo"] != "acme/web" {
		t.Errorf("Tree read %v", tr)
	}
	if _, err := Tree("skein.toml", []byte("project = \"acme\"\nteam = ")); err == nil || !strings.HasPrefix(err.Error(), "skein.toml:2: ") {
		t.Errorf("a broken roster read as %v, want an error at skein.toml:2", err)
	}
}
