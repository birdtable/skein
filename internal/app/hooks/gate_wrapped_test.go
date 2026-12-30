package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// deniedWorld is builder-2's guards in a phase that holds nothing, its kind denying rules.
func deniedWorld(t *testing.T, rules ...string) *guardWorld {
	t.Helper()
	w := newGuardWorld(t, "builder-2", `{"phase":"building","since":"2026-10-21","decision":"acme-11"}`)
	dir := filepath.Join(isolate.TempDir(t), "acme")
	if err := os.CopyFS(dir, os.DirFS(filepath.Dir(fixtures.Roster("acme")))); err != nil {
		t.Fatal(err)
	}
	kind := filepath.Join(dir, "kinds", "builder.toml")
	old, err := os.ReadFile(kind)
	if err != nil {
		t.Fatal(err)
	}
	line := `deny = ["` + strings.Join(rules, `", "`) + "\"]\n"
	if err := os.WriteFile(kind, append([]byte(line), old...), 0o600); err != nil {
		t.Fatal(err)
	}
	tr, err := rostertree.Load(rostertree.Paths{Roster: filepath.Join(dir, "skein.toml"), Machine: fixtures.Machine()})
	if err != nil {
		t.Fatal(err)
	}
	w.d.Load = func(string) (*Project, error) { return &Project{Tree: tr}, nil }
	return w
}

// One bare deny refuses its command under every wrapper, and lets through a text that only
// mentions it.
//
// What it costs when this fails: a roster has to list every wrapper times every rule, and a
// denied command still runs under the one it left out.
func TestOneDenyHoldsItsCommandUnderEveryWrapper(t *testing.T) {
	t.Parallel()
	w := deniedWorld(t, "Bash(go vet *)", "Bash(rm -rf /*)")
	for _, line := range []string{
		"go vet ./...",
		"skein job a -- go vet ./...",
		"skein --fleet acme job a -- go vet ./...",
		"$SKEIN job a -- go vet ./...",
		"S=skein; $S job a -- go vet ./...",
		"sh -c 'go vet ./...'",
		"bash -lc 'go vet ./...'",
		"zsh -ic 'go vet ./...'",
		"env -u X A=b go vet ./...",
		"nice -n 5 go vet ./...",
		"nohup go vet ./...",
		"timeout 5 go vet ./...",
		"time go vet ./...",
		"command go vet ./...",
		"exec go vet ./...",
		"ls | xargs go vet",
		"echo 'go vet ./...' | bash",
		"skein job a -- bash <<'E'\ngo vet ./...\nE",
		"G=go; $G vet ./...",
		"C='go vet'; $C ./...",
		`C='go vet ./...'; bash -c "$C"`,
		"C='ls\ngo vet ./...'; bash -c \"$C\"",
		`C='go vet ./...'; echo "$C" | bash`,
	} {
		r := Gate(bashEvent(line), nil, w.d)
		if !strings.Contains(r.Deny, "the roster denies Bash(go vet *) (kinds/builder.toml:1 deny)") {
			t.Errorf("%q: %q", line, r.Deny)
		}
	}
	for _, line := range []string{
		"skein agent send hub 'do not run go vet ./...' --apply",
		`skein agent send hub "never echo 'go vet ./...' | bash" --apply`,
		"echo 'go vet ./...' | tee notes",
		"C='go vet ./...'; echo $C",
		"C='go vet ./...'; git commit -m \"$C\"",
		"G=go; $G test ./...",
		`C="it's go vet ./..."; $C`,
		"$C vet ./...",
		"read -r C < f; $C",
		"S=/work/x; rm -rf $S/y",
	} {
		if r := Gate(bashEvent(line), nil, w.d); r.Deny != "" {
			t.Errorf("%q is denied: %s", line, r.Deny)
		}
	}
}
