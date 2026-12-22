package main

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// pushed is HATCH_HOOK_REFS as hatch hook pre-push sets it for one pushed ref:
// two shas and the remote ref's name in hex.
func pushed(ref string) string {
	return "HATCH_HOOK_REFS=" + strings.Repeat("a", 40) + ":" + strings.Repeat("0", 40) + ":" + hex.EncodeToString([]byte(ref))
}

// gitIn runs git in dir as a person with no config of their own, and is what it printed.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	args = append([]string{"-c", "user.name=a", "-c", "user.email=a@example.com", "-c", "commit.gpgsign=false", "-c", "init.defaultBranch=main"}, args...)
	out, code := isolate.Exec(t, dir, nil, "", "git", args...)
	if code != 0 {
		t.Fatalf("git %v: exit %d\n%s", args, code, out)
	}
	return strings.TrimSpace(out)
}

// commitAll commits every file in dir with message, making dir a repository first, and is the commit.
func commitAll(t *testing.T, dir, message string) string {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		gitIn(t, dir, "init", "-q")
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", message)
	return gitIn(t, dir, "rev-parse", "HEAD")
}

// pushEnv is the environment of a run under hatch hook, with skein, for skein proven, at bin.
func pushEnv(bin string, vars ...string) []string {
	return append(append(testkit.Clean(os.Environ()), "SKEIN_BIN="+bin), vars...)
}

// Test 16: a push to main or of a v* tag runs the members marked
// full, and any other ref leaves them to it. hatch hook sets HATCH_HOOK_FULL to 0
// on a branch push, and "0" is not full. A remote ref the hook cannot place under
// refs/ is full too (golden rule 9, the old hook's
// TestThePrePushHookChecksInFullARefItCannotName), alone or beside a branch.
//
// What it costs when this fails: every branch push runs the full members, or a
// tag goes out checked only as a branch is (#467).
func TestAPushIsFullOnMainOrAVTagAndABranchPushElsewhere(t *testing.T) {
	t.Parallel()
	p := newPlant(t, spec{
		tasks:   "  pf:\n    cmds: [{task: member, vars: {ID: pf, CMD: 'echo ran'}}]\n",
		members: member("pf", "pre-push", 1, ", full: true"),
		budgets: limit("pf", 30),
	})
	none := filepath.Join(t.TempDir(), "no-skein")
	cases := []struct {
		name string
		env  []string
		full bool
	}{
		{"a push to main", []string{"HATCH_HOOK_FULL=1", pushed("refs/heads/main")}, true},
		{"a v* tag", []string{"HATCH_HOOK_FULL=0", pushed("refs/tags/v9.9.9")}, true},
		{"SKEIN_PREPUSH=full on a branch", []string{"HATCH_HOOK_FULL=0", pushed("refs/heads/x"), "SKEIN_PREPUSH=full"}, true},
		{"a ref the hook cannot name under refs/", []string{"HATCH_HOOK_FULL=0", pushed("x")}, true},
		{"a branch and a ref it cannot name, in one push", []string{"HATCH_HOOK_FULL=0", pushed("refs/heads/x") + "," + strings.TrimPrefix(pushed("y"), "HATCH_HOOK_REFS=")}, true},
		{"the control: a branch, HATCH_HOOK_FULL=0", []string{"HATCH_HOOK_FULL=0", pushed("refs/heads/x")}, false},
		{"the control: a tag not named v*", []string{"HATCH_HOOK_FULL=0", pushed("refs/tags/x1")}, false},
		{"the control: a branch named like a tag", []string{"HATCH_HOOK_FULL=0", pushed("refs/heads/v1")}, false},
		{"the control: no hook at all", nil, false},
	}
	for _, c := range cases {
		out, code := p.run(t, pushEnv(none, c.env...), "pf")
		if code != 0 {
			t.Fatalf("%s: exit %d\n%s", c.name, code, out)
		}
		ran, skipped := p.result("pf.rc") != "", p.result("pf.skipped")
		if ran != c.full || (!c.full && !strings.Contains(skipped, "branch push")) {
			t.Errorf("%s: ran %v, skipped %q; want ran %v\n%s", c.name, ran, skipped, c.full, out)
		}
	}
}

