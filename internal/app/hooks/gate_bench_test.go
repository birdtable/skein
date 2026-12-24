package hooks

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// longDenies is a kind's deny line of n rules, of the shapes a roster writes
// them in: a program's command, one open on a *, and one of skein's old names.
func longDenies(n int) string {
	rules := make([]string, 0, n)
	for i := range n {
		switch i % 4 {
		case 0:
			rules = append(rules, fmt.Sprintf("Bash(tool-%d push *)", i))
		case 1:
			rules = append(rules, fmt.Sprintf("Bash(*; tool-%d delete *)", i))
		case 2:
			rules = append(rules, fmt.Sprintf("Bash(tool-%d * --force*)", i))
		default:
			rules = append(rules, fmt.Sprintf("Bash(skein stop agent-%d*)", i))
		}
	}
	return `deny = ["` + strings.Join(rules, `", "`) + "\"]\n"
}

// BenchmarkAGuardedCallUnder1200Denies is the gate's answer to one Bash call
// of an agent with 1,200 deny rules, none of which holds it, on the kept
// roster: what each tool call of a fleet with long lists costs the Engine.
func BenchmarkAGuardedCallUnder1200Denies(b *testing.B) {
	w := newGuardWorld(b, "builder-2", `{"phase":"building","since":"2026-10-21","decision":"acme-11"}`)
	roster := filepath.Join(isolate.TempDir(b), "acme")
	if err := os.CopyFS(roster, os.DirFS(filepath.Dir(fixtures.Roster("acme")))); err != nil {
		b.Fatal(err)
	}
	kind := filepath.Join(roster, "kinds", "builder.toml")
	old, err := os.ReadFile(kind)
	if err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(kind, append([]byte(longDenies(1200)), old...), 0o600); err != nil {
		b.Fatal(err)
	}
	w.d.Load = func(string) (*Project, error) {
		tr, err := rostertree.LoadKept(rostertree.Paths{Roster: filepath.Join(roster, "skein.toml"), Machine: fixtures.Machine()})
		return &Project{Tree: tr}, err
	}
	w.d.Remote = func(context.Context, string) (string, error) { return "acme/shop", nil }
	in := bashEvent("cd /work/shop && go test ./internal/... 2>&1 | grep -v ok | tail -20")
	b.ReportAllocs()
	for b.Loop() {
		if r := Gate(in, nil, w.d); r.Deny != "" {
			b.Fatal(r.Deny)
		}
	}
}
