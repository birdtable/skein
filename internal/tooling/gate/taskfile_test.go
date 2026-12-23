package main

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/gate/gatefile"
)

// tasks is every task go-task lists in the clone's Taskfile, by name.
func tasks(t *testing.T) []string {
	t.Helper()
	out, code := task(t, root(t), nil, "--list-all", "--json")
	if code != 0 {
		t.Fatalf("task --list-all: exit %d\n%s", code, out)
	}
	var l struct {
		Tasks []struct{ Name string } `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &l); err != nil {
		t.Fatalf("task --list-all --json: %v\n%s", err, out)
	}
	var names []string
	for _, x := range l.Tasks {
		names = append(names, x.Name)
	}
	return names
}

// missing is each of want that names does not hold.
func missing(names, want []string) []string {
	var m []string
	for _, w := range want {
		if !slices.Contains(names, w) {
			m = append(m, w)
		}
	}
	return m
}

// entries are the runs a hook, a person and e2e start by name: each takes
// its slot itself (checkTakers) or none.
func entries() []string {
	return []string{"pre-commit", "pre-push", "check", "verify", "release-mac", "run"}
}

// tierTasks is each tier's task: tier-<tier>, whose dependencies are its
// members and whose name its row in gate/budgets.yaml carries.
func tierTasks() []string {
	var ts []string
	for _, tier := range gatefile.Tiers() {
		ts = append(ts, "tier-"+tier)
	}
	return ts
}

// Test 1: each tier is a task, tier-<tier>, and each run a hook, a
// person or e2e starts is a task by its name.
//
// What it costs when this fails: a hook calls a run that is not there, and a
// push is refused for a missing task, or a tier is renamed and nothing says so.
func TestTheGateHasItsTiersAndItsRunsByName(t *testing.T) {
	t.Parallel()
	if m := missing(tasks(t), append(tierTasks(), entries()...)); len(m) > 0 {
		t.Errorf("the Taskfile has no task for %v", m)
	}
	// The control: a list without the release tier is caught.
	if m := missing([]string{"tier-pre-commit", "tier-pre-push", "tier-verify"}, tierTasks()); !slices.Equal(m, []string{"tier-release"}) {
		t.Errorf("a list without tier-release: missing = %v, want [tier-release]", m)
	}
}

// deps is the tasks a tier depends on, from task --summary.
func deps(t *testing.T, tier string) []string {
	t.Helper()
	out, code := task(t, root(t), nil, "--summary", tier)
	if code != 0 {
		t.Fatalf("task --summary %s: exit %d\n%s", tier, code, out)
	}
	_, after, ok := strings.Cut(out, "\ndependencies:\n")
	if !ok {
		t.Fatalf("task --summary %s lists no dependencies:\n%s", tier, out)
	}
	var d []string
	for l := range strings.SplitSeq(after, "\n") {
		name, ok := strings.CutPrefix(l, " - ")
		if !ok {
			break
		}
		d = append(d, name)
	}
	return d
}

// unlike is what differs between a tier's tasks and its members' run tasks.
func unlike(tierDeps []string, ms []gatefile.Member) []string {
	var diff []string
	var runs []string
	for _, m := range ms {
		runs = append(runs, m.Run)
		if !slices.Contains(tierDeps, m.Run) {
			diff = append(diff, "member "+m.ID+" ("+m.Run+") is not run by the tier")
		}
	}
	for _, d := range tierDeps {
		if !slices.Contains(runs, d) {
			diff = append(diff, "the tier runs "+d+", which is no member of it")
		}
	}
	return diff
}

// Test 2: every member of gate/members.yaml is a task, and each tier
// runs exactly its members and those of the tiers before it: the members file
// is the list, and the Taskfile neither adds to it nor leaves one out.
//
// What it costs when this fails: a check is in the members file and no tier
// runs it, or a tier runs a check the file, its limits and its summary never
// heard of.
func TestEveryMemberIsATaskAndEachTierRunsItsMembers(t *testing.T) {
	t.Parallel()
	ms, err := gatefile.Members(filepath.Join(root(t), "gate", "members.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	names := tasks(t)
	for _, m := range ms {
		if !slices.Contains(names, m.Run) {
			t.Errorf("member %s runs task %s, which the Taskfile does not have", m.ID, m.Run)
		}
	}
	for _, tier := range gatefile.Tiers() {
		for _, d := range unlike(deps(t, "tier-"+tier), gatefile.In(ms, tier)) {
			t.Errorf("%s: %s", tier, d)
		}
	}
	// The control: a member the tier does not run, and a task it runs that is no member.
	ghost := gatefile.Member{ID: "ghost", Run: "ghost"}
	if d := unlike([]string{"fmt", "stray"}, []gatefile.Member{{ID: "fmt", Run: "fmt"}, ghost}); len(d) != 2 {
		t.Errorf("a ghost member and a stray task: %v, want two differences", d)
	}
}

// posix is a command a shell script would call that go-task's shell does not
// have on every system: the gate's lines use its builtins, git, go and the
// pinned tools.
var posix = regexp.MustCompile(`(?m)(?:^|[;&|({'"]\s*|\$\(\s*|-\s+)(sed|awk|grep|xargs|find|cut|tr|head|tail|wc|sort|uniq|cat|rm|cp|mv|mkdir|ls|touch|sleep|date|bash|sh|zsh|make)\s`)

// template is go-task's template text, which go-task, not the shell, reads.
var template = regexp.MustCompile(`\{\{.*?\}\}`)

// topScripts is a path under the clone's scripts/.
var topScripts = regexp.MustCompile(`(?:^|[^\w/.])(?:\./)?scripts/`)

// scripted is each line of text that calls a script, a .sh file or a POSIX tool.
func scripted(text string) []string {
	var bad []string
	for i, l := range strings.Split(text, "\n") {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "#") || strings.HasPrefix(t, "desc:") {
			continue
		}
		code := template.ReplaceAllString(l, "")
		if topScripts.MatchString(code) || regexp.MustCompile(`\.sh\b`).MatchString(code) || posix.MatchString(code) {
			bad = append(bad, strconv.Itoa(i+1)+": "+strings.TrimSpace(l))
		}
	}
	return bad
}

// engineCheck is the one script a task may call, and engineCheckTask that
// task: birdtable/ci's own, which links an engine as the release does. It is in
// CI's checkout of that repo, on a Linux runner, and no tier runs the task.
const (
	engineCheckTask = "ci-engine-link"
	engineCheck     = `bash "$RUNNER_TEMP/birdtable-ci/go-lib/engine-check.sh"`
)

// taskOpens is the line that opens a task in the Taskfile.
var taskOpens = regexp.MustCompile(`^  ([\w-]+):\s*$`)

// butEngineCheck is text with engineCheck's line in engineCheckTask left
// blank, and how many such lines it had: the same line in another task, and
// any other line there, stay.
func butEngineCheck(text string) (string, int) {
	ls, in, found := strings.Split(text, "\n"), "", 0
	for i, l := range ls {
		if m := taskOpens.FindStringSubmatch(l); m != nil {
			in = m[1]
		}
		if in == engineCheckTask && strings.TrimSpace(l) == engineCheck {
			ls[i] = ""
			found++
		}
	}
	return strings.Join(ls, "\n"), found
}

// Test 3: the Taskfile calls no file under scripts/, no .sh file and
// no POSIX tool: each line is go-task's own shell, git, go or a pinned tool,
// so the gate runs the same on a Mac, on Linux and on Windows. One line is let
// through by name, engineCheck in its own task, and has to be there.
//
// What it costs when this fails: a gate line works on the Mac it was written
// on and nowhere else, or the bash the switch retires comes back one line at a
// time.
func TestTheGateCallsNoScriptAndNoPOSIXTool(t *testing.T) {
	t.Parallel()
	for _, rel := range []string{"Taskfile.yml", "gate/members.yaml", "gate/budgets.yaml"} {
		text, found := butEngineCheck(read(t, rel))
		for _, l := range scripted(text) {
			t.Errorf("%s:%s", rel, l)
		}
		if rel == "Taskfile.yml" && found != 1 {
			t.Errorf("Taskfile.yml's %s has %d lines that are %s, want the one this test lets through", engineCheckTask, found, engineCheck)
		}
	}
	// The control: a planted script, a .sh file and a POSIX tool are each caught.
	plants := "    cmds: ['scripts/gates first']\n    cmds: [./check.sh]\n    cmds: ['git log | cut -d: -f1']\n    cmds: ['git grep -n x']\n"
	if got := scripted(plants); len(got) != 3 {
		t.Errorf("the plants: %v, want the first three lines and not git grep", got)
	}
	// The control: the script let through is caught in another task, and
	// another script, or more on its line, in its own.
	own := "  " + engineCheckTask + ":\n"
	for plant, want := range map[string]int{
		own + "        " + engineCheck + "\n":                                            0,
		"  other:\n        " + engineCheck + "\n":                                        1,
		own + "  other:\n        " + engineCheck + "\n":                                  1,
		own + "        bash \"$RUNNER_TEMP/birdtable-ci/go-lib/release-container.sh\"\n": 1,
		own + "        " + engineCheck + " && ./check.sh\n":                              1,
	} {
		text, found := butEngineCheck(plant)
		if got := scripted(text); len(got) != want || found != 1-want {
			t.Errorf("%q: caught %v and let %d through, want %d caught", plant, got, found, want)
		}
	}
}

// targets is each goos/goarch the release builds, from .goreleaser.yaml.
func targets(t *testing.T) []string {
	t.Helper()
	text := read(t, ".goreleaser.yaml")
	list := func(key string) []string {
		m := regexp.MustCompile(`(?m)^\s*` + key + `:\s*\[([^\]]*)\]`).FindStringSubmatch(text)
		if m == nil {
			t.Fatalf(".goreleaser.yaml has no %s: [...] line", key)
		}
		var l []string
		for f := range strings.SplitSeq(m[1], ",") {
			l = append(l, strings.TrimSpace(f))
		}
		return l
	}
	var all []string
	for _, goos := range list("goos") {
		for _, arch := range list("goarch") {
			all = append(all, goos+"/"+arch)
		}
	}
	return all
}

// crossBuilt is each target the line builds for: GOOS=x GOARCH=y go build.
func crossBuilt(line string) []string {
	var got []string
	for _, m := range regexp.MustCompile(`GOOS=(\w+) GOARCH=(\w+) go build`).FindAllStringSubmatch(line, -1) {
		got = append(got, m[1]+"/"+m[2])
	}
	return got
}

// Test 11: vet-cross builds and vets for every system a release
// archive is built for, linux/arm64 among them, so a file that does not build
// for one is found at the push, not when goreleaser runs at the tag.
//
// What it costs when this fails: a release stops at its build for a system the
// Mac never compiled for (freebsd, a linux/arm64 build tag).
func TestTheCrossBuildCoversEveryReleaseTarget(t *testing.T) {
	t.Parallel()
	// vet-cross is the full push's, since a branch push runs static checks only: a branch run skips it, so the dry run is a full one.
	out, code := task(t, root(t), nil, "--dry", "--verbose", "vet-cross", "FULL=1")
	if code != 0 {
		t.Fatalf("task --dry vet-cross: exit %d\n%s", code, out)
	}
	built := crossBuilt(out)
	want := append(targets(t), "linux/arm64")
	if m := missing(built, want); len(m) > 0 {
		t.Errorf("vet-cross does not build for %v; it builds for %v", m, built)
	}
	// Beside a Linux proof only the systems no proof builds are built.
	for _, v := range []string{"GOPROVEN=1", "BOXLINUX=1"} {
		out, code := task(t, root(t), nil, "--dry", "--verbose", "vet-cross", "FULL=1", v)
		got := crossBuilt(out)
		slices.Sort(got)
		if want := []string{"freebsd/amd64", "freebsd/arm64", "windows/amd64", "windows/arm64"}; code != 0 || !slices.Equal(slices.Compact(got), want) {
			t.Errorf("vet-cross %s: exit %d, builds %v, want %v", v, code, got, want)
		}
	}
	// The control: a line that leaves linux/arm64 out is caught.
	if m := missing(crossBuilt("GOOS=linux GOARCH=amd64 go build ./..."), []string{"linux/arm64"}); len(m) != 1 {
		t.Errorf("a build for linux/amd64 alone: missing = %v, want [linux/arm64]", m)
	}
}