// Test 17: a full push of a tree skein proven names
// skips every member, and a branch push never asks.
//
// What it costs when this fails: the push to main runs the whole check again on
// the tree e2e has just proven, or a branch push skips its check on a proof.
func TestAFullPushOfAProvenTreeSkipsEveryMember(t *testing.T) {
	t.Parallel()
	p := newPlant(t, spec{
		tasks: "  pm:\n    cmds: [{task: member, vars: {ID: pm, CMD: 'echo ran'}}]\n" +
			"  pf:\n    cmds: [{task: member, vars: {ID: pf, CMD: 'echo ran'}}]\n",
		members: member("pm", "pre-push", 1, "") + member("pf", "pre-push", 1, ", full: true"),
		budgets: limit("pm", 30) + limit("pf", 30),
	})
	commitAll(t, p.dir, "the plant")
	bin := t.TempDir()
	proven := fake.Program(t, bin, "proven", fake.When("proven *", fake.Out("tree planted proven by e2e: proven #1 at abc1234\n")))
	notProven := fake.Program(t, bin, "not-proven", fake.Out("tree planted not proven: no verdict\n"), fake.Exit(1))
	main, branch := []string{"HATCH_HOOK_FULL=1", pushed("refs/heads/main")}, []string{"HATCH_HOOK_FULL=0", pushed("refs/heads/x")}
	cases := []struct {
		name, skein string
		env         []string
		ran         map[string]bool
	}{
		{"a full push of a proven tree", proven, main, map[string]bool{"pm": false, "pf": false}},
		{"the control: a full push of a tree not proven", notProven, main, map[string]bool{"pm": true, "pf": true}},
		{"the control: a branch push of a proven tree", proven, branch, map[string]bool{"pm": true, "pf": false}},
	}
	for _, c := range cases {
		for _, id := range []string{"pm", "pf"} {
			out, code := p.run(t, pushEnv(c.skein, c.env...), id)
			if code != 0 {
				t.Fatalf("%s, %s: exit %d\n%s", c.name, id, code, out)
			}
			ran, skipped := p.result(id+".rc") != "", p.result(id+".skipped")
			if ran != c.ran[id] {
				t.Errorf("%s: %s ran %v, skipped %q; want ran %v\n%s", c.name, id, ran, skipped, c.ran[id], out)
			}
			if c.skein == proven && c.env[0] == main[0] && !strings.Contains(skipped, "E2E proved this tree") {
				t.Errorf("%s: %s's skip does not say E2E proved the tree: %q", c.name, id, skipped)
			}
		}
	}
}

