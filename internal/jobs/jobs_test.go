package jobs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
)

func spec(dir string, slots int, agent string, prio int) Spec {
	return Spec{Dir: dir, Slots: slots, Poll: 2 * time.Millisecond,
		Holder: Holder{Project: "acme", Agent: agent, Priority: prio, PID: os.Getpid(), Command: "npm test"}}
}

// Dir is a job's folder below the state folder, and only a job's: a name
// that is not one, a path among them, is refused.
//
// What it costs when this fails: skein job ../x -- cmd locks and writes
// files outside the jobs folder.
func TestDirNamesOnlyAJob(t *testing.T) {
	dirs := paths.Dirs{State: "/s/skein"}
	if d, err := Dir(dirs, "heavy-test"); err != nil || d != filepath.Join(dirs.State, "jobs", "heavy-test") {
		t.Errorf("%s %v", d, err)
	}
	for _, bad := range []string{"", "../x", "Heavy", "9x", strings.Repeat("a", 41)} {
		if _, err := Dir(dirs, bad); err == nil {
			t.Errorf("%q", bad)
		}
	}
}

var heavy = map[string]roster.Job{ //nolint:gochecknoglobals // the cases' jobs, read and never changed
	"heavy-test": {Slots: 1, Commands: []string{"Bash(npm test *)", "Bash(make journeys:*)"}},
	"build":      {Slots: 2, Commands: []string{"Bash(go build *)"}},
}

// Which commands need a slot: Claude's rule form, * as any run of
// characters, a bare "npm test" under "npm test *", the legacy :* prefix,
// and never a command already wrapped.
// A job's except leaves a command out of what it takes a slot for,
// though a commands glob also matches it: gates:fast takes none and
// gates:full takes the job's, a chain is read part by part, and another job
// that matches the excepted command still takes it.
//
// What it costs when this fails: a light run (gates:fast, gates:docs) takes
// the heavy-test slot and waits behind a real one, as 26 Oct's did.
func TestMatchHonoursExcept(t *testing.T) {
	jobs := map[string]roster.Job{
		"heavy-test": {Slots: 1, Commands: []string{"Bash(npm run gates*)"}, Except: []string{"Bash(npm run gates:fast*)", "Bash(npm run gates:docs*)"}},
		"light":      {Slots: 2, Commands: []string{"Bash(npm run gates:docs*)"}},
	}
	for cmd, want := range map[string]string{
		"npm run gates:full":                "heavy-test",
		"npm run gates":                     "heavy-test",
		"npm run gates:fast":                "",
		"npm run gates:fast -- --bail":      "",
		"cd x && npm run gates:fast":        "",
		"cd x && npm run gates:full":        "heavy-test",
		"npm run gates:fast; npm run gates": "heavy-test",
		"npm run gates:docs":                "light",
	} {
		if got, _ := Match(jobs, cmd); got != want {
			t.Errorf("%q: %q, want %q", cmd, got, want)
		}
	}
	if got, _ := Match(map[string]roster.Job{"heavy-test": {Commands: jobs["heavy-test"].Commands}}, "npm run gates:fast"); got != "heavy-test" {
		t.Errorf("without except the glob catches gates:fast: %q", got)
	}
}

func TestMatchReadsThePermissionRuleForm(t *testing.T) {
	for cmd, want := range map[string]string{
		"npm test":                                        "heavy-test",
		"npm test -- --run":                               "heavy-test",
		"  npm test --watch=false  ":                      "heavy-test",
		"make journeys":                                   "heavy-test",
		"make journeys SUITE=sell":                        "heavy-test",
		"make journeystest":                               "",
		"npm testing":                                     "",
		"go build ./...":                                  "build",
		"skein job heavy-test -- npm test":                "",
		"skein --fleet f job heavy-test -- npm test":      "",
		"skein --json job heavy-test -- npm test":         "",
		"/usr/local/bin/skein job heavy-test -- npm test": "",
		"echo npm test":                                   "",
	} {
		got, _ := Match(heavy, cmd)
		if got != want {
			t.Errorf("%q: %q, want %q", cmd, got, want)
		}
	}
	if Rule("Read(*)", []string{"x"}) || !Pattern("a*b*c", []string{"aXbYc"}) || Pattern("a*b*c", []string{"aXbY"}) {
		t.Error("rule forms")
	}
	if Priority(roster.Job{}, "x", "e2e") != 1 || Priority(roster.Job{}, "x", "builder") != 0 ||
		Priority(roster.Job{First: []string{"hub"}}, "hub", "lead") != 1 || Priority(roster.Job{First: []string{}}, "e", "e2e") != 0 {
		t.Error("priority")
	}
}

