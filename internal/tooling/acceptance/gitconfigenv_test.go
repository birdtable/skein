package acceptance

import (
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// A GIT_CONFIG_COUNT in skein's own environment names
// a credential.helper and a core.sshCommand, each a script that leaves a
// mark. A plan that fetches an agent's main clone, through the binary,
// reaches the remote and starts neither: skein's git takes none of the
// GIT_ variables it was started with (gitrun). The control is a plain git
// under the same environment, which runs the program, so each origin is
// one that asks for it: an http origin that answers 401 asks a credential
// helper, and an ssh origin runs the ssh command. That skein reached the
// remote at all is counted where it listens, so a fetch that never ran is
// not read as one that ran nothing.
//
// What it costs when this fails: a variable a hook or a parent process
// left in the watch's environment runs a program of its choosing at every
// fetch, as the watch's user, around every guard.
func TestAGitConfigInSkeinsEnvironmentStartsNoProgramOnAFetch(t *testing.T) {
	t.Parallel()
	mustLook(t, "git")
	for _, c := range []struct {
		name, key string
		origin    func(t *testing.T, hits *atomic.Int32) string
	}{
		{"a credential helper over http", "credential.helper", httpOrigin},
		{"an ssh command over ssh", "core.sshCommand", sshOrigin},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var hits atomic.Int32
			plantedFetch(t, c.key, c.origin(t, &hits), &hits)
		})
	}
}

// httpOrigin is an http remote that asks for a login: every request is
// counted in hits and answered 401, so a git asks its credential helper.
func httpOrigin(t *testing.T, hits *atomic.Int32) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("WWW-Authenticate", `Basic realm="acme"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(s.Close)
	return s.URL + "/me/tidy.git"
}

// sshOrigin is an ssh remote on a local listener that counts each
// connection in hits and closes it: a git reaches it through its ssh
// command, or through ssh itself.
func sshOrigin(t *testing.T, hits *atomic.Int32) string {
	t.Helper()
	mustLook(t, "ssh")
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			hits.Add(1)
			_ = conn.Close()
		}
	}()
	return fmt.Sprintf("ssh://git@127.0.0.1:%d/me/tidy.git", l.Addr().(*net.TCPAddr).Port)
}

// plantedFetch is one case: a project whose main clone's origin is origin,
// a script that leaves a mark planted as key through GIT_CONFIG_COUNT, the
// control's plain git that runs it, and skein's plan that must reach
// origin (hits) and run nothing.
func plantedFetch(t *testing.T, key, origin string, hits *atomic.Int32) {
	t.Helper()
	_, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	mark := filepath.Join(t.TempDir(), "ran")
	// named ssh, so git takes it for OpenSSH, which is given a port
	script := filepath.Join(t.TempDir(), "ssh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"$0 $*\" >> '"+mark+"'\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	value := script
	if key == "credential.helper" {
		value = "!" + script
	}
	planted := map[string]string{"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": key, "GIT_CONFIG_VALUE_0": value}

	main := filepath.Join(env[clitest.VarData], "skein", "tidy", "repos", "me", "tidy")
	if plainGit(t, nil, "init", "-q", "-b", "main", main) != nil || plainGit(t, nil, "-C", main, "commit", "-q", "--allow-empty", "-m", "base") != nil ||
		plainGit(t, nil, "-C", main, "remote", "add", "origin", origin) != nil {
		t.Fatal("the main clone could not be made")
	}

	// the control: plain git under the same environment runs the program,
	// from a repository of its own, since a fetch in the main clone would
	// be the one skein's FetchIfOld finds recent and skips
	control := filepath.Join(t.TempDir(), "control")
	if plainGit(t, nil, "init", "-q", control) != nil {
		t.Fatal("the control's repository could not be made")
	}
	_ = plainGit(t, planted, "-C", control, "fetch", "-q", origin)
	if b, _ := os.ReadFile(mark); len(b) == 0 {
		t.Fatalf("the control: a plain git with %s in GIT_CONFIG_COUNT ran nothing, so this row holds nothing", key)
	}
	if err := os.Remove(mark); err != nil {
		t.Fatal(err)
	}
	before := hits.Load()

	maps.Copy(env, planted)
	r := run("fleet", "start", "-n")
	if b, _ := os.ReadFile(mark); len(b) != 0 {
		t.Errorf("skein's fetch ran the %s its environment named:\n%s\n%s", key, b, r.Out())
	}
	if hits.Load() == before {
		t.Errorf("skein's plan never reached %s, so its fetch ran nothing to hold: exit %d\n%s", origin, r.Code, r.Out())
	}
	if strings.Contains(r.Out(), script) {
		t.Errorf("the plan names the planted program:\n%s", r.Out())
	}
}

// plainGit runs git with args under a test's environment (no GIT_ variable
// of this run's, no global or system config, never a prompt) and planted,
// and logs what it printed.
func plainGit(t *testing.T, planted map[string]string, args ...string) error {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // git, with the row's own arguments
	cmd.Env = append(testkit.Clean(os.Environ()), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.com")
	for k, v := range planted {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	out, err := cmd.CombinedOutput()
	t.Logf("git %v: %v\n%s", args, err, out)
	return err
}

func mustLook(t *testing.T, name string) string {
	t.Helper()
	p, err := exec.LookPath(name)
	if err != nil {
		t.Fatalf("no %s: %v", name, err)
	}
	return p
}