// Test 18: a full push refuses a register row that still
// holds the PR_LINK placeholder, naming the row; the register's README, which
// shows the placeholder, is not a row.
//
// What it costs when this fails: a row lands on main pointing nowhere.
func TestAFullPushRefusesARegisterRowStillHoldingItsPlaceholder(t *testing.T) {
	t.Parallel()
	p := newPlant(t, spec{
		members: member("register-placeholder", "pre-push", 1, ""),
		budgets: limit("register-placeholder", 30),
		files: map[string]string{
			"docs/register/README.md": "a row's link is PR_LINK until its pull request exists\n",
			"docs/register/B-1.md":    "link: PR_LINK\n",
		},
	})
	commitAll(t, p.dir, "a row with its placeholder")
	out, _ := p.run(t, nil, "register-placeholder", "FULL=1")
	if rc := strings.TrimSpace(p.result("register-placeholder.rc")); rc != "1" || !strings.Contains(out, "B-1.md") || strings.Contains(out, "README.md") {
		t.Errorf("a row holding PR_LINK: exit %q, want 1 naming B-1.md and not the README\n%s", rc, out)
	}
	// Run by itself, the member's own task ends 0, and its last line says it
	// is red and names its judge.
	ls := strings.Split(strings.TrimSpace(out), "\n")
	if last := ls[len(ls)-1]; !strings.Contains(last, "register-placeholder is red: exit 1") || !strings.HasSuffix(last, "task run IDS=register-placeholder judges it") {
		t.Errorf("a red member run by itself does not end saying so, with its exit and its judge\n%s", out)
	}
	// A branch push cannot hold the pull request's link yet: the same row passes.
	out, _ = p.run(t, nil, "register-placeholder")
	if rc := strings.TrimSpace(p.result("register-placeholder.rc")); rc != "0" {
		t.Errorf("a branch push with PR_LINK: exit %q, want 0\n%s", rc, out)
	}
	// A branch's own link stands in until the pull request exists, and main refuses it too.
	write(t, p.dir, "docs/register/B-1.md", "link: https://github.com/acme/skein/tree/some-branch\n")
	commitAll(t, p.dir, "the row names its branch")
	out, _ = p.run(t, nil, "register-placeholder")
	if rc := strings.TrimSpace(p.result("register-placeholder.rc")); rc != "0" {
		t.Errorf("a branch push with a branch name: exit %q, want 0\n%s", rc, out)
	}
	out, _ = p.run(t, nil, "register-placeholder", "FULL=1")
	if rc := strings.TrimSpace(p.result("register-placeholder.rc")); rc != "1" || !strings.Contains(out, "B-1.md") {
		t.Errorf("a main push with a branch name: exit %q, want 1 naming B-1.md\n%s", rc, out)
	}
	write(t, p.dir, "docs/register/B-1.md", "link: https://example.com/pull/1\n")
	commitAll(t, p.dir, "the row's link")
	out, _ = p.run(t, nil, "register-placeholder", "FULL=1")
	if rc := strings.TrimSpace(p.result("register-placeholder.rc")); rc != "0" {
		t.Errorf("the control, every row linked: exit %q, want 0\n%s", rc, out)
	}
	if strings.Contains(out, "judges it") {
		t.Errorf("a green member says it is red\n%s", out)
	}
}

// Test 19: a pushed commit whose message names a word on
// R7's list is refused, naming the commit and never the word; one past the
// base only is read. A drain's push reads the commits no origin ref holds,
// wherever the base is.
//
// What it costs when this fails: a private name leaves in a commit message,
// which no later commit can take back.
func TestAPushedCommitNamingAPrivateWordIsRefused(t *testing.T) {
	t.Parallel()
	word := "zanzibarquux"
	hatch, code := isolate.Exec(t, root(t), nil, "", "go", "tool", "-n", "-modfile=tools/hatch.mod", "hatch")
	if code != 0 {
		t.Fatalf("go tool -n hatch: exit %d\n%s", code, hatch)
	}
	digest, code := isolate.Exec(t, root(t), nil, word, toolPath(hatch), "names", "hash")
	if code != 0 {
		t.Fatalf("hatch names hash: exit %d\n%s", code, digest)
	}
	list := write(t, t.TempDir(), "r7.list", digest)
	// The clone's own row, so a system it leaves out is skipped here as on a push.
	p := newPlant(t, spec{members: realRow(t, "names"), budgets: limit("names", 60)})
	base := commitAll(t, p.dir, "the base names "+word+", and is not pushed")
	commitAll(t, p.dir, "a commit that names "+word)
	out, _ := p.run(t, nil, "names", "BASE="+base, "R7LIST="+list)
	short := gitIn(t, p.dir, "rev-parse", "--short", "HEAD")
	if rc := strings.TrimSpace(p.result("names.rc")); rc != "1" || !strings.Contains(out, short) || strings.Contains(out, word) {
		t.Errorf("a message naming the word: exit %q, want 1 naming %s and never the word\n%s", rc, short, out)
	}
	gitIn(t, p.dir, "commit", "-q", "--amend", "--allow-empty", "-m", "a commit that names nobody")
	out, _ = p.run(t, nil, "names", "BASE="+base, "R7LIST="+list)
	if rc := strings.TrimSpace(p.result("names.rc")); rc != "0" {
		t.Errorf("the control, a clean message past a base that names the word: exit %q, want 0\n%s", rc, out)
	}

	// A drain: the base commit is on origin, so only what follows it is read, though BASE is HEAD.
	gitIn(t, p.dir, "update-ref", "refs/remotes/origin/main", base)
	drain := pushEnv(filepath.Join(isolate.TempDir(t), "no-skein"), "HATCH_HOOK_FULL=0", pushed("refs/heads/drain-2026-12-04-25g"))
	out, _ = p.run(t, drain, "names", "BASE=HEAD", "R7LIST="+list)
	if rc := strings.TrimSpace(p.result("names.rc")); rc != "0" {
		t.Errorf("a drain whose new messages are clean: exit %q, want 0\n%s", rc, out)
	}
	commitAll(t, p.dir, "a merge on the drain that names "+word)
	out, _ = p.run(t, drain, "names", "BASE=HEAD", "R7LIST="+list)
	short = gitIn(t, p.dir, "rev-parse", "--short", "HEAD")
	if rc := strings.TrimSpace(p.result("names.rc")); rc != "1" || !strings.Contains(out, short) || strings.Contains(out, word) {
		t.Errorf("a drain's own commit naming the word: exit %q, want 1 naming %s and never the word\n%s", rc, short, out)
	}
}