// The hook's answer: a deny that names the wrapper exactly and who holds
// the slot, for a command that needs one; nothing for anything else.
func TestTheHookNamesTheWrapper(t *testing.T) {
	in := ToolUse{ToolName: "Bash"}
	in.ToolInput.Command = "npm test && npm run lint"
	since := time.Date(2026, 10, 21, 2, 14, 0, 0, time.UTC)
	out, ok := Decide(heavy, in, "/opt/skein", func(string) []Holder {
		return []Holder{{Project: "acme", Agent: "builder-3", Since: since}}
	})
	var raw map[string]map[string]string
	_ = json.Unmarshal(out, &raw)
	h := raw["hookSpecificOutput"]
	if !ok || h["hookEventName"] != "PreToolUse" || h["permissionDecision"] != "deny" ||
		!strings.Contains(h["permissionDecisionReason"], "/opt/skein job heavy-test -- npm test && npm run lint") ||
		!strings.Contains(h["permissionDecisionReason"], "acme/builder-3 since 02:14Z") {
		t.Errorf("%s", out)
	}
	in.ToolInput.Command = "npm test"
	if out, _ := Decide(heavy, in, "skein", nil); !strings.Contains(string(out), "Run it as: skein job heavy-test -- npm test\"") {
		t.Errorf("%s", out)
	}
	in.ToolInput.Command = "ls"
	if _, ok := Decide(heavy, in, "skein", nil); ok {
		t.Error("ls needs no slot")
	}
	in.ToolName = "Read"
	in.ToolInput.Command = "npm test"
	if _, ok := Decide(heavy, in, "skein", nil); ok {
		t.Error("not Bash")
	}
	if w := Wrapper(nil, "/a b/skein", "go test ./...", []Need{{Job: "x", Part: "go test ./..."}}); w != "'/a b/skein' job x -- go test ./..." {
		t.Error(w)
	}
}

// A gate after `cd x;`, `cd x &&` or a VAR=value runs bare unless each
// part of the chain is matched alone. The two commands the first user's
// agents ran bare are denied, a part already wrapped is not, and the denial
// names the part and the wrapper for the whole command.
//
// What it costs when this fails: 13 of 14 gate runs in one night began with
// a cd or an assignment and none but one held the slot.
func TestEachPartOfAChainIsMatched(t *testing.T) {
	jobs := map[string]roster.Job{"heavy-test": {Slots: 1, Commands: []string{"Bash(npm run gate*)"}}}
	for _, c := range []struct{ cmd, want string }{
		{"cd /srv/adapter; AWS_PROFILE=acme npm run gate > out.log", "heavy-test"},
		{"cd /srv/party && npm run gates > out.log", "heavy-test"},
		{"cd x\nnpm run gate", "heavy-test"},
		{"true || npm run gate", "heavy-test"},
		{"ls | npm run gate", "heavy-test"},
		{"sh -c 'cd x; npm run gate'", "heavy-test"},
		{"cd x && skein job heavy-test -- npm run gate", ""},
		{"cd x && skein job heavy-test -- sh -c 'a; npm run gate' && ls", ""},
		{"cd x && echo npm run gate", ""},
		{"echo 'unterminated", ""},
	} {
		if got, _ := Match(jobs, c.cmd); got != c.want {
			t.Errorf("%q: %q, want %q", c.cmd, got, c.want)
		}
	}
	// A line that can't be read is matched as one string, as before.
	if got, _ := Match(jobs, "npm run gate 'x"); got != "heavy-test" {
		t.Errorf("unparsed: %q", got)
	}
	in := ToolUse{ToolName: "Bash"}
	in.ToolInput.Command = "cd x; AWS_PROFILE=acme npm run gate"
	out, ok := Decide(jobs, in, "skein", nil)
	if !ok || !strings.Contains(string(out), "skein: npm run gate needs") || !strings.Contains(string(out), "Run it as: cd x; AWS_PROFILE=acme skein job heavy-test -- npm run gate") {
		t.Errorf("%s", out)
	}
}

