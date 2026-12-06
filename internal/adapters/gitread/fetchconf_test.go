package gitread

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
)

// A fetch needs the operator's ssh and credentials, but a repo-local config
// can name the same programs, and agents' worktrees share the fleet clone's
// .git/config. The watch fetches as its own user, so a local program key
// must refuse the fetch and name the key (#237). The control is plain git on
// the same clone, which runs the program and writes the marker.
//
// What it costs when this fails: an agent that runs git config core.sshCommand
// in its worktree has the watch run its program at the next fetch.
func TestAFetchRunsNoProgramTheClonesOwnConfigNames(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, k := range []string{"GIT_ASKPASS", "SSH_ASKPASS", "GIT_SSH_COMMAND", "GIT_SSH"} {
		t.Setenv(k, "")
		os.Unsetenv(k) //nolint:errcheck // the key was just set
	}
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer auth.Close()

	for _, tc := range []struct{ key, remote, program string }{
		{"core.sshCommand", "ssh://box.example.com/r.git", "ssh"},
		{"credential.helper", auth.URL + "/r.git", "helper"},
		{"core.askPass", auth.URL + "/r.git", "askpass"},
		{"remote.origin.uploadpack", "", "uploadpack"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			root := t.TempDir()
			marker, script := filepath.Join(root, "marker"), filepath.Join(root, "prog.sh")
			if err := os.WriteFile(script, []byte("#!/bin/sh\necho ran >>"+marker+"\nexit 1\n"), 0o700); err != nil { //nolint:gosec // a script the test runs
				t.Fatal(err)
			}
			remote := tc.remote
			if remote == "" {
				remote = filepath.Join(root, "up")
				gitIn(t, root, "init", "-q", "-b", "main", remote)
			}
			clone := filepath.Join(root, "clone")
			gitIn(t, root, "init", "-q", "-b", "main", clone)
			gitIn(t, clone, "remote", "add", "origin", remote)
			value := script
			if tc.program == "helper" {
				value = "!" + script
			}
			gitIn(t, clone, "config", tc.key, value)

			ctl := exec.Command("git", "-C", clone, "fetch", "--quiet", "--no-tags", "origin")
			ctl.Env = testkit.Clean(os.Environ())
			if tc.program != "askpass" {
				ctl.Env = append(ctl.Env, "GIT_TERMINAL_PROMPT=0")
			}
			out, _ := ctl.CombinedOutput()
			t.Logf("control: %s", out)
			if _, err := os.Stat(marker); err != nil {
				t.Skipf("this git does not run %s from a plain fetch, so the control proves nothing", tc.key)
			}
			if err := os.Remove(marker); err != nil {
				t.Fatal(err)
			}

			err := Fetch(t.Context(), clone)
			if err == nil || !strings.Contains(err.Error(), strings.ToLower(tc.key)) {
				t.Errorf("Fetch = %v, want a refusal naming %s", err, tc.key)
			}
			if b, e := os.ReadFile(marker); e == nil {
				t.Errorf("a fetch ran what the clone's config names:\n%s", b)
			}
		})
	}
}

// The operator's own ssh command, in global config, is not refused: the
// fetch runs (and fails, with no remote to reach), but not for the clone's
// config.
func TestAFetchTakesTheOperatorsGlobalSshCommand(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	global := filepath.Join(root, "gitconfig")
	if err := os.WriteFile(global, []byte("[core]\n\tsshCommand = ssh -o BatchMode=yes\n[credential]\n\thelper = cache\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	clone := filepath.Join(root, "clone")
	gitIn(t, root, "init", "-q", "-b", "main", clone)
	if err := refuseProgramConfig(t.Context(), time.Minute, clone); err != nil {
		t.Errorf("the global config was refused: %v", err)
	}
}

// A-02 (#3518): the keys refused are gitrun.Programs' table, not a list of
// skein's: a url.<base>.insteadOf or pushInsteadOf in the clone's own config
// sends the fetch somewhere else, and is refused naming it, as is a local
// http proxy. What every clone sets is not: its remotes' url, and the
// core.hooksPath and core.fsmonitor every git of skein's pins off.
//
// What it costs when this fails: an agent rewrites origin to a host it
// controls in the shared clone, and the watch fetches the phase from it; or
// every clone hatch armed refuses its fetch.
func TestAFetchRefusesARedirectTheClonesOwnConfigSets(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"url.https://box.example.com/.insteadOf", "url.https://box.example.com/.pushInsteadOf", "http.proxy"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			clone := filepath.Join(t.TempDir(), "clone")
			gitIn(t, filepath.Dir(clone), "init", "-q", "-b", "main", clone)
			gitIn(t, clone, "config", key, "https://example.com/")
			err := refuseProgramConfig(t.Context(), time.Minute, clone)
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(key)) {
				t.Errorf("refuseProgramConfig = %v, want a refusal naming %s", err, key)
			}
		})
	}
	clone := filepath.Join(t.TempDir(), "clone")
	gitIn(t, filepath.Dir(clone), "init", "-q", "-b", "main", clone)
	gitIn(t, clone, "remote", "add", "origin", "https://example.com/acme.git")
	gitIn(t, clone, "config", "remote.origin.pushurl", "https://example.com/acme.git")
	gitIn(t, clone, "config", "core.hooksPath", ".githooks")
	gitIn(t, clone, "config", "core.fsmonitor", "true")
	if err := refuseProgramConfig(t.Context(), time.Minute, clone); err != nil {
		t.Errorf("a clone's own remote and pinned keys: %v", err)
	}
	if err := RefuseCheckoutConfig(t.Context(), clone); err != nil {
		t.Errorf("a clone's own remote and pinned keys, for a checkout: %v", err)
	}
	if err := refuseProgramConfig(t.Context(), time.Minute, t.TempDir()); err == nil || !strings.Contains(err.Error(), "could not be read") {
		t.Errorf("a folder that is no repository: %v", err)
	}
}