// realRow is id's line in the clone's gate/members.yaml.
func realRow(t *testing.T, id string) string {
	t.Helper()
	for l := range strings.Lines(read(t, "gate/members.yaml")) {
		if strings.Contains(l, "{id: "+id+",") {
			return l
		}
	}
	t.Fatalf("gate/members.yaml has no member %s", id)
	return ""
}

// The names check is skipped on no system: a push that reaches the public repo
// with its messages unread cannot be taken back.
func TestTheNamesCheckIsSkippedOnNoSystem(t *testing.T) {
	t.Parallel()
	for _, goos := range []string{"darwin", "linux", "windows", "freebsd"} {
		var out, errs strings.Builder
		c := cfg{members: filepath.Join(root(t), "gate", "members.yaml"), out: isolate.TempDir(t)}
		if code := skip(c, "names", goos, push{kind: "branch"}, &lines{w: &out}, &lines{w: &errs}); code != 1 {
			t.Errorf("on %s the names check is skipped (exit %d): %s%s", goos, code, out.String(), errs.String())
		}
	}
}

// Where the names check can't read the messages, the push is refused and says
// that, and not that a message names a word.
func TestANamesCheckThatCannotRunRefusesAndSaysSo(t *testing.T) {
	t.Parallel()
	p := newPlant(t, spec{members: realRow(t, "names"), budgets: limit("names", 60)})
	commitAll(t, p.dir, "the base")
	commitAll(t, p.dir, "a clean message")
	for name, vars := range map[string][]string{
		"no list":          {"BASE=HEAD~1", "R7LIST=" + filepath.ToSlash(filepath.Join(isolate.TempDir(t), "none.list"))},
		"a base not there": {"BASE=no-such-rev", "R7LIST=" + filepath.ToSlash(write(t, isolate.TempDir(t), "r7.list", ""))},
	} {
		out, _ := p.run(t, nil, "names", vars...)
		rc := strings.TrimSpace(p.result("names.rc"))
		if rc == "0" || rc == "" || !strings.Contains(out, "names: could not check") || strings.Contains(out, "names a private word") {
			t.Errorf("%s: exit %q, want a refusal saying it could not check\n%s", name, rc, out)
		}
	}
}

