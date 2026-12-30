package main

import (
	"strings"
	"testing"
)

// Test 28: the commit tier, as hooks/pre-commit runs it, is
// green for a clean commit and red for a staged conflict marker, a Go file
// gofmt would change, one it cannot parse and a secret, each by the member
// that holds it.
//
// What it costs when this fails: each of those reaches the push tier and is
// refused there, a round trip later, or a secret is in a commit at all.
func TestTheCommitTierRefusesEachPlantedRed(t *testing.T) {
	t.Parallel()
	marker := "a\n" + strings.Repeat("<", 7) + " HEAD\nb\n" + strings.Repeat("=", 7) + "\nc\n" + strings.Repeat(">", 7) + " theirs\n"
	cases := []struct{ name, path, body, red string }{
		{"the control: a clean commit", "x/x.go", "package x\n\nfunc X() {}\n", ""},
		{"a conflict marker", "merge.txt", marker, "markers"},
		{"a Go file gofmt would change", "x/y.go", "package x\nfunc  Y( ) {}\n", "fmt"},
		{"a Go file that does not parse", "x/y.go", "package x\n\nfunc Y( {\n", "fmt"},
		{"a secret", "conf.env", "api_key = \"" + strings.Repeat("q7Zp", 6) + "\"\n", "secrets-staged"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := newPlant(t, spec{
				members: member("markers", "pre-commit", 1, "") + member("fmt", "pre-commit", 2, "") + member("secrets-staged", "pre-commit", 2, ""),
				budgets: limit("markers", 30) + limit("fmt", 30) + limit("secrets-staged", 30) + limit("tier-pre-commit", 60),
				files:   map[string]string{".gitleaks.toml": read(t, ".gitleaks.toml"), "README.md": "acme\n"},
			})
			commitAll(t, p.dir, "the plant")
			write(t, p.dir, c.path, c.body)
			gitIn(t, p.dir, "add", "-A")
			out, code := p.run(t, nil, "tier-pre-commit", "LOAD=1000")
			if (code != 0) != (c.red != "") {
				t.Errorf("exit %d, want red %v\n%s", code, c.red != "", out)
			}
			for _, id := range []string{"markers", "fmt", "secrets-staged"} {
				if rc := strings.TrimSpace(p.result(id + ".rc")); rc == "" || (rc != "0") != (id == c.red) {
					t.Errorf("%s: exit %q, want red %v\n%s", id, rc, id == c.red, out)
				}
			}
		})
	}
}
