package main

import (
	"fmt"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// goMod is a plant's module, for planted Go packages its members test.
const goMod = "module example.com/plant\n\ngo 1.27\n"

// Test 5: a tier runs every member past the first red, and its summary
// lists the red ones cheapest first, then the skipped ones with their reasons,
// and fails.
//
// What it costs when this fails: a push stops at the lint and says nothing of
// the tests behind it, so each red costs another push, or the dearest failure
// is listed first and the quick fix is found last.
func TestATierRunsPastARedAndListsTheCheapestFirst(t *testing.T) {
	t.Parallel()
	p := newPlant(t, spec{
		tasks: `  tier:
    deps: [dear-red, cheap-red, fine, elsewhere]
    cmds: [{task: summary, vars: {TIER: pre-push}}]
  green:
    deps: [fine]
    cmds: [{task: summary, vars: {TIER: pre-commit}}]
  dear-red: {cmds: [{task: member, vars: {ID: dear-red, CMD: 'echo starting; echo "--- FAIL: TestDear (0.00s)"; exit 4'}}]}
  cheap-red: {cmds: [{task: member, vars: {ID: cheap-red, CMD: 'false'}}]}
  fine: {cmds: [{task: member, vars: {ID: fine, CMD: 'echo ran > fine.txt'}}]}
  elsewhere: {cmds: [{task: member, vars: {ID: elsewhere, CMD: 'exit 9'}}]}
`,
		members: member("fine", "pre-commit", 5, "") + member("dear-red", "pre-push", 50, "") + member("cheap-red", "pre-push", 1, "") +
			"  - {id: elsewhere, tier: pre-push, kind: other, run: elsewhere, cost: 2, os: [plan9], net: false}\n",
		budgets: limit("fine", 30) + limit("dear-red", 30) + limit("cheap-red", 30) + limit("elsewhere", 30),
	})
	out, code := p.run(t, nil, "tier", "LOAD=1000")
	if code == 0 {
		t.Errorf("a tier with two red members exited 0:\n%s", out)
	}
	for id, want := range map[string]string{"dear-red": "4\n", "cheap-red": "1\n", "fine": "0\n"} {
		if got := p.result(id + ".rc"); got != want {
			t.Errorf("%s left exit %q, want %q: every member runs past a red\n%s", id, got, want, out)
		}
	}
	if !regexp.MustCompile(`(?s)red, cheapest first:.*cheap-red \(cost 1\).*dear-red \(cost 50\).*skipped:.*elsewhere: it does not run on \w+ \(it runs on plan9\)`).MatchString(out) {
		t.Errorf("the summary does not list cheap-red, then dear-red, then elsewhere skipped with its reason:\n%s", out)
	}
	if !strings.Contains(out, "pre-push: 4 members, 2 red, 1 skipped; red: cheap-red, dear-red") {
		t.Errorf("the summary does not count 4 members, 2 red, 1 skipped and name the red ones:\n%s", out)
	}
	// Each red member says its first failing line, where it printed one, and names its judge.
	if !regexp.MustCompile(`(?s)dear-red \(cost 50\)[^\n]*\n[^\n]*first failing line: --- FAIL: TestDear \(0\.00s\)\n[^\n]*task run IDS=dear-red judges it`).MatchString(out) {
		t.Errorf("the summary does not give dear-red's first failing line and its judge:\n%s", out)
	}
	if !strings.Contains(out, "task run IDS=cheap-red judges it") {
		t.Errorf("the summary does not name cheap-red's judge:\n%s", out)
	}
	// The control: the same machinery over a green member passes.
	if out, code := p.run(t, nil, "green", "LOAD=1000"); code != 0 || !strings.Contains(out, "pre-commit: 1 members, 0 red, 0 skipped") {
		t.Errorf("a tier of one green member: exit %d\n%s", code, out)
	}
}

// slowPlant is a plant whose member slow runs a Go test that sleeps 3 s, over
// a 1 s limit, through hatch tests as the Taskfile's test members do.
func slowPlant(t *testing.T) plant {
	t.Helper()
	return newPlant(t, spec{
		tasks: `  slow-tier:
    deps: [slow]
    cmds: [{task: summary, vars: {TIER: pre-push}}]
  slow:
    vars: *tools
    cmds:
      - task: member
        vars:
          ID: slow
          JSON: '1'
          CMD: '{{.HATCH}} tests --timeout 60s --red-when failed,none-ran --green-word ok --red-word FAIL --json {{.OUT}}/slow.json -count=1 ./slow'
`,
		members: member("slow", "pre-push", 5, ""),
		budgets: limit("slow", 1),
		files: map[string]string{
			"go.mod": goMod,
			"slow/slow_test.go": "package slow\n\nimport (\n\t\"testing\"\n\t\"time\"\n)\n\n" +
				"func TestSleepsPastItsLimit(t *testing.T) { time.Sleep(3 * time.Second) }\n",
		},
	})
}

// Test 6: a member over its limit is red, and its slowest tests are
// named; on a box loaded past the limit's load, the same time is not
// measured, never judged by a higher limit (R6). Each case sets the load the
// verdict reads past, so neither waits on what the machine is doing.
//
// What it costs when this fails: a suite grows a second at a time and no push
// says so, or a loaded Mac turns every push red and a limit is raised to
// quiet it.
func TestAMemberOverItsLimitIsRedAndALoadedBoxIsNotMeasured(t *testing.T) {
	t.Parallel()
	t.Run("measured", func(t *testing.T) {
		t.Parallel()
		p := slowPlant(t)
		out, code := p.run(t, nil, "slow-tier", "LOAD=1000", "BUSY=")
		if code == 0 || !strings.Contains(out, "slow               red: over its limit") {
			t.Errorf("a 3 s test against a 1 s limit: exit %d, want red over its limit\n%s", code, out)
		}
		if !strings.Contains(out, "TestSleepsPastItsLimit") {
			t.Errorf("the red member's slowest test is not named:\n%s", out)
		}
		if p.result("slow.rc") != "0\n" {
			t.Errorf("the planted test itself passes; its exit was %q", p.result("slow.rc"))
		}
	})
	t.Run("loaded", func(t *testing.T) {
		t.Parallel()
		p := slowPlant(t)
		out, code := p.run(t, nil, "slow-tier", "LOAD=0.001", "BUSY=0.000001")
		if code != 0 || !strings.Contains(out, "ok, "+excused) {
			t.Errorf("the same member, with the load past its limit's: exit %d, want ok, %s\n%s", code, excused, out)
		}
	})
}

// A member's time is forgiven with the load above 0.7 of the CPUs, not above
// all of them: on a machine whose load sits at 9 to 16 on 11 cores while agents
// build, a limit at the CPU count forgave nothing and a sound push was refused
// for the machine's busyness. The benches that refuse to measure above the CPU
// count keep the count itself. The control is the Taskfile with the old limit,
// which says the CPU count and so fails this test.
//
// What it costs when this fails: a push is red for a loaded machine, and a
// builder re-pushes until the load happens to dip.
func TestAMembersLoadLimitIsAMarginBelowTheCPUs(t *testing.T) {
	t.Parallel()
	const show = `  show-load:
    cmds: ['echo "load={{.LOAD}} cpus={{.CPUS}}"']
`
	want := fmt.Sprintf("load=%.1f cpus=%d", float64(runtime.NumCPU())*0.7, runtime.NumCPU())
	out, code := newPlant(t, spec{tasks: show}).run(t, nil, "show-load")
	if code != 0 || !strings.Contains(out, want) {
		t.Errorf("the default limit: exit %d, want %q\n%s", code, want, out)
	}
	old := newPlant(t, spec{tasks: show, edit: func(s string) string {
		return strings.Replace(s, `LOAD: '{{$t := mul (int .CPUS) 7}}{{div $t 10}}.{{mod $t 10}}'`, "LOAD: '{{.CPUS}}'", 1)
	}})
	if out, _ := old.run(t, nil, "show-load"); strings.Contains(out, want) {
		t.Errorf("with the limit at the CPU count the test still passes, so it holds nothing:\n%s", out)
	}
}

// emptyPlant is a plant whose member none tests a package with no tests,
// red when redWhen says.
func emptyPlant(t *testing.T, redWhen string) plant {
	t.Helper()
	return newPlant(t, spec{
		tasks: `  none-tier:
    deps: [none]
    cmds: [{task: summary, vars: {TIER: pre-push}}]
  none:
    vars: *tools
    cmds:
      - task: member
        vars:
          ID: none
          CMD: '{{.HATCH}} tests --timeout 60s --red-when ` + redWhen + ` --green-word ok --red-word FAIL ./empty'
`,
		members: member("none", "pre-push", 5, ""),
		budgets: limit("none", 60),
		files:   map[string]string{"go.mod": goMod, "empty/empty.go": "// Package empty has no tests.\npackage empty\n"},
	})
}

// Test 8: a test member whose run ran no test is red, and every test
// member of the Taskfile says so (--red-when none-ran): a selection that
// reaches nothing, or a -run that matches nothing, never passes as green.
//
// What it costs when this fails: a push is green on a run of zero tests, as
// #813's -run that matched nothing was.
func TestATestMemberThatRanNoTestIsRed(t *testing.T) {
	t.Parallel()
	for i, l := range strings.Split(read(t, "Taskfile.yml"), "\n") {
		if strings.Contains(l, "{{.HATCH}} tests") {
			if !regexp.MustCompile(`--red-when \S*none-ran`).MatchString(l) {
				t.Errorf("Taskfile.yml:%d runs hatch tests without --red-when none-ran: %s", i+1, strings.TrimSpace(l))
			}
		}
	}
	out, code := emptyPlant(t, "failed,none-ran").run(t, nil, "none-tier", "LOAD=1000")
	if code == 0 || !strings.Contains(out, "none               red: exit") {
		t.Errorf("a member that ran no test: exit %d, want red\n%s", code, out)
	}
	// The control: without none-ran, the same run is green.
	if out, code := emptyPlant(t, "failed").run(t, nil, "none-tier", "LOAD=1000"); code != 0 {
		t.Errorf("without none-ran, a run of no tests: exit %d, want 0: the control did not take\n%s", code, out)
	}
}
