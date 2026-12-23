package rostertree

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Whatever a kind's file or an agent's file holds, Load returns a tree or
// an error, never panics, and a tree it returns resolves every agent and
// every kind.
//
// What it costs when this fails: check panics on a typo, or config show
// fails on a tree check passed.
func FuzzLoad(f *testing.F) {
	for _, p := range []string{"kinds/builder.toml", "kinds/reviewer.toml", "agents/web-builder.toml"} {
		b, err := os.ReadFile(filepath.Join(fixtures.Project("acme"), p))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b, []byte("model = \"opus\"\n"))
	}
	f.Add([]byte("context = 2e9\nmcp = [1]\n"), []byte("max = 1\n"))
	f.Add([]byte("context_max = 100_000\ncontext = 1_000_000\n"), []byte("mcp_deny = [\"a\"]\nmcp = [\"a\"]\n"))
	f.Fuzz(func(t *testing.T, kind, agent []byte) {
		dir := isolate.TempDir(t)
		for name, body := range map[string][]byte{"skein.toml": []byte(roster), "kinds/builder.toml": kind, "agents/builder-2.toml": agent, "kinds/orchestrator.md": []byte("x")} {
			p := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, body, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		tr, err := Load(Paths{Roster: filepath.Join(dir, "skein.toml")})
		if err != nil {
			return
		}
		for _, n := range append(tr.Agents(), tr.Kinds()...) {
			e, err := tr.Resolve(n)
			if err != nil {
				t.Fatal(err)
			}
			if e.ContextMax > 0 && e.Context > e.ContextMax {
				t.Fatalf("%s: context %d above its ceiling %d", n, e.Context, e.ContextMax)
			}
		}
		_ = tr.Warnings()
	})
}

// Whatever machine.toml holds, Load returns a tree or an error, and never
// panics.
func FuzzMachine(f *testing.F) {
	b, err := os.ReadFile(fixtures.Machine())
	if err != nil {
		f.Fatal(err)
	}
	f.Add(b)
	f.Add([]byte("[memory]\nswap_used = \"lots\"\n[jobs.x]\nslots = -1\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		dir := isolate.TempDir(t)
		if err := os.WriteFile(filepath.Join(dir, "skein.toml"), []byte(roster), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, "kinds"), 0o700); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"builder", "orchestrator"} {
			if err := os.WriteFile(filepath.Join(dir, "kinds", k+".md"), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "machine.toml"), b, 0o600); err != nil {
			t.Fatal(err)
		}
		tr, err := Load(Paths{Roster: filepath.Join(dir, "skein.toml"), Machine: filepath.Join(dir, "machine.toml")})
		if err != nil {
			return
		}
		if e, err := tr.Resolve("hub"); err != nil || e.Limits.Cap > 4 {
			t.Fatalf("hub: %+v %v", e.Limits, err)
		}
	})
}
