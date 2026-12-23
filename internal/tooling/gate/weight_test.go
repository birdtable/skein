package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/gate/gatefile"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// compilerWords are what a task's block runs when it starts a compiler or a
// test: go's own, the gate's go list of four systems, golangci-lint's
// type-check, the test runners.
func compilerWords() []string {
	return []string{"go test", "go list", "go vet", "go build", "{{.GOLANGCI}}", "{{.GOTESTSUM}}", "{{.HATCH}} tests", "{{.GATE}} osfiles", "{{.G}} repotests"}
}

// lightMembers is the ids a light branch push runs: the fast members less
// those w leaves to the hosted run.
func lightMembers(ms []gatefile.Member, w weight) []string {
	return slices.DeleteFunc(fastMembers(ms), w.light)
}

// compilersOnALightPush is each member a light push runs whose task in
// taskfile starts a compiler or a test, with the word that does.
func compilersOnALightPush(ms []gatefile.Member, taskfile string) []string {
	var out []string
	w := readWeight(env(map[string]string{pushGateVar: "light"}), ms)
	for _, id := range lightMembers(ms, w) {
		m := ms[slices.IndexFunc(ms, func(m gatefile.Member) bool { return m.ID == id })]
		b := taskBlock(taskfile, m.Run)
		for _, word := range compilerWords() {
			if strings.Contains(b, word) {
				out = append(out, id+" ("+word+")")
			}
		}
		if slices.Contains(testKinds(), m.Kind) {
			out = append(out, id+" (kind "+m.Kind+")")
		}
	}
	return out
}

// env is a getenv over vars alone.
func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

// Test (the operator, 16 Dec: the push hook's weight is a machine's): a
// light push runs the members that start no compiler alone, the commit
// tier's, armed, names, merge-subjects, the read-only scans, secrets and
// actionlint, and leaves repo-checks, new-tests, os-files and lint to the
// hosted run; a full one, the default, runs today's branch members, which
// TestABranchPushRunsOnlyTheFastGates holds by name. The drive takes
// compiles off lint's row, and a light push runs lint's type-check again.
//
// What it costs when this fails: a light machine's push starts a compiler
// at load 16 and queues the teams behind it, or a full one leaves a check out.
func TestALightPushLeavesOnlyTheCompilersToHostedCI(t *testing.T) {
	t.Parallel()
	text, taskfile := read(t, "gate/members.yaml"), read(t, "Taskfile.yml")
	members := func(text string) []gatefile.Member {
		p := filepath.Join(isolate.TempDir(t), "members.yaml")
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		ms, err := gatefile.Members(p)
		if err != nil {
			t.Fatal(err)
		}
		return ms
	}
	ms := members(text)
	w := readWeight(env(map[string]string{pushGateVar: "light"}), ms)
	if want := []string{"repo-checks", "new-tests", "os-files", "lint"}; !slices.Equal(w.hosted, want) || w.unread != "" {
		t.Errorf("a light push leaves %v to hosted CI (unread %q), want %v", w.hosted, w.unread, want)
	}
	want := []string{"markers", "fmt", "secrets-staged", "armed", "names", "merge-subjects", "register-placeholder", "golden-ticket", "budget-rise",
		"tempdirs", "os-words", "secrets", "actionlint"}
	if got := lightMembers(ms, w); !slices.Equal(got, want) {
		t.Errorf("a light push runs %v, want %v", got, want)
	}
	if got := compilersOnALightPush(ms, taskfile); len(got) > 0 {
		t.Errorf("a light push runs %v, each starting a compiler or a test: mark it compiles: true", got)
	}
	if full := readWeight(env(configAt(t, isolate.TempDir(t), "")), ms); full.hosted != nil || full.unread != "" {
		t.Errorf("with nothing set, the push leaves %v to hosted CI (unread %q), want none", full.hosted, full.unread)
	}
	row := regexp.MustCompile(`(?m)^  - \{id: lint, tier: pre-push,.*$`).FindString(text)
	drive := strings.Replace(text, row, strings.Replace(row, ", compiles: true", "", 1), 1)
	if row == "" || drive == text || len(compilersOnALightPush(members(drive), taskfile)) == 0 {
		t.Errorf("the drive, lint without compiles: a light push does not run its type-check, so the test cannot tell:\n%s", row)
	}
}

