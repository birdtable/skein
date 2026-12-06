package cmd

import (
	"context"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/access"
	"github.com/birdtable/skein/internal/kernel/ending"
)

// gitOrigin serves a bare repository over git's smart HTTP, refusing every
// request that carries no credential until allow is set: an origin whose
// login has gone, and the same origin with it back.
type gitOrigin struct {
	srv   *httptest.Server
	mu    sync.Mutex
	allow bool
	asked int
}

func newGitOrigin(t *testing.T, root string) *gitOrigin {
	t.Helper()
	backend := filepath.Join(git(t, "", "--exec-path"), "git-http-backend")
	if _, serr := os.Stat(backend); serr != nil {
		t.Skip("no git-http-backend")
	}
	o := &gitOrigin{}
	cgiH := &cgi.Handler{Path: backend, Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"}}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o.mu.Lock()
		o.asked++
		ok := o.allow
		o.mu.Unlock()
		if !ok && r.Header.Get("Authorization") == "" {
			w.Header().Set("WWW-Authenticate", `Basic realm="origin"`)
			http.Error(w, "authentication required", http.StatusUnauthorized)
			return
		}
		cgiH.ServeHTTP(w, r)
	}))
	t.Cleanup(o.srv.Close)
	return o
}

func (o *gitOrigin) let(allow bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.allow = allow
}

// #593: a fetch the plan already makes for an agent whose branch is not in
// its existing clone, refused by the remote for want of a login, is the A-1
// access finding: one line in doctor's words, the start blocked, up exiting
// 69, and no ls-remote is added. The control is the same origin allowing the
// login: no finding, the folder is planned. A fetch that fails for another
// reason (an unreachable host) is not the finding.
//
// What it costs when this fails: a plan starts an agent whose login has
// gone, and its first fetch or push fails partway through its ticket.
func TestAFetchTheRemoteRefusesIsTheAccessFindingAndTheStartIsBlocked(t *testing.T) {
	p := newProject(t, `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[agents]
builder = { kind = "builder", repo = "me/acme" }
`)
	swap(t, &folderReads, lifecycle.Reads(clones{}))
	swap(t, &readAccess, func(_ context.Context, repo, _ string) access.Access {
		t.Errorf("the plan read access of %s with ls-remote, for a repo already cloned", repo)
		return access.Access{}
	})
	root := t.TempDir()
	git(t, "", "init", "-q", "--bare", "-b", "main", filepath.Join(root, "acme.git"))
	seed := filepath.Join(t.TempDir(), "seed")
	git(t, "", "init", "-q", "-b", "main", seed)
	git(t, seed, "-c", "user.name=a", "-c", "user.email=a@example.com", "commit", "-q", "--allow-empty", "-m", "init")
	git(t, seed, "push", "-q", filepath.Join(root, "acme.git"), "main")
	o := newGitOrigin(t, root)
	clone := filepath.Join(p.home, "repos", "me", "acme")
	git(t, "", "clone", "-q", filepath.Join(root, "acme.git"), clone)
	git(t, clone, "remote", "set-url", "origin", o.srv.URL+"/acme.git")
	dryRun(t, true)
	run := func() (string, int) {
		return capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	}

	out, _ := run()
	says(t, "the plan", out, "blocked", "git: me/acme: no access (fetch: ", "where it's set: ")
	if strings.Contains(out, "would add") || strings.Contains(out, "1 to start") {
		t.Errorf("a start went ahead with the login gone:\n%s", out)
	}
	con.SetDryRun(false)
	if out, code := run(); code != ending.Code(ending.NotReady) || len(p.starts()) != 0 {
		t.Errorf("up exited %d and started %v:\n%s", code, p.starts(), out)
	}

	// the same origin, the login back: no finding, the folder is planned
	o.let(true)
	git(t, clone, "update-ref", "-d", "refs/remotes/origin/main")
	_ = os.Remove(filepath.Join(clone, ".git", "FETCH_HEAD"))
	con.SetDryRun(true)
	if out, _ = run(); strings.Contains(out, "no access") || !strings.Contains(out, "would add") {
		t.Errorf("with the login allowed:\n%s", out)
	}

	// a remote nobody answers is not a refused login
	o.srv.Close()
	_ = os.Remove(filepath.Join(clone, ".git", "FETCH_HEAD"))
	if out, _ = run(); strings.Contains(out, "no access") {
		t.Errorf("an unreachable remote was called a refused login:\n%s", out)
	}
}
