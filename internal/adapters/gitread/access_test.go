package gitread

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// gitConfig sets git's config for this test alone, as the global config
// of a home of its own: gitrun reads the account's config from its home,
// and no GIT_CONFIG_ variable of this process.
func gitConfig(t *testing.T, kv ...string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // the home where a system names it so
	file := filepath.Join(home, ".gitconfig")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(kv); i += 2 {
		c := exec.Command("git", "config", "-f", file, kv[i], kv[i+1]) //nolint:noctx,gosec // the test's own config
		c.Env = testkit.Clean(os.Environ())
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git config %s: %v\n%s", kv[i], err, out)
		}
	}
}

// A-1, against real git and no network: github.com
// is a folder of this test's through git's own insteadOf. A repo that is
// there is reached; one that is not is no access in git's words; a remote
// that cannot be asked is unread. Where the login is set names the
// credential helper by its name alone: a helper written as a shell line,
// which may hold a token, is never printed (R6).
//
// What it costs when this fails: doctor says a repo is reached when it is
// not, a hundred starts wait at a clone, or a token in the operator's git
// config is printed in a finding.
func TestTheGitLoginIsReadWithoutAskingAnyoneOrPrintingWhatItHolds(t *testing.T) {
	// git's refusal names this folder in its first line, which is cut at
	// 200 bytes, so it is one with a name as short as can be had
	root, err := os.MkdirTemp("", "g")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", filepath.Join(root, "me", "acme"))
	gitConfig(t, "url."+filepath.ToSlash(root)+"/.insteadOf", "https://github.com/", "credential.helper", "osxkeychain")
	ctx := context.Background()

	a := LsRemote(ctx, "me/acme", "https://github.com/me/acme")
	if a.Got != spec.Yes || a.Check != "git" || a.Of != "me/acme" || a.Where != "the machine's git credential helper (osxkeychain) for github.com" {
		t.Errorf("a repo that is there: %+v", a)
	}
	a = LsRemote(ctx, "me/gone", "https://github.com/me/gone")
	said := strings.TrimPrefix(a.Detail, "ls-remote: ")
	if a.Got != spec.No || said == a.Detail || !strings.Contains(said, "/me/gone") || !strings.Contains(said, "does not appear to be a git repository") {
		t.Errorf("a repo that is not there: %+v", a)
	}
	a = LsRemote(ctx, "me/acme", "https://127.0.0.1:1/me/acme")
	if a.Got != spec.Unread || !strings.Contains(strings.ToLower(a.Detail), "connect") {
		t.Errorf("a remote that cannot be asked: %+v", a)
	}

	gitConfig(t, "credential.helper", "!f() { echo password=hunter2; }; f")
	if w := credentialWhere(ctx, "https://github.com/me/acme"); w != "the machine's git credential helper (a shell line) for github.com" || strings.Contains(w, "hunter2") {
		t.Errorf("a shell helper: %s", w)
	}
	gitConfig(t)
	if w := credentialWhere(ctx, "https://github.com/me/acme"); w != "no git credential helper is set for github.com (git config credential.helper)" {
		t.Errorf("no helper: %s", w)
	}
	if w := credentialWhere(ctx, "ssh://git@github.com/me/acme"); w != "the machine's ssh agent and keys" {
		t.Errorf("an ssh remote: %s", w)
	}
}
