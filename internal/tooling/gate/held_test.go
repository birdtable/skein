package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// program writes a program the test runs, through the fork lock (#3609).
func program(t *testing.T, dir, name, text string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	isolate.WriteProgram(t, p, []byte(text), 0o700)
	return p
}

// fakeSkein is a skein that answers job --json with a machine that declares
// the check and heavy-test jobs, and runs job <name> -- <command> after
// noting <name> in log, as skein job does once its slot is free.
func fakeSkein(t *testing.T, log string) string {
	t.Helper()
	return program(t, t.TempDir(), "skein", `#!/bin/sh
if [ "$1 $2" = "job --json" ]; then echo '{"check": {"slots": 2}, "heavy-test": {"slots": 1}}'; exit 0; fi
if [ "$1" = job ] && [ "$3" = -- ]; then echo "$2" >> `+log+`; shift 3; exec "$@"; fi
exit 2
`)
}

// Test 25 (#3450 B1): held runs a tier in the machine's check and heavy-test
// slots, through skein job, where machine.toml declares them, and tells the
// tier it holds them, so nothing inside wraps itself again; a caller that
// holds a slot already is not wrapped in it twice, and a machine with no
// skein runs the tier as it is.
//
// What it costs when this fails: a push to main and a verify run side by
// side past the machine's check slot, or a heavy member waits forever behind
// the slot its own caller holds (B-681).
func TestHeldTakesEachSlotOnceAndSaysSo(t *testing.T) {
	t.Parallel()
	p := newPlant(t, spec{tasks: "  slotted:\n    cmds: [{task: held, vars: {RUN: tiny, TAKE: check heavy}}]\n" +
		"  tiny:\n    cmds: ['echo held={{.SKEIN_CHECK_HELD}}{{.SKEIN_HEAVY_HELD}}']\n"})
	log := filepath.Join(t.TempDir(), "jobs.log")
	skein := fakeSkein(t, log)
	cases := []struct {
		name, skein string
		vars        []string
		jobs        string
	}{
		{"both slots", skein, nil, "check\nheavy-test\n"},
		{"a caller that holds the check slot", skein, []string{"SKEIN_CHECK_HELD=1"}, "heavy-test\n"},
		{"the control: no skein on the machine", filepath.Join(t.TempDir(), "none"), nil, ""},
	}
	for _, c := range cases {
		if err := os.RemoveAll(log); err != nil {
			t.Fatal(err)
		}
		out, code := p.run(t, pushEnv(c.skein), "slotted", c.vars...)
		if code != 0 || !strings.Contains(out, "held=11") {
			t.Errorf("%s: exit %d, want 0 and the tier told it holds both\n%s", c.name, code, out)
		}
		if got := textOf(t, log); got != c.jobs {
			t.Errorf("%s: skein job ran %q, want %q", c.name, got, c.jobs)
		}
	}
}

// Test 26 (#3450 B1): the pre-push hook's run takes the check slot on a full
// push alone: a branch push takes none, and a full push of a tree E2E proved
// takes none, since every member skips.
//
// What it costs when this fails: every branch push queues behind the drain's
// check for the machine's slot, minutes for a check of seconds.
func TestThePushTakesTheCheckSlotOnAFullPushAlone(t *testing.T) {
	t.Parallel()
	p := newPlant(t, spec{edit: func(s string) string {
		return strings.Replace(s, "RUN: '{{if .DRAIN}}tier-drain{{else}}tier-pre-push{{end}}', TAKE: '{{if", "RUN: tiny, TAKE: '{{if", 1)
	}, tasks: "  tiny:\n    cmds: ['echo tiny ran']\n"})
	commitAll(t, p.dir, "the plant")
	log := filepath.Join(t.TempDir(), "jobs.log")
	skein := fakeSkein(t, log)
	proven := program(t, t.TempDir(), "proven-skein", "#!/bin/sh\n[ \"$1\" = proven ] && echo \"tree $2 proven by e2e\" && exit 0\nexec "+skein+" \"$@\"\n")
	cases := []struct {
		name, skein string
		env         []string
		jobs        string
	}{
		{"a push to main", skein, []string{"HATCH_HOOK_FULL=1", pushed("refs/heads/main")}, "check\n"},
		{"the control: a branch push", skein, []string{"HATCH_HOOK_FULL=0", pushed("refs/heads/x")}, ""},
		{"the control: a push to main of a proven tree", proven, []string{"HATCH_HOOK_FULL=1", pushed("refs/heads/main")}, ""},
	}
	for _, c := range cases {
		if err := os.RemoveAll(log); err != nil {
			t.Fatal(err)
		}
		out, code := p.run(t, pushEnv(c.skein, c.env...), "pre-push")
		if code != 0 || !strings.Contains(out, "tiny ran") {
			t.Errorf("%s: exit %d\n%s", c.name, code, out)
		}
		if got := textOf(t, log); got != c.jobs {
			t.Errorf("%s: skein job ran %q, want %q\n%s", c.name, got, c.jobs, out)
		}
	}
}

// reach is the page reach a page member's status says, from task --dry.
func reach(t *testing.T, p plant) string {
	t.Helper()
	out, code := p.run(t, pushEnv(filepath.Join(t.TempDir(), "none")), "--dry", "--verbose", "parity-stamp", "BASE=main")
	if code != 0 {
		t.Fatalf("task --dry parity-stamp: exit %d\n%s", code, out)
	}
	for l := range strings.SplitSeq(out, "\n") {
		if strings.Contains(l, "skip parity-stamp ") {
			f := strings.Fields(l[strings.Index(l, "skip parity-stamp "):])
			if len(f) >= 5 {
				return f[4]
			}
		}
	}
	t.Fatalf("no status line for parity-stamp:\n%s", out)
	return ""
}

// Test 27 (#3450 B1): a change reaches the page, as scripts/verify-set read
// it, when it touches the page, the journeys, the view or the command tree,
// a package the view imports, or a path the table does not name; a document,
// or Go the view does not import, reaches none.
//
// What it costs when this fails: a change to the page merges with no browser
// run, or every Go change waits minutes on the journeys.
func TestAChangeReachesThePageAsVerifySetRead(t *testing.T) {
	t.Parallel()
	p := fixtureRepo(t)
	write(t, p.dir, "internal/view/view.go", "package view\n\nimport _ \""+mod+"/internal/b\"\n")
	p.git(t, "add", "-A")
	p.git(t, "commit", "-q", "-m", "a view that imports b")
	cases := []struct{ branch, path, text, want string }{
		{"page-a", "internal/a/a.go", "package a\n\nconst A = 1\n", "page"},
		{"page-site", "site/x.astro", "<p>x</p>\n", "page"},
		{"page-stray", "Dockerfile", "FROM scratch\n", "page"},
		{"no-c", "internal/c/c.go", "package c\n\nconst C = 1\n", "nopage"},
		{"no-docs", "docs/notes.md", "more\n", "nopage"},
	}
	for _, c := range cases {
		p.git(t, "checkout", "-q", "-b", c.branch, "main")
		write(t, p.dir, c.path, c.text)
		p.git(t, "add", "-A")
		p.git(t, "commit", "-q", "-m", "a change to "+c.path)
		if got := reach(t, p); got != c.want {
			t.Errorf("a change to %s: %s, want %s", c.path, got, c.want)
		}
	}
}
