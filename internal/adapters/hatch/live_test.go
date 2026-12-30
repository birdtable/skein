//go:build live

package hatch

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
)

// TestArmRefusesAPushLive is the ticket's proof with a real hatch, run by
// hand under the live build tag, with LIVE_HATCH naming the hatch (go test
// never reaches the machine's): LIVE_HATCH=<hatch> go test -tags live -run
// TestArmRefusesAPushLive ./internal/adapters/hatch. It is: a repo whose .githooks/pre-push exits 1, plain shell and node
// (a package.json whose prepare sets the hooks path, never installed), cloned
// fresh. Armed, its push is refused by the hook; with core.hooksPath taken
// out, armed says it is not armed.
func TestArmRefusesAPushLive(t *testing.T) {
	live := os.Getenv("LIVE_HATCH")
	if live == "" {
		t.Fatal("LIVE_HATCH names no hatch: the live proof needs one")
	}
	t.Setenv(Var, live)
	// arm builds the hooks' hatch from the one on PATH where the ref holds none
	t.Setenv("PATH", filepath.Dir(live)+string(os.PathListSeparator)+os.Getenv("PATH"))
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	gate := "#!" + sh + "\necho gate red >&2\nexit 1\n"
	for _, tc := range []struct {
		name  string
		files map[string]string
	}{
		{"plain-shell", map[string]string{".githooks/pre-push": gate}},
		{"node", map[string]string{".githooks/pre-push": gate,
			"package.json": `{"name":"acme","scripts":{"prepare":"git config core.hooksPath .githooks"}}` + "\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, clone := context.Background(), freshClone(t, tc.files)
			const from = "refs/remotes/origin/main"
			if ok, _, err := (Armer{}).Armed(ctx, clone, ".githooks", from); ok || err != nil {
				t.Fatalf("a fresh clone reads armed: %v %v", ok, err)
			}
			if err := (Armer{}).Arm(ctx, clone, ".githooks", from); err != nil {
				t.Fatal(err)
			}
			if ok, why, err := (Armer{}).Armed(ctx, clone, ".githooks", from); !ok || err != nil {
				t.Fatalf("not armed after arm: %q %v", why, err)
			}
			git(t, clone, "checkout", "--quiet", "-b", "work")
			out, err := gitErr(clone, "push", "origin", "work")
			if err == nil || !strings.Contains(out, "gate red") {
				t.Fatalf("an armed clone pushed past its pre-push: %v\n%s", err, out)
			}
			git(t, clone, "config", "--unset", "core.hooksPath")
			if ok, why, err := (Armer{}).Armed(ctx, clone, ".githooks", from); ok || why == "" || err != nil {
				t.Fatalf("the setting taken out reads armed: %v %q %v", ok, why, err)
			}
		})
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := gitErr(dir, args...); err != nil {
		t.Fatalf("git %q: %v\n%s", args, err, out)
	}
}

// freshClone is a fresh clone of an origin whose main holds files.
func freshClone(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	origin, seed, clone := filepath.Join(root, "origin.git"), filepath.Join(root, "seed"), filepath.Join(root, "clone")
	git(t, root, "init", "--quiet", "--bare", "-b", "main", origin)
	git(t, root, "init", "--quiet", "-b", "main", seed)
	for p, body := range files {
		if err := os.MkdirAll(filepath.Join(seed, filepath.Dir(p)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(seed, p), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	git(t, seed, "add", ".")
	git(t, seed, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--quiet", "-m", "hooks")
	git(t, seed, "push", "--quiet", origin, "main")
	git(t, root, "clone", "--quiet", origin, clone)
	return clone
}

func gitErr(dir string, args ...string) (string, error) {
	c := exec.CommandContext(context.Background(), "git", args...)
	c.Dir = dir
	c.Env = testkit.Clean(os.Environ())
	out, err := c.CombinedOutput()
	return string(out), err
}
