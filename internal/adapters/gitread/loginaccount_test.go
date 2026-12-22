package gitread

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
// and a header, and a config hook on each of events, as a person's
// account does. The helper writes
// its action to helper.log in its HOME, l.helper only where that is the
// account's home, and answers a login; the header
// reaches the server only if the account's config is read beyond its
// helpers; the hook writes to l.hook if it runs.
func accountLogin(t *testing.T, events ...string) (url string, l *login) {
	t.Helper()
	home := t.TempDir()
	l = &login{home: home, helper: filepath.Join(home, "helper.log"), hook: filepath.Join(home, "hook.log")}
	helper, hook := filepath.Join(home, "helper.sh"), filepath.Join(home, "hook.sh")
	for p, body := range map[string]string{
		helper: "#!/bin/sh\ncat >/dev/null\necho \"$1\" >>\"$HOME/helper.log\"\n[ \"$1\" = get ] && printf 'username=acme\\npassword=example\\n'\nexit 0\n",
		hook:   "#!/bin/sh\necho ran >>'" + filepath.ToSlash(l.hook) + "'\n",
	} {
		if err := os.WriteFile(p, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cfg := "[credential]\n\thelper = " + filepath.ToSlash(helper) + "\n[http]\n\textraHeader = X-Account: leaked\n"
	for _, ev := range events {
		cfg += "[hook \"check-" + ev + "\"]\n\tcommand = " + filepath.ToSlash(hook) + "\n\tevent = " + ev + "\n"
	}
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // the home where a system names it so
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
		t.Errorf("the account's helper was not asked in the account's home %s: %q %v", l.home, b, err)
	}
	if b, err := os.ReadFile(l.hook); err == nil {
		t.Errorf("a hook of the account's config ran:\n%s", b)
	}
}

// personsEvents is the events a person's account has its config hooks on.
func personsEvents() []string { return []string{"pre-push", "post-checkout", "reference-transaction"} }

// configHooks is whether the git gitrun starts runs config hooks, which came
// in 2.54, and so whether gitrun refuses a Login for one. Before it git
// reads a [hook] section as nothing, gitrun refuses nothing, and a run
// reads the account's whole config with no retry.
func configHooks(t *testing.T) bool {
	t.Helper()
	major, minor := gitVersion(t)
	return major > 2 || major == 2 && minor >= 54
}

// hooksByEvent is whether gitrun judges a config hook by its event, which
// go-gitrun v0.3.12 does on git 2.56 alone: there a verb whose run fires
// none of the events the account's hooks name runs, the account's whole
// config read, and only a hook on an event the run may fire refuses it. On
// 2.54, 2.55 and any git past 2.56 a hook on any event refuses.
func hooksByEvent(t *testing.T) bool {
	t.Helper()
	major, minor := gitVersion(t)
	return major == 2 && minor == 56
}

// gitVersion is the version of the git gitrun.Find finds, which skein runs,
// not the one a test's own git commands find on PATH: on a Mac runner the
// first is Apple's /usr/bin/git, older than the Homebrew git ahead of it on
// PATH.
func gitVersion(t *testing.T) (major, minor int) {
	t.Helper()
	p, err := gitAt()
	if err != nil {
		t.Fatalf("no git to run: %v", err)
	}
	out, err := exec.Command(p, "version").Output() //nolint:noctx,gosec // the git skein runs, asked its version
	if err != nil {
		t.Fatalf("%s version: %v", p, err)
	}
	v := strings.TrimSpace(string(out))
	if _, err := fmt.Sscanf(v, "git version %d.%d", &major, &minor); err != nil {
		t.Fatalf("git's version %q: %v", v, err)
	}
	return major, minor
}

// On go-gitrun v0.3.2: for an account whose global config names a
// config hook, an ls-remote logs in as the account and reads nothing else of
// its configuration. The account's credential helper is
// asked, in the account's home, and its login reaches the remote; the
// account's http.extraHeader does not, and a config hook of the account's
// neither refuses the run nor runs: gitrun refused the Login for the hook,
// and loginWrite ran it again with NoAccount. Without that retry gitrun's
// refusal is the answer, on git 2.54 and later. Before 2.54 the hook is
// nothing to git, and the run reads the account's whole config, the header
// on every request, with no retry. So it does on git 2.56 since go-gitrun
// v0.3.12 (hooksByEvent): an ls-remote fires no hook event, gitrun refuses
// nothing, and the hook holder logs in as an account with no hook does.
//
// What it costs when this fails: on a machine whose person keeps a commit or
// push check as a config hook, doctor reads every login as unread; or a
// header, rewrite or proxy of the person's own reaches skein's access check
// on a git where gitrun refused the account's config.
func TestAnLsRemoteLogsInAsTheAccountAndReadsNothingElseOfIt(t *testing.T) { //nolint:paralleltest // serial: accountLogin sets HOME with t.Setenv
	url, l := accountLogin(t, personsEvents()...)
	a := LsRemote(t.Context(), "acme", url)
	t.Logf("ls-remote: %v %s", a.Got, a.Detail)
	l.check(t, configHooks(t) && !hooksByEvent(t))
}

// An ls-remote gitrun refuses for the account's config hook is run again as
// the account's login alone, on every git from 2.54, 2.56 among them: the
// hook here is on an event git does not define, which gitrun cannot say an
// ls-remote never fires.
//
// What it costs when this fails: on git 2.56 nothing else holds the
// ls-remote's second run, so doctor reads the login of a person with such a
// hook as unread, or the person's own header reaches skein's access check.
func TestAnLsRemoteRefusedForAHookRunsAgainAsTheLoginAlone(t *testing.T) { //nolint:paralleltest // serial: accountLogin sets HOME with t.Setenv
	url, l := accountLogin(t, "no-event-of-gits")
	a := LsRemote(t.Context(), "acme", url)
	t.Logf("ls-remote: %v %s", a.Got, a.Detail)
	l.check(t, configHooks(t))
}

// On go-gitrun v0.3.2: for an account whose global config names a
// config hook, the fetch of a clone's default branch logs in as the account and reads nothing else of its configuration, as the
// ls-remote does (TestAnLsRemoteLogsInAsTheAccountAndReadsNothingElseOfIt).
// A fetch may fire reference-transaction, which the account's hooks name, so
// gitrun refuses it on every git from 2.54, 2.56 among them.
//
// What it costs when this fails: on a machine whose person keeps a commit or
// push check as a config hook, the phase and the run logs are never fetched,
// so every push and question is held on an unread phase.
func TestAFetchLogsInAsTheAccountAndReadsNothingElseOfIt(t *testing.T) { //nolint:paralleltest // serial: accountLogin sets HOME with t.Setenv
	clone := filepath.Join(t.TempDir(), "clone")
	gitIn(t, filepath.Dir(clone), "init", "-q", "-b", "main", clone)
	url, l := accountLogin(t, personsEvents()...)
	gitIn(t, clone, "remote", "add", "origin", url)
	err := Fetch(t.Context(), clone)
	t.Logf("fetch: %v", err)
	l.check(t, configHooks(t))
}

// An account whose global config names no config hook logs in as
// before, its whole config read: the retry with NoAccount is for a hook
// holder alone. Its helper answers the login, and its http.extraHeader, as
// its url rewrites and ssh command would, reaches the remote.
//
// What it costs when this fails: a person whose https remotes go over ssh
// through a url.insteadOf in their global config, or whose ssh is their
// core.sshCommand, has every login skein reads refused.
func TestAnAccountWithNoConfigHookLogsInWithItsWholeConfig(t *testing.T) { //nolint:paralleltest // serial: accountLogin sets HOME with t.Setenv
	url, l := accountLogin(t)
	a := LsRemote(t.Context(), "acme", url)
	t.Logf("ls-remote: %v %s", a.Got, a.Detail)
	l.check(t, false)
	clone := filepath.Join(t.TempDir(), "clone")
	gitIn(t, filepath.Dir(clone), "init", "-q", "-b", "main", clone)
	gitIn(t, clone, "remote", "add", "origin", url)
	t.Logf("fetch: %v", Fetch(t.Context(), clone))
	l.check(t, false)
}
