package jobs

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// apart is today's machine: check and heavy-test in slots of their own,
// made new for each test.
func apart() map[string]roster.Job {
	return map[string]roster.Job{
		"check":      {Slots: 1, Commands: []string{"Bash(make lint*)"}},
		"heavy-test": {Slots: 1, Commands: []string{"Bash(npm run gates*)"}},
	}
}

// pooled is a machine whose check and heavy-test share one pool, made new
// for each test.
func pooled() map[string]roster.Job {
	return map[string]roster.Job{
		"check":      {Slots: 2, Pool: "heavy", Commands: []string{"Bash(make lint*)"}},
		"heavy-test": {Slots: 2, Pool: "heavy", Commands: []string{"Bash(npm run gates*)"}},
		"build":      {Slots: 3, Commands: []string{"Bash(go build*)"}},
		"one":        {Slots: 1, Commands: []string{"Bash(go build ./x*)"}},
	}
}

// A pool's jobs wait in one folder, the pool's, so two waiters on a
// pool of two run at once whichever job each asked for, and a third waits;
// a job outside a pool keeps its own folder.
//
// What it costs when this fails: check and heavy-test each hold a slot of
// their own and the box runs one more heavy run than it was built for.
func TestAPoolsJobsShareItsSlots(t *testing.T) {
	t.Parallel()
	dirs := paths.Dirs{State: t.TempDir()}
	a, _ := DirOf(dirs, "check", pooled()["check"])
	b, _ := DirOf(dirs, "heavy-test", pooled()["heavy-test"])
	c, _ := DirOf(dirs, "build", pooled()["build"])
	if a != b || a != filepath.Join(dirs.State, "jobs", "heavy") || c != filepath.Join(dirs.State, "jobs", "build") {
		t.Fatalf("the folders: %s %s %s", a, b, c)
	}
	ctx := context.Background()
	one := spec(a, 2, "builder-1", 0)
	one.Holder.Job = "check"
	two := spec(b, 2, "builder-2", 0)
	two.Holder.Job = "heavy-test"
	h1, err := Acquire(ctx, one)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h1.Release() }()
	h2, err := Acquire(ctx, two)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h2.Release() }()
	late, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
	defer cancel()
	if _, err := Acquire(late, spec(a, 2, "builder-3", 0)); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a third run in a pool of two: %v", err)
	}
	st, err := Read(a, 2)
	if err != nil || st.Free != 0 || len(st.Holders) != 2 || st.Holders[0].Job != "check" || st.Holders[1].Job != "heavy-test" {
		t.Errorf("the pool read: %v %+v", err, st)
	}
}

// Every part of a chain says the job it needs, the match is the
// most constrained of them, not the first part's, and a skein job run
// refuses a part its job's slots don't hold: a heavy-test run inside skein
// job check, bare or in sh -c's script. A part of the same pool, or of the
// job itself, rides.
//
// What it costs when this fails: `skein job check -- sh -c '…; npm run
// gates'` held a check slot while it ran the heavy-test gates, and the
// heavy-test queue never saw it.
func TestEveryPartSaysItsJobAndAWrapperCarriesOnlyItsOwn(t *testing.T) {
	t.Parallel()
	needs := Needs(pooled(), "go build ./y && go build ./x/z; npm run gates")
	if len(needs) != 3 || needs[0].Job != "build" || needs[1].Job != "one" || needs[2].Job != "heavy-test" {
		t.Fatalf("needs: %+v", needs)
	}
	if n, part, _ := Matched(pooled(), "go build ./y && go build ./x/z"); n != "one" || part != "go build ./x/z" {
		t.Errorf("the most constrained: %s %q", n, part)
	}
	for _, c := range []struct {
		jobs map[string]roster.Job
		name string
		argv []string
		want string
	}{
		{apart(), "check", []string{"sh", "-c", "make lint; npm run gates -- --tier=land"}, "heavy-test"},
		{apart(), "check", []string{"npm", "run", "gates"}, "heavy-test"},
		{apart(), "check", []string{"make", "lint"}, ""},
		{pooled(), "check", []string{"sh", "-c", "make lint; npm run gates -- --tier=land"}, ""},
		{pooled(), "check", []string{"go", "build", "./..."}, "build"},
		{pooled(), "build", []string{"npm", "run", "gates"}, "heavy-test"},
		{pooled(), "build", []string{"go", "build", "./..."}, ""},
		{pooled(), "check", []string{"ls"}, ""},
	} {
		n, ok := Outside(c.jobs, c.name, c.argv)
		if n.Job != c.want || ok != (c.want != "") {
			t.Errorf("%s -- %q: %+v %v, want %q", c.name, c.argv, n, ok, c.want)
		}
	}
}

// The hook denies a wrapper that carries another queue's command,
// naming the wrapper to use, and a bare chain whose parts need two queues,
// naming each part's; a chain within one pool is told the one wrapper, as
// before, naming the pool.
//
// What it costs when this fails: the agent is told one wrapper for a chain
// whose second part then runs in the first's slot.
func TestTheHookDeniesAChainAcrossQueues(t *testing.T) {
	t.Parallel()
	in := ToolUse{ToolName: "Bash"}
	reason := func(cmd string) string {
		in.ToolInput.Command = cmd
		out, ok := Decide(pooled(), in, "skein", nil)
		if !ok {
			return ""
		}
		return string(out)
	}
	if r := reason("skein job build -- sh -c 'go build ./y; npm run gates'"); !strings.Contains(r, "skein job build holds the machine's build slot") ||
		!strings.Contains(r, "Run it under its own wrapper: skein job heavy-test -- npm run gates") {
		t.Errorf("wrapped: %s", r)
	}
	if r := reason("go build ./y && npm run gates"); !strings.Contains(r, "go build ./y needs the machine's build slot") ||
		!strings.Contains(r, "npm run gates needs a slot of the machine's heavy pool (machine.toml [pools.heavy], job heavy-test)") ||
		!strings.Contains(r, "run each part under its own skein job") {
		t.Errorf("a bare chain across queues: %s", r)
	}
	if r := reason("make lint && npm run gates"); !strings.Contains(r, "[pools.heavy]") || !strings.Contains(r, "Run it as: skein job") {
		t.Errorf("a chain within one pool: %s", r)
	}
	if r := reason("skein job heavy-test -- sh -c 'npm run gates:x; npm run gates'"); r != "" {
		t.Errorf("a pool's own command under its wrapper: %s", r)
	}
}