// A command own names is never told to run inside skein job, and a wrapper an
// agent puts around one is denied, naming the part to run bare. Any other
// command the job's rule matches is still told the wrapper, and one its except
// names is told nothing, bare or wrapped.
//
// What it costs when this fails: the wrapper holds a slot while the goal's
// gates wait behind it for another, and two such wrappers hold both of the
// machine's check slots, each waiting on the other (7 runs blocked for 11
// minutes on 1 Nov, until a person stopped one).
func TestTheHookGivesNoAdviceForACommandThatTakesItsOwnSlot(t *testing.T) {
	t.Parallel()
	check := map[string]roster.Job{"check": {Slots: 2, Commands: []string{"Bash(make check*)", "Bash(*make verify)"},
		Own: []string{"Bash(make check *)", "Bash(*make verify)"}, Except: []string{"Bash(make check-fast*)"}}}
	reason := func(cmd string) (string, bool) {
		in := ToolUse{ToolName: "Bash"}
		in.ToolInput.Command = cmd
		return reasonOf(Decide(check, in, "skein", nil))
	}
	for _, cmd := range []string{
		"make check",
		"SKEIN_GATE_SET=all make check > out.log 2>&1",
		"cd /srv/acme && make check -j4; echo exit=$?",
		"/usr/bin/make verify",
		"make check-fast",
		"skein job check -- make check-fast",
	} {
		if why, ok := reason(cmd); ok {
			t.Errorf("%s takes its own slot or none and was told: %s", cmd, why)
		}
	}
	for _, cmd := range []string{
		"skein job check -- make check",
		"/opt/skein job check -- sh -c 'cd /srv/acme && make check > out.log 2>&1'",
		"skein job heavy-test -- make verify",
	} {
		why, ok := reason(cmd)
		if !ok || !strings.Contains(why, "takes the machine's slot itself. Run it bare, without skein job") {
			t.Errorf("%s wraps a command that takes its own slot and was told: %q", cmd, why)
		}
	}
	// make check-linux takes no slot of its own: the rule still holds it.
	if why, ok := reason("make check-linux"); !ok || !strings.Contains(why, "Run it as: skein job check -- make check-linux") {
		t.Errorf("make check-linux was told: %q", why)
	}
}

// The queue is the machine's, so E2E goes first from any project:
// Priority puts an e2e ahead of another project's lead, and the rule Order
// prints names the cross-project case. Each waiter's Why says where it is
// and why: the e2e first, the lead in the order asked and not in first, a
// run skein does not know the agent or kind of in the order asked, and a
// job whose first names another kind leaves the e2e in the order asked.
// The slots taking them in that order, across projects, is TestSlots'
// (internal/adapters/machine).
//
// What it costs when this fails: skein job says E2E goes first, the e2e
// waits behind another project's push gate, and a person unblocks it by
// hand.
func TestE2EGoesFirstFromAnyProjectAsThePrintedRuleSays(t *testing.T) {
	j := roster.Job{Slots: 1}
	lead := Holder{Project: "zeta", Agent: "lead", Kind: "lead"}
	e2e := Holder{Project: "acme", Agent: "e2e-1", Kind: "e2e"}
	lead.Priority, e2e.Priority = Priority(j, lead.Agent, lead.Kind), Priority(j, e2e.Agent, e2e.Kind)
	if e2e.Priority <= lead.Priority {
		t.Errorf("the e2e's priority %d is not above the lead's %d", e2e.Priority, lead.Priority)
	}

	if o := Order(j); o != "e2e first, from any fleet; then whoever asked first, across every fleet" {
		t.Errorf("the printed rule: %q", o)
	}
	for _, c := range []struct {
		j    roster.Job
		h    Holder
		want string
	}{
		{j, e2e, "goes first: e2e is in this job's first"},
		{j, lead, "waits in the order asked: lead is not in this job's first (e2e)"},
		{j, Holder{PID: 1}, "waits in the order asked: skein does not know its agent or kind (no SKEIN_AGENT or SKEIN_KIND), so it is not in this job's first (e2e)"},
		{roster.Job{First: []string{"hub"}}, Holder{Agent: "e2e-1", Kind: "e2e"}, "waits in the order asked: e2e is not in this job's first (hub)"},
		{roster.Job{First: []string{}}, e2e, "waits in the order asked"},
	} {
		h := c.h
		h.Priority = Priority(c.j, h.Agent, h.Kind)
		if got := Why(c.j, h); got != c.want {
			t.Errorf("%+v in %v: %q, want %q", h, c.j.First, got, c.want)
		}
	}
	if o := Order(roster.Job{First: []string{"hub", "lead"}}); o != "hub, lead first, from any fleet; then whoever asked first, across every fleet" {
		t.Errorf("a job that names its own first: %q", o)
	}
	if o := Order(roster.Job{First: []string{}}); o != "whoever asked first, across every fleet" {
		t.Errorf("a job that names no first: %q", o)
	}
}

