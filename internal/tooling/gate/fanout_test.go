package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
)

// fakeNpm is an npm that does what the real one did when two ran at once: an
// install works in node_modules for a moment, and a second one starting
// meanwhile finds it half written and fails with ENOTEMPTY. A build takes a
// moment and fails, so nothing after it in build's command runs. Each call is a
// line in log.
func fakeNpm(t *testing.T, log string) string {
	t.Helper()
	return program(t, t.TempDir(), "npm", `#!/bin/sh
echo "npm $*" >> `+log+`
case "$*" in
*" ci "*|ci*)
  if ! mkdir "$PWD/.npm-busy" 2>/dev/null; then echo 'npm error ENOTEMPTY: directory not empty, rmdir node_modules/prettier/plugins'; exit 1; fi
  sleep 0.3; rmdir "$PWD/.npm-busy"; exit 0 ;;
*"run build"*) sleep 0.3; exit 1 ;;
esac
exit 1
`)
}

// fanOut runs task fan, whose dependencies are deps, in a plant of the clone's
// Taskfile (edited by edit, for a control) runs times from an empty
// node_modules, with fakeNpm and a node that is 24. It is what the runs printed
// and the npm calls they made, a line each.
func fanOut(t *testing.T, edit func(string) string, runs int, deps ...string) (string, string) {
	t.Helper()
	members := member("build", "on-demand", 1, "") + member("web-install", "on-demand", 1, "")
	for _, d := range deps {
		if d != "build" && d != "web-install" {
			members += member(d, "on-demand", 1, "")
		}
	}
	p := newPlant(t, spec{edit: edit, members: members,
		tasks: "  fan:\n    deps: [" + strings.Join(deps, ", ") + "]\n" +
			"  needs-build-1:\n    deps: [build]\n  needs-build-2:\n    deps: [build]\n  needs-build-3:\n    deps: [build]\n"})
	commitAll(t, p.dir, "the plant")
	log := filepath.Join(t.TempDir(), "npm.log")
	npm := fakeNpm(t, log)
	node := program(t, t.TempDir(), "node", "#!/bin/sh\n[ \"$1\" = --version ] && echo v24.0.0 && exit 0\nexit 1\n")
	env := append(testkit.Clean(os.Environ()), "PATH="+filepath.Dir(node)+":"+os.Getenv("PATH"))
	var all strings.Builder
	for i := range runs {
		out, _ := p.run(t, env, "fan", "BASE=HEAD", "NPM="+npm, "NODE="+node) // the members fail in a plant; the installs are the test
		all.WriteString("run " + strconv.Itoa(i+1) + ":\n" + out)
	}
	return all.String(), textOf(t, log)
}

// without is an edit of the Taskfile that takes run: once off task.
func without(t *testing.T, task string) func(string) string {
	t.Helper()
	return func(s string) string {
		t.Helper()
		i := strings.Index(s, "  "+task+":\n")
		j := strings.Index(s[max(i, 0):], "    run: once\n")
		if i < 0 || j < 0 || strings.Contains(s[i:i+j], "\n  \n") {
			t.Fatalf("%s has no run: once for the control to take off: update the control", task)
		}
		return s[:i+j] + s[i+j+len("    run: once\n"):]
	}
}

// Test (#3450, carried from main's repo test of the same name; 25q's Mac proof): a
// fan-out whose members share a dependency runs it once. proof-mac-run's fan-out
// started build four times at once, for page-tests, smoke, the journeys and
// itself, four builds into one ./skein, and all four went red while build alone
// was green. The control takes run: once off build, and the builds are counted
// again.
//
// What it costs when this fails: a proof's browser members go red together on a
// build that raced itself, and the tree is sent back for a fault it does not have.
func TestTheFanOutInstallsTheDependenciesOnce(t *testing.T) {
	t.Parallel()
	deps := []string{"build", "needs-build-1", "needs-build-2", "needs-build-3"}
	for _, c := range []struct {
		name   string
		edit   func(string) string
		builds func(int) bool
	}{
		{"build once a run", nil, func(n int) bool { return n == 1 }},
		{"the control: build without run: once", without(t, "build"), func(n int) bool { return n > 1 }},
	} {
		out, log := fanOut(t, c.edit, 1, deps...)
		if n := strings.Count(log, "npm --prefix site run build"); !c.builds(n) {
			t.Errorf("%s: build ran %d times in a fan-out of four that need it:\n%s\n%s", c.name, n, log, out)
		}
		if n := strings.Count(log, "npm ci --prefix site"); n != 1 {
			t.Errorf("%s: the page's packages installed %d times, want once:\n%s", c.name, n, log)
		}
	}
}