// hookFaults is what is wrong with a hook's text: it is one line that runs
// hatch hook <name>, whose task is the Taskfile's tier of the same name.
func hookFaults(name, text string) []string {
	var code []string
	for l := range strings.SplitSeq(text, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			code = append(code, l)
		}
	}
	if len(code) != 1 {
		return []string{name + " holds " + strconv.Itoa(len(code)) + " lines of code, not one"}
	}
	var bad []string
	if !strings.HasPrefix(code[0], "GOWORK=off exec go tool -modfile=tools/hatch.mod hatch hook "+name+" ") {
		bad = append(bad, name+" does not run hatch hook "+name+" from the pinned hatch")
	}
	// The task runs in a results folder of the hook's own (hookdir_test.go).
	if !strings.HasSuffix(code[0], " -- env SKEIN_GATE_DIR=gate-"+strings.TrimPrefix(name, "pre-")+" go tool -modfile=tools/task.mod task "+name) {
		bad = append(bad, name+"'s task is not the Taskfile's "+name+" tier")
	}
	if name == "pre-push" && !strings.Contains(code[0], " --full-when refs/heads/main ") {
		bad = append(bad, "pre-push does not make a push to main full")
	}
	return bad
}

// Test 4: each hook is one committed line that hands its tier to
// go-task under hatch hook, committed as a program.
//
// What it costs when this fails: a hook grows its own logic again, which no
// tier holds and no test of the Taskfile reaches.
func TestEachHookIsOneHatchLine(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"pre-commit", "pre-push"} {
		for _, f := range hookFaults(name, read(t, "hooks/"+name)) {
			t.Error(f)
		}
		out, code := isolate.Exec(t, root(t), nil, "", "git", "ls-files", "-s", "hooks/"+name)
		if code != 0 || !strings.HasPrefix(out, "100755 ") {
			t.Errorf("hooks/%s is not committed as a program: %q", name, out)
		}
	}
	good := read(t, "hooks/pre-push")
	if got := hookFaults("pre-push", good+"echo a second line\n"); len(got) == 0 {
		t.Error("the control: a hook with a second line of code passes")
	}
	if got := hookFaults("pre-push", strings.Replace(good, " --full-when refs/heads/main", "", 1)); len(got) == 0 {
		t.Error("the control: a pre-push with no --full-when passes")
	}
}

// Test (e2e's red on drain 25g): a drain branch's push
// (refs/heads/drain-*) runs gofmt over the module, the secrets scan, the new
// commits' messages and the merges' subjects alone, as the old hook's scripts/check-drain did with the
// first two, since the drain's proof is its own check; a drain is where merges
// are made, so their subjects are read there too. A branch ref runs the branch tier, and a drain pushed with main is
// full: more, never less. The pre-push task's route is planted to say which
// tier it ran; the control is the route with DRAIN taken out, under which the
// drain runs the branch tier.
//
// What it costs when this fails: every drain push runs the branch tier's 27
// members at their 60 s budgets and is refused at load, with nothing failed.
func TestADrainPushRunsOnlyGofmtAndTheSecretsScan(t *testing.T) {
	t.Parallel()
	if got := deps(t, "tier-drain"); strings.Join(got, " ") != "fmt secrets names merge-subjects" {
		t.Errorf("tier-drain runs %v, want fmt, secrets, names and merge-subjects alone", got)
	}
	route := "RUN: '{{if .DRAIN}}tier-drain{{else}}tier-pre-push{{end}}'"
	drain, branch, main := pushed("refs/heads/drain-2026-12-04-25g"), pushed("refs/heads/x"), pushed("refs/heads/main")
	both := drain + " " + strings.TrimPrefix(main, "HATCH_HOOK_REFS=")
	for _, c := range []struct {
		name, route string
		env         []string
		want        string
	}{
		{"a drain ref", route, []string{"HATCH_HOOK_FULL=0", drain}, "ran drain"},
		{"the control: a branch ref", route, []string{"HATCH_HOOK_FULL=0", branch}, "ran branch"},
		{"the control: a drain and main in one push", route, []string{"HATCH_HOOK_FULL=1", both}, "ran branch full=1"},
		{"the control: no DRAIN in the route", "RUN: '{{if false}}tier-drain{{else}}tier-pre-push{{end}}'", []string{"HATCH_HOOK_FULL=0", drain}, "ran branch"},
	} {
		p := newPlant(t, spec{
			edit: func(s string) string {
				if !strings.Contains(s, route) {
					t.Fatal("the pre-push task has no drain route")
				}
				return strings.Replace(s, route, strings.NewReplacer("tier-drain", "said-drain", "tier-pre-push", "said-branch").Replace(c.route), 1)
			},
			tasks: "  said-drain:\n    cmds: ['echo ran drain']\n  said-branch:\n    cmds: ['echo ran branch{{if .FULL}} full={{.FULL}}{{end}}']\n",
		})
		out, code := p.run(t, pushEnv(filepath.Join(t.TempDir(), "no-skein"), c.env...), "pre-push")
		if code != 0 || !strings.Contains(out, c.want+"\n") {
			t.Errorf("%s: exit %d, want %q\n%s", c.name, code, c.want, out)
		}
	}
}

