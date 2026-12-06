package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
)

// #3880: a start at the cap with twelve agents idle past their park_after
// parks one, the longest idle, not all twelve, and starts the agent it was
// asked for in the same call once the park lands.
//
// What it costs when this fails: one start puts a lander and its reviewers
// away mid-drain, each one a resume later, and the agent it was for is still
// not running when the call returns.
func TestAStartAtTheCapParksOneAndStarts(t *testing.T) { //nolint:paralleltest // serial: it sets the dry run and swaps proc.StartOf
	roster := "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 13\n\n" +
		"[[agent]]\nname = \"hub\"\nrole = \"lead\"\nrepo = \"me/acme\"\nworktree = \"hub\"\n"
	var idle []string
	for i := range 12 {
		idle = append(idle, fmt.Sprintf("builder-%02d", i+1))
	}
	for _, name := range append(slices.Clone(idle), "newbie") {
		roster += fmt.Sprintf("\n[[agent]]\nname = %q\nrole = \"builder\"\nrepo = \"me/acme\"\nworktree = %q\nreports_to = \"hub\"\n", name, name)
	}
	p := newProject(t, roster)
	for _, name := range append([]string{"hub", "newbie"}, idle...) {
		p.worktree(t, name)
	}
	p.fake.Hold("acme", "hub")
	sessions := filepath.Join(p.claude, "sessions")
	if err := os.MkdirAll(sessions, 0o700); err != nil {
		t.Fatal(err)
	}
	// Each idle agent's process is its own pid, gone once the fake has
	// closed its session. builder-05 is the longest idle, the rest 10 to 21
	// minutes: every one past the default park_after of 3m.
	pidOf := map[int]string{}
	entry := func(id string, pid int, name string) string {
		return fmt.Sprintf(`{"sessionId":%q,"pid":%d,"cwd":%q,"name":%q,"kind":"interactive","status":"idle","startedAt":1792500000000}`,
			id, pid, filepath.Join(p.home, "agents", name), name)
	}
	list := []string{entry("11111111-1111-4111-8111-111111111199", 1, "hub")}
	for i, name := range idle {
		p.fake.Hold("acme", name)
		pid, id := 5001+i, fmt.Sprintf("11111111-1111-4111-8111-1111111111%02d", i)
		pidOf[pid] = name
		since := time.Now().Add(-time.Duration(10+i) * time.Minute)
		if name == "builder-05" {
			since = time.Now().Add(-time.Hour)
		}
		cwd := filepath.Join(p.home, "agents", name)
		body := fmt.Sprintf(`{"pid":%d,"cwd":%q,"sessionId":%q,"status":"idle","procStart":"a","statusUpdatedAt":%d}`, pid, cwd, id, since.UnixMilli())
		if err := os.WriteFile(filepath.Join(sessions, fmt.Sprintf("%d.json", pid)), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		list = append(list, entry(id, pid, name))
	}
	if err := os.WriteFile(filepath.Join(p.claude, "fake-agents.json"), []byte("["+strings.Join(list, ",")+"]"), 0o600); err != nil {
		t.Fatal(err)
	}
	swap(t, &proc.StartOf, func(pid int) (string, error) {
		if name, ok := pidOf[pid]; ok && slices.Contains(p.fake.Calls, "close "+name) {
			return "", proc.ErrGone
		}
		return "a", nil
	})
	con.SetDryRun(false)

	out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "newbie"}) })
	var closed []string
	for _, c := range p.fake.Calls {
		if rest, ok := strings.CutPrefix(c, "close "); ok {
			closed = append(closed, rest)
		}
	}
	if len(closed) != 1 || !strings.Contains(closed[0], "builder-05") {
		t.Errorf("parked %d for one start, want 1, builder-05, the longest idle: %v\n%s", len(closed), closed, out)
	}
	if code != 0 || !slices.Equal(p.starts(), []string{"newbie"}) {
		t.Errorf("newbie is not running when the call returns: exit %d starts %v\n%s", code, p.starts(), out)
	}
}
