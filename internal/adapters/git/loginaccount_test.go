package git

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/birdtable/go-gitrun/gitrun"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// login is what a remote on the test's own http server saw of the git that
// asked it, and what the account's helper and hook wrote.
type login struct {
	mu                    sync.Mutex
	asked, signed, leaked int
	home, helper, hook    string
}

// accountLogin serves a remote at the returned URL that asks for a login,
// and gives the test a home whose global config names a credential helper
// and a header, and with hooks a config hook on three events, as a person's
// account does. The helper writes
// its action and its HOME to l.helper and answers a login; the header
// reaches the server only if the account's config is read beyond its
// helpers; the hook writes to l.hook if it runs.
func accountLogin(t *testing.T, hooks bool) (url string, l *login) {
	t.Helper()
	home := t.TempDir()
	l = &login{home: home, helper: filepath.Join(home, "helper.log"), hook: filepath.Join(home, "hook.log")}
	helper, hook := filepath.Join(home, "helper.sh"), filepath.Join(home, "hook.sh")
	for p, body := range map[string]string{
		helper: "#!/bin/sh\ncat >/dev/null\necho \"$1\" >>" + filepath.ToSlash(l.helper) + "\n[ \"$1\" = get ] && : >\"$HOME/asked.here\" && printf 'username=acme\\npassword=example\\n'\nexit 0\n",
		hook:   "#!/bin/sh\necho ran >>" + filepath.ToSlash(l.hook) + "\n",
	} {
		if err := os.WriteFile(p, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cfg := "[credential]\n\thelper = " + filepath.ToSlash(helper) + "\n[http]\n\textraHeader = X-Account: leaked\n"
	for _, ev := range []string{"pre-push", "post-checkout", "reference-transaction"} {
		if !hooks {
			break
		}
		cfg += "[hook \"check-" + ev + "\"]\n\tcommand = " + filepath.ToSlash(hook) + "\n\tevent = " + ev + "\n"
	}
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	isolate.Home(t, home)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.asked++
		if r.Header.Get("X-Account") != "" {
			l.leaked++
		}
		if u, _, ok := r.BasicAuth(); !ok || u != "acme" {
			w.Header().Set("WWW-Authenticate", `Basic realm="acme"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		l.signed++
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/acme.git", l
}

// check fails t for each way the run did not log in as the account, or,
// with alone, read more of the account's config than its login, or,
// without, read less of it on any request.
func (l *login) check(t *testing.T, alone bool) {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.asked == 0 {
		t.Fatal("git never asked the remote: the run was refused before it started")
	}
	switch {
	case alone && l.leaked > 0:
		t.Errorf("%d of %d requests carried the account's http.extraHeader: its global config was read beyond its helpers", l.leaked, l.asked)
	case !alone && l.leaked < l.asked:
		t.Errorf("%d of %d requests carried the account's http.extraHeader: the run read less than the account's whole config, or was tried again without it", l.leaked, l.asked)
	}
	if l.signed == 0 {
		t.Errorf("no request carried the account's login: its credential helper did not reach git")
	}
	b, err := os.ReadFile(l.helper)
	if err != nil || !strings.Contains(string(b), "get\n") {
		t.Errorf("the account's helper was not asked: %q %v", b, err)
	}
	// The helper leaves a file in the HOME it was given: a shell spells a
	// folder its own way, so the two names are not compared.
	if _, err := os.Stat(filepath.Join(l.home, "asked.here")); err != nil {
		t.Errorf("the account's helper was not asked in the account's home: %v", err)
	}
	if b, err := os.ReadFile(l.hook); err == nil {
		t.Errorf("a hook of the account's config ran:\n%s", b)
	}
}

// configHooks is whether the git gitrun starts runs config hooks, which came
// in 2.54, and so whether gitrun refuses a Login for one. Before it git
// reads a [hook] section as nothing, gitrun refuses nothing, and a run
// reads the account's whole config with no retry. It is the git gitrun.Find
// finds, which skein runs, not the one a test's own git commands find on
// PATH: on a Mac runner the first is Apple's /usr/bin/git, older than the
// Homebrew git ahead of it on PATH.
func configHooks(t *testing.T) bool {
	t.Helper()
	p, err := gitrun.Find()
	if err != nil {
		t.Fatalf("no git to run: %v", err)
	}
	out, err := exec.Command(p, "version").Output() //nolint:noctx,gosec // the git skein runs, asked its version
	if err != nil {
		t.Fatalf("%s version: %v", p, err)
	}
	v := strings.TrimSpace(string(out))
	var major, minor int
	if _, err := fmt.Sscanf(v, "git version %d.%d", &major, &minor); err != nil {
		t.Fatalf("git's version %q: %v", v, err)
	}
	return major > 2 || major == 2 && minor >= 54
}

// On go-gitrun v0.3.2: for an account whose global config names a
// config hook, a clone logs in as the account and reads nothing else of its
// configuration. The account's credential helper is
// asked, in the account's home, and its login reaches the remote; the
// account's http.extraHeader does not, and a config hook of the account's,
// post-checkout among them, neither refuses the clone nor runs: gitrun
// refused the Login for the hook, and the clone ran again with NoAccount.
// Without that retry gitrun's refusal is the answer, on git 2.54 and later.
// Before 2.54 the hook is nothing to git, and the run reads the account's
// whole config, the header on every request, with no retry.
//
// What it costs when this fails: on a machine whose person keeps a commit or
// push check as a config hook, no repo's main clone is ever made, so no
// agent of it starts.
func TestACloneLogsInAsTheAccountAndReadsNothingElseOfIt(t *testing.T) { //nolint:paralleltest // serial: accountLogin sets HOME with t.Setenv
	url, l := accountLogin(t, true)
	err := clone(t.Context(), url, filepath.Join(t.TempDir(), "acme"))
	t.Logf("clone: %v", err)
	l.check(t, configHooks(t))
}

// An account whose global config names no config hook clones as
// before, its whole config read: the retry with NoAccount is for a hook
// holder alone. Its helper answers the login, and its http.extraHeader, as
// its url rewrites and ssh command would, reaches the remote.
//
// What it costs when this fails: a person whose https remotes go over ssh
// through a url.insteadOf in their global config has every main clone
// sent to a login they do not use.
func TestAnAccountWithNoConfigHookClonesWithItsWholeConfig(t *testing.T) { //nolint:paralleltest // serial: accountLogin sets HOME with t.Setenv
	url, l := accountLogin(t, false)
	t.Logf("clone: %v", clone(t.Context(), url, filepath.Join(t.TempDir(), "acme")))
	l.check(t, false)
}