// Test (#3450, carried from main's repo test of the same name): the members that need
// the page's packages, fanned out from an empty node_modules ten times, never print
// ENOTEMPTY and install once each time. One run that passed proved the fix only once.
// The control is three runs with run: once off web-install, which must race, so a pass
// is the install running once and not a fake that cannot tell.
//
// What it costs when this fails: a push from a fresh clone, or the hook's throwaway
// tree, fails once in a few at random on a half-installed node_modules.
func TestTheFanOutFromAnEmptyNodeModulesNeverFailsWithENOTEMPTYTenTimes(t *testing.T) {
	t.Parallel()
	deps := []string{"layers", "format-web", "site", "page-unit"}
	out, log := fanOut(t, nil, 10, deps...)
	// the npm's own words: the test's name, in every temp path printed, holds ENOTEMPTY too
	if strings.Contains(out, "npm error ENOTEMPTY") || strings.Count(log, "npm ci --prefix site") != 10 {
		t.Errorf("ten fan-outs from an empty node_modules: want 10 installs and no ENOTEMPTY:\n%s\n%s", log, out)
	}
	old, oldLog := fanOut(t, without(t, "web-install"), 3, deps...)
	if !strings.Contains(old, "npm error ENOTEMPTY") && strings.Count(oldLog, "npm ci --prefix site") <= 3 {
		t.Errorf("the fan-out without web-install's run: once installed once a run, so the test cannot tell the race from its absence:\n%s\n%s", oldLog, old)
	}
}

// widest runs a planted tier of four members as every tier runs, in held's child go-task,
// under SKEIN_GATES=2, in a plant of the clone's Taskfile edited by edit, and is the most
// that ran at once.
func widest(t *testing.T, edit func(string) string) (int, string) {
	t.Helper()
	dir := t.TempDir()
	tasks := "  wide:\n    cmds: [{task: held, vars: {RUN: tier-wide, TAKE: ''}}]\n  tier-wide:\n    deps: [w1, w2, w3, w4]\n"
	for _, id := range []string{"w1", "w2", "w3", "w4"} {
		// each counts the members running beside it, keeps the count, and gives its place back
		tasks += "  " + id + ":\n    cmds: ['mkdir " + dir + "/run." + id + " && ls -d " + dir + "/run.* | wc -l >> " + dir +
			"/seen; sleep 0.4; rmdir " + dir + "/run." + id + "']\n"
	}
	p := newPlant(t, spec{edit: edit, tasks: tasks})
	out, _ := p.run(t, append(testkit.Clean(os.Environ()), "SKEIN_GATES=2"), "wide")
	most := 0
	for n := range strings.FieldsSeq(textOf(t, filepath.Join(dir, "seen"))) {
		if v, err := strconv.Atoi(n); err == nil {
			most = max(most, v)
		}
	}
	return most, out
}

// Test (#3450, carried from main's repo test of the same name; the hub's ruling of 08:16Z,
// 4 Dec): every tier runs in a child go-task capped at SKEIN_GATES tasks at once (6 when
// unset, main's fixed width), so a loaded box is not handed a dozen members at once. The
// control takes the cap off the child, and the four members run wider than two.
//
// What it costs when this fails: a push or a proof starts every member at once on a box
// already at load 90, and its tests time out for the machine's sake, not the tree's.
func TestTheGatesRunNoWiderThanTheirWidth(t *testing.T) {
	t.Parallel()
	text := read(t, "Taskfile.yml")
	if !strings.Contains(text, "  WIDTH: '{{default \"6\" .SKEIN_GATES}}'\n") || !strings.Contains(text, " --concurrency {{.WIDTH}} ") {
		t.Fatal("the child go-task has no --concurrency {{.WIDTH}} from SKEIN_GATES, 6 when unset")
	}
	for l := range strings.SplitSeq(text, "\n") {
		if strings.Contains(l, "{{shellQuote .TASK_EXE}}") && !strings.Contains(l, "CHILD:") {
			t.Errorf("a go-task run outside CHILD, so outside the cap: %s", strings.TrimSpace(l))
		}
	}
	if most, out := widest(t, nil); most != 2 {
		t.Errorf("four members under SKEIN_GATES=2 ran %d at once, want 2:\n%s", most, out)
	}
	uncapped := func(s string) string { return strings.Replace(s, " --concurrency {{.WIDTH}}", "", 1) }
	if most, out := widest(t, uncapped); most <= 2 {
		t.Errorf("the control, the child with no cap, ran %d at once, so the test cannot tell the cap from its absence:\n%s", most, out)
	}
}