// The weight is SKEIN_PUSH_GATE's for one push, else machine.toml's [push]
// in skein's config folder, else full. push.hosted names the members a light
// push leaves out, so a machine may put lint back; a setting that cannot be
// read, a word the gate does not know or an id that starts no compiler runs
// the push full and says why.
//
// What it costs when this fails: a light machine's push compiles anyway, a
// person's one full push is light, or a broken setting leaves checks out.
func TestTheWeightIsTheEnvironmentsThenMachineTomls(t *testing.T) {
	t.Parallel()
	ms := []gatefile.Member{
		{ID: "names", Tier: "pre-push"},
		{ID: "pc", Tier: "pre-push", Compiles: true},
		{ID: "pl", Tier: "pre-push", Compiles: true},
		{ID: "pf", Tier: "pre-push", Compiles: true, Full: true},
	}
	cases := []struct {
		name, toml, env string
		hosted          []string
		from, unread    string
	}{
		{"no machine.toml, nothing set", "", "", nil, "machine.toml's push.gate", ""},
		{"machine.toml light", "[push]\ngate = \"light\"\n", "", []string{"pc", "pl"}, "machine.toml's push.gate", ""},
		{"machine.toml full", "[push]\ngate = \"full\"\n", "", nil, "machine.toml's push.gate", ""},
		{"machine.toml light, lint back", "[push]\ngate = \"light\"\nhosted = [\"pc\"]\n", "", []string{"pc"}, "machine.toml's push.gate and push.hosted", ""},
		{"the environment beats machine.toml: full", "[push]\ngate = \"light\"\n", "full", nil, "SKEIN_PUSH_GATE=full", ""},
		{"the environment beats machine.toml: light", "[push]\ngate = \"full\"\n", "light", []string{"pc", "pl"}, "SKEIN_PUSH_GATE=light", ""},
		{"the environment with no machine.toml", "", "light", []string{"pc", "pl"}, "SKEIN_PUSH_GATE=light", ""},
		{"the environment past a broken machine.toml", "[push]\ngate = 3\n", "light", []string{"pc", "pl"}, "SKEIN_PUSH_GATE=light", ""},
		{"a word the gate does not know", "", "heavy", nil, "", `SKEIN_PUSH_GATE: "heavy" is not one of full, light`},
		{"a broken machine.toml", "[push]\ngate = \"heavy\"\n", "", nil, "", `push.gate: "heavy" is not one of full, light`},
		{"hosted names a check that starts no compiler", "[push]\ngate = \"light\"\nhosted = [\"names\"]\n", "", nil, "", `push.hosted names "names", and a light push leaves out only pc, pl`},
	}
	for _, c := range cases {
		cfg := isolate.TempDir(t)
		if c.toml != "" {
			writeMachine(t, cfg, c.toml)
		}
		w := readWeight(env(configAt(t, cfg, c.env)), ms)
		if !slices.Equal(w.hosted, c.hosted) || (c.unread == "" && w.from != c.from) || !strings.Contains(w.unread, c.unread) || (c.unread == "") != (w.unread == "") {
			t.Errorf("%s: %+v; want hosted %v from %q, unread %q", c.name, w, c.hosted, c.from, c.unread)
		}
	}
}

// Through the Taskfile: a branch push the hook runs (HATCH_HOOK_REFS) on a
// light machine skips a member marked compiles, saying it is left to hosted
// CI, and runs the others; the summary names what it left out. A person's
// run of the member by hand runs it, and SKEIN_PUSH_GATE=full reaches the
// gate through go-task and runs it too. The push to main is full, a kind the
// weight never reads (TestAPushIsFullOnMainOrAVTagAndABranchPushElsewhere),
// and the setting's order is TestTheWeightIsTheEnvironmentsThenMachineTomls's.
//
// What it costs when this fails: machine.toml says light and the hook
// compiles anyway, or task new-tests by hand on a light machine runs nothing.
func TestALightPushSkipsItsCompilersUnderTheHookAlone(t *testing.T) {
	t.Parallel()
	p := newPlant(t, spec{
		tasks: "  pc:\n    cmds: [{task: member, vars: {ID: pc, CMD: 'echo ran'}}]\n" +
			"  pn:\n    cmds: [{task: member, vars: {ID: pn, CMD: 'echo ran'}}]\n" +
			"  both:\n    deps: [pc, pn]\n",
		members: member("pc", "pre-push", 1, ", compiles: true") + member("pn", "pre-push", 1, ""),
		budgets: limit("pc", 30) + limit("pn", 30),
	})
	cfg := isolate.TempDir(t)
	writeMachine(t, cfg, "[push]\ngate = \"light\"\n")
	none := filepath.Join(isolate.TempDir(t), "no-skein")
	light := []string{"XDG_CONFIG_HOME=" + cfg, "LOCALAPPDATA=" + cfg}
	branch := []string{"HATCH_HOOK_FULL=0", pushed("refs/heads/x")}
	cases := []struct {
		name string
		env  []string
		ran  map[string]bool
	}{
		{"a light machine's branch push", append(slices.Clone(light), branch...), map[string]bool{"pc": false, "pn": true}},
		{"the control: SKEIN_PUSH_GATE=full on it", append(append(slices.Clone(light), branch...), "SKEIN_PUSH_GATE=full"), map[string]bool{"pc": true, "pn": true}},
		{"the control: a run by hand on it", light, map[string]bool{"pc": true, "pn": true}},
	}
	for _, c := range cases {
		out, code := p.run(t, pushEnv(none, c.env...), "both")
		if code != 0 {
			t.Fatalf("%s: exit %d\n%s", c.name, code, out)
		}
		for _, id := range []string{"pc", "pn"} {
			ran, skipped := p.result(id+".rc") != "", p.result(id+".skipped")
			if ran != c.ran[id] || (!ran && !strings.HasPrefix(skipped, hostedCI+": this machine's push is light")) {
				t.Errorf("%s: %s ran %v, skipped %q; want ran %v\n%s", c.name, id, ran, skipped, c.ran[id], out)
			}
			if ran {
				continue
			}
			sum, _ := isolate.Exec(t, p.dir, nil, "", p.gate, "-out", filepath.Join(p.dir, "out"), "-members", filepath.Join(p.dir, "members.yaml"), "summary", "pre-push")
			if !strings.Contains(sum, hostedCI+": "+id+"; this machine's push is light") {
				t.Errorf("%s: the summary does not name %s as left to hosted CI:\n%s", c.name, id, sum)
			}
		}
	}
}