// Test (the hub's addition): the path that broke, end to end. A
// push of a refs/heads/drain-* ref through the clone's own hooks/pre-push, the
// pinned hatch and go-task, reaches the drain tier alone; a branch ref reaches
// the branch tier. The plant's route stands in tasks that say which tier ran;
// the control is the route with DRAIN taken out, as the hook was before, under
// which the drain push reaches the branch tier.
//
// What it costs when this fails: the Taskfile routes a drain on paper and the
// hook still hands it the branch tier, and every drain push is refused at load.
func TestADrainPushThroughTheHookReachesTheDrainTierAlone(t *testing.T) {
	t.Parallel()
	route := "RUN: '{{if .DRAIN}}tier-drain{{else}}tier-pre-push{{end}}'"
	files := map[string]string{".gitignore": "/out/\n/gate-helper\n/.tools/\n"}
	// The task hatch starts gets no module cache of the test's (hatch keeps no GOMODCACHE and
	// sets GOENV=off), so a go tool there would fetch and build go-task in every case, about 50 s
	// at load. A go first on PATH runs the package's copies of the pinned hatch and go-task, and
	// the go after it for all else, with PATH as it was: hatch run by go tool would find go's own
	// folder first on its PATH and hand the task the real go, never this one.
	shim := t.TempDir()
	program(t, shim, "go", "#!/bin/sh\ncase \"$1 $2 $3\" in\n"+
		"'tool -modfile=tools/hatch.mod hatch') shift 3; exec "+filepath.ToSlash(hatchBin(t))+" \"$@\" ;;\n"+
		"'tool -modfile=tools/task.mod task') shift 3; exec "+filepath.ToSlash(taskBin(t))+" \"$@\" ;;\nesac\n"+
		"s='"+shim+"'\ncase \":$PATH:\" in *\":$s:\"*) p=\":$PATH:\"; p=\"${p%%:\"$s\":*}:${p#*:\"$s\":}\"; p=${p#:}; PATH=${p%:} ;; esac\n"+
		"exec go \"$@\"\n")
	path := "PATH=" + shim + string(os.PathListSeparator) + os.Getenv("PATH")
	for _, f := range []string{"hooks/pre-commit", "hooks/pre-push", "tools/hatch.mod", "tools/hatch.sum", "tools/task.mod", "tools/task.sum", "go.mod", "go.sum"} {
		files[f] = read(t, f)
	}
	for _, c := range []struct {
		name, ref, route, want string
	}{
		{"a drain ref", "refs/heads/drain-2026-12-04-25g", route, "ran drain"},
		{"the control: a branch ref", "refs/heads/x", route, "ran branch"},
		{"the control: the hook as it was, no DRAIN", "refs/heads/drain-2026-12-04-25g", "RUN: '{{if false}}tier-drain{{else}}tier-pre-push{{end}}'", "ran branch"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			hookCase(t, hookPlant{files: files, path: path, route: route}, c.ref, c.route, c.want)
		})
	}
}