// A holder's process is its pid and the tree skein job made, the one a stop
// ends, or an older skein job's group; one not yet recorded says so and is
// never shown as 0. A holder is named project/agent, or
// by its pid for a person's own shell.
//
// What it costs when this fails: skein job lists group 0, which a person
// passes to kill, or names a run by nobody.
func TestAHoldersProcessNamesItsGroupOrSaysItIsNotRecorded(t *testing.T) {
	if (Holder{Project: "acme", Agent: "e2e"}).Who() != "acme/e2e" || (Holder{PID: 7}).Who() != "pid 7" {
		t.Error("who")
	}
	if got := (Holder{PID: 4101, Group: 4102}).Process(); got != "pid 4101, group 4102" {
		t.Errorf("%q", got)
	}
	if got := (Holder{PID: 4101, Tree: "4102.77"}).Process(); got != "pid 4101, tree 4102.77" {
		t.Errorf("%q", got)
	}
	if got := (Holder{PID: 4101}).Process(); got != "pid 4101, tree not recorded yet" {
		t.Errorf("%q", got)
	}
}

// slotPath is a slot file as the machine adapter lays it out, for
// stop_test.go's slot whose file is not a holder skein wrote, which
// go-files' lock holds.
func slotPath(dir string, n int) string { return filepath.Join(dir, "slot-"+strconv.Itoa(n)) }

// A quoted string and a heredoc's body are data. A heavy command's
// words inside one hold nothing for the slot, and the same words as a real
// command still do.
//
// What it costs when this fails: skein agent send "... go test -race ..." or an
// echo of a note waits behind another agent's heavy run, and runs nothing.
func TestAHeavyCommandsWordsInsideQuotesHoldNothing(t *testing.T) {
	jobs := map[string]roster.Job{"heavy-test": {Slots: 1, Commands: []string{"Bash(*go test*-race*)", "Bash(*task* full*)", "Bash(*go test*./...*)"}}}
	for _, c := range []struct{ cmd, want string }{
		{`skein agent send hub "run go test -race ./... then task full"`, ""},
		{`echo "go test -race ./..." > note.txt`, ""},
		{`printf 'task full\n' > note.txt`, ""},
		{`gh issue create --body "it ran go test -race ./..."`, ""},
		{"cat > note.txt <<'EOF'\ngo test -race ./...\nEOF", ""},
		{`go test -race ./...`, "heavy-test"},
		{`task full`, "heavy-test"},
		{`cd x && go test -race ./... | tail -5`, "heavy-test"},
		{`FOO=1 go test -run "A B" -race ./...`, "heavy-test"},
		{`sh -c 'go test -race ./...'`, "heavy-test"},
		{`eval "go test -race ./..."`, "heavy-test"},
		{`skein agent send hub "x" && go test -race ./...`, "heavy-test"},
	} {
		if got, _ := Match(jobs, c.cmd); got != c.want {
			t.Errorf("%q: %q, want %q", c.cmd, got, c.want)
		}
	}
}