// Through the Taskfile, on a branch push the hook runs: an unread push gate,
// and a gate skip that fails, leave the members marked compiles out and say
// so; the others run. A run by hand runs them all, whatever the setting.
//
// What it costs when this fails: a light machine compiles and tests for
// minutes because its setting could not be read.
func TestAnUnreadGateOrAFailedSkipLeavesTheTestMembersOut(t *testing.T) {
	t.Parallel()
	branch := []string{"HATCH_HOOK_FULL=0", pushed("refs/heads/x")}
	broken := func(taskfile string) string {
		return strings.ReplaceAll(taskfile, "{{.G}} skip {{.ID}}", "{{.G}} skip-broken {{.ID}}")
	}
	for _, c := range []struct {
		name, toml, says string
		edit             func(string) string
		env              []string
		ran              bool
	}{
		{"an unread setting", "[push]\ngate = \"heavy\"\n", "the push gate is unread", nil, branch, false},
		{"a failed gate skip", "", "gate skip failed", broken, branch, false},
		{"the control: a run by hand with an unread setting", "[push]\ngate = \"heavy\"\n", "", nil, nil, true},
		{"the control: a run by hand with a failed gate skip", "", "", broken, nil, true},
	} {
		p := newPlant(t, spec{
			tasks: "  pc:\n    cmds: [{task: member, vars: {ID: pc, CMD: 'echo ran'}}]\n" +
				"  pn:\n    cmds: [{task: member, vars: {ID: pn, CMD: 'echo ran'}}]\n" +
				"  both:\n    deps: [pc, pn]\n",
			members: member("pc", "pre-push", 1, ", compiles: true") + member("pn", "pre-push", 1, ""),
			budgets: limit("pc", 30) + limit("pn", 30),
			edit:    c.edit,
		})
		cfg := isolate.TempDir(t)
		if c.toml != "" {
			writeMachine(t, cfg, c.toml)
		}
		none := filepath.Join(isolate.TempDir(t), "no-skein")
		out, code := p.run(t, pushEnv(none, append([]string{"XDG_CONFIG_HOME=" + cfg, "LOCALAPPDATA=" + cfg}, c.env...)...), "both")
		if code != 0 || p.result("pn.rc") == "" || (p.result("pc.rc") != "") != c.ran {
			t.Errorf("%s: exit %d, pn ran %v, pc ran %v, want pc ran %v\n%s", c.name, code, p.result("pn.rc") != "", p.result("pc.rc") != "", c.ran, out)
			continue
		}
		if c.ran {
			continue
		}
		sum, _ := isolate.Exec(t, p.dir, nil, "", p.gate, "-out", filepath.Join(p.dir, "out"), "-members", filepath.Join(p.dir, "members.yaml"), "summary", "pre-push")
		if !strings.Contains(sum, hostedCI+": pc; "+c.says) {
			t.Errorf("%s: the summary does not say %q of pc:\n%s", c.name, c.says, sum)
		}
	}
}

// A gate skip that failed over a members file that can't be read leaves out
// only the members that run tests. Every other check runs: the scans and the
// names check start no test, and a push must not pass unscanned.
//
// What it costs when this fails: a broken members file pushes a secret or a
// name no one looked for.
func TestABrokenMembersFileLeavesOutOnlyTheTestMembers(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	c := cfg{out: dir, members: filepath.Join(dir, "no-members.yaml")}
	for id, want := range map[string]int{"new-tests": 0, "repo-checks": 0, "secrets": 1, "secrets-staged": 1, "names": 1, "fmt": 1, "lint": 1} {
		var out, errs strings.Builder
		if got := left(c, id, hookPush, &lines{w: &out}, &lines{w: &errs}); got != want {
			t.Errorf("%s: left is %d, want %d:\n%s%s", id, got, want, out.String(), errs.String())
		}
	}
}

// configAt is an environment whose config folder is under cfg, with the push gate's
// variable as given and a home of the case's own. Windows reads LOCALAPPDATA and
// USERPROFILE where the rest read XDG_CONFIG_HOME and HOME.
func configAt(t *testing.T, cfg, gate string) map[string]string {
	t.Helper()
	home := isolate.TempDir(t)
	return map[string]string{"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": cfg, "LOCALAPPDATA": cfg, pushGateVar: gate}
}

// writeMachine writes text as machine.toml in skein's folder under the config folder cfg.
func writeMachine(t *testing.T, cfg, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(cfg, "skein"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "skein", "machine.toml"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}