// A hookPlant is what every hookCase shares: the plant's files, the PATH the hook runs
// under and the pre-push task's route as the Taskfile writes it.
type hookPlant struct {
	files       map[string]string
	path, route string
}

// hookCase pushes ref through the plant's hooks/pre-push with the pre-push task's route
// replaced by newRoute, its tiers standing in tasks that say which ran, and wants want alone.
func hookCase(t *testing.T, hp hookPlant, ref, newRoute, want string) {
	t.Helper()
	{
		p := newPlant(t, spec{
			files: hp.files,
			edit: func(s string) string {
				if !strings.Contains(s, hp.route) {
					t.Fatal("the pre-push task has no drain route")
				}
				return strings.Replace(s, hp.route, strings.NewReplacer("tier-drain", "said-drain", "tier-pre-push", "said-branch").Replace(newRoute), 1)
			},
			tasks: "  said-drain:\n    cmds: ['echo ran drain']\n  said-branch:\n    cmds: ['echo ran branch']\n",
		})
		sha := commitAll(t, p.dir, "the plant")
		remote := t.TempDir()
		gitIn(t, remote, "init", "-q", "--bare")
		stdin := "refs/heads/x " + sha + " " + ref + " " + strings.Repeat("0", 40) + "\n"
		out, code := isolate.Exec(t, p.dir, pushEnv(filepath.Join(t.TempDir(), "no-skein"), hp.path), stdin, "sh", "hooks/pre-push", "origin", remote)
		if code != 0 || !strings.Contains(out, want) || strings.Contains(out, map[string]string{"ran drain": "ran branch", "ran branch": "ran drain"}[want]) {
			t.Errorf("exit %d, want %q alone\n%s", code, want, out)
		}
	}
}

// A branch push reads its change against the nearest of origin/main and the
// origin drain branches: a branch stacked on a drain reads against that
// drain, and a branch off main against main, past a drain that landed and
// one beside it. Only the drains that hold one of the branch's own commits
// are counted, which a push at load 20 took 36 s to do for every drain.
//
// What it costs when this fails: a stacked branch lints and scans all its
// drain holds again, or every push waits half a minute before its members.
func TestABranchPushReadsAgainstTheNearestDrain(t *testing.T) {
	t.Parallel()
	p := newPlant(t, spec{tasks: "  pb:\n    cmds: ['echo base={{.BASE}}']\n"})
	main := commitAll(t, p.dir, "main")
	gitIn(t, p.dir, "update-ref", "refs/remotes/origin/main", main)
	gitIn(t, p.dir, "update-ref", "refs/remotes/origin/drain-landed", main)
	gitIn(t, p.dir, "checkout", "-q", "-b", "beside")
	gitIn(t, p.dir, "update-ref", "refs/remotes/origin/drain-beside", commitAll(t, p.dir, "beside"))
	gitIn(t, p.dir, "checkout", "-q", "-b", "drain", main)
	gitIn(t, p.dir, "update-ref", "refs/remotes/origin/drain-a", commitAll(t, p.dir, "a drain's merge"))
	commitAll(t, p.dir, "stacked on the drain")
	none := filepath.Join(p.dir, "no-skein")
	branch := []string{"HATCH_HOOK_FULL=0", pushed("refs/heads/x")}
	base := func() string {
		out, code := p.run(t, pushEnv(none, branch...), "pb")
		if code != 0 {
			t.Fatalf("exit %d\n%s", code, out)
		}
		_, b, _ := strings.Cut(out, "base=")
		return strings.TrimSpace(b)
	}
	if got := base(); got != "origin/drain-a" {
		t.Errorf("a branch stacked on drain-a reads against %q, want origin/drain-a", got)
	}
	gitIn(t, p.dir, "checkout", "-q", "-b", "off-main", main)
	commitAll(t, p.dir, "off main")
	if got := base(); got != "origin/main" {
		t.Errorf("the control: a branch off main reads against %q, want origin/main", got)
	}
}
