package jobs

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
)

// A command that takes its slot itself, as machine.toml's own names it, needs
// no wrapper from any job whose commands match it, however the line leads up
// to it, and is refused inside one; the job that names it need not be the one
// that matches. A command own does not name is held as before, the same one
// with no own among them: skein knows no tool's goals itself.
//
// What it costs when this fails: the push hook's own check is told to run
// under skein job, where it holds a slot while its members wait behind it
// for another, as B-681 found for make verify.
func TestACommandOwnNamesNeedsNoWrapperAndMayHaveNone(t *testing.T) {
	t.Parallel()
	jobs := func(own ...string) map[string]roster.Job {
		return map[string]roster.Job{
			"check":      {Slots: 2, Commands: []string{"Bash(npm run *)"}},
			"heavy-test": {Slots: 1, Commands: []string{"Bash(npm run verify*)"}, Own: own},
		}
	}
	named := jobs("Bash(npm run verify *)", "Bash(npm run push-gate)")
	for _, cmd := range []string{
		"npm run verify",
		"npm run verify -- --all",
		"npm run push-gate",
		"cd /srv/acme && GATES=all npm run verify > out.log 2>&1; echo exit=$?",
	} {
		if name, part, ok := Matched(named, cmd); ok {
			t.Errorf("%q takes its own slot and matched the %s job at %q", cmd, name, part)
		}
		if _, _, ok := Matched(jobs(), cmd); !ok {
			t.Errorf("with no own %q was not held, so this checked nothing", cmd)
		}
	}
	for _, cmd := range []string{"npm run verify-links", "npm run push-gate -- --dry", "npm run race"} {
		if _, _, ok := Matched(named, cmd); !ok {
			t.Errorf("%q is not in own and was not held", cmd)
		}
	}
	for cmd, want := range map[string]string{
		"skein job check -- npm run verify":                                           "npm run verify",
		"/opt/skein job heavy-test -- sh -c 'cd /srv/acme && npm run verify > a.log'": "npm run verify",
		"skein job check -- npm run race":                                             "",
		"npm run verify":                                                              "",
	} {
		if part := wrapsOwn(named, cmd); part != want {
			t.Errorf("%q wraps %q, want %q", cmd, part, want)
		}
	}
	if part := wrapsOwn(jobs(), "skein job check -- npm run verify"); part != "" {
		t.Errorf("with no own, %q was refused its wrapper", part)
	}
}

// The line the hook hands back runs as it is: skein job goes in front of
// each part that needs a slot, in the agent's own line, so a cd, a
// VAR=value, a redirect and a word with = or quotes stay where they were,
// and no shell's -c carries it. Fed back to the hook, that line passes.
//
// What it costs when this fails: Claude Code asks a person about sh -c even
// in bypass mode, so an unattended agent that follows the hook's answer
// waits on nobody; a lander's slot wrapper around a push tier was told
// sh -c for its -modfile= word.
func TestTheHooksAnswerRunsWithoutAShell(t *testing.T) {
	t.Parallel()
	jobs := map[string]roster.Job{
		"heavy-test": {Slots: 1, Commands: []string{"Bash(node *)", "Bash(npm run gate*)"}},
		"build":      {Slots: 2, Commands: []string{"Bash(go build *)"}},
	}
	for _, c := range []struct{ cmd, want string }{
		{"node /srv/acme/bin/slot.mjs --first go tool -modfile=tools/task.mod task pre-push",
			"skein job heavy-test -- node /srv/acme/bin/slot.mjs --first go tool -modfile=tools/task.mod task pre-push"},
		{"cd x; AWS_PROFILE=acme npm run gate > out.log 2>&1", "cd x; AWS_PROFILE=acme skein job heavy-test -- npm run gate > out.log 2>&1"},
		{"npm run gate -- --grep 'a b' --tag=%x", "skein job heavy-test -- npm run gate -- --grep 'a b' --tag=%x"},
		{"npm run gate && npm run gates:card", "skein job heavy-test -- npm run gate && skein job heavy-test -- npm run gates:card"},
		{"go build ./x && npm run gate", "skein job build -- go build ./x && skein job heavy-test -- npm run gate"},
	} {
		in := ToolUse{ToolName: "Bash"}
		in.ToolInput.Command = c.cmd
		why, ok := reasonOf(Decide(jobs, in, "skein", nil))
		if !ok || !strings.Contains(why, "Run it as: "+c.want) {
			t.Errorf("%q was told %q, want %q", c.cmd, why, c.want)
		}
		in.ToolInput.Command = c.want
		if again, denied := Decide(jobs, in, "skein", nil); denied {
			t.Errorf("the answer %q is denied in turn: %s", c.want, again)
		}
	}
	// A part the line does not hold as written, or holds twice, is said in
	// words, never as sh -c.
	for _, cmd := range []string{"\"npm\" run gate", "echo npm run gate; npm run gate", "npm run gate 'x"} {
		in := ToolUse{ToolName: "Bash"}
		in.ToolInput.Command = cmd
		why, ok := reasonOf(Decide(jobs, in, "skein", nil))
		if !ok || strings.Contains(why, "sh -c") || !strings.Contains(why, "a command of its own") {
			t.Errorf("%q was told %q", cmd, why)
		}
	}
}

// reasonOf is the reason of the hook's deny, and whether it denied.
func reasonOf(out []byte, ok bool) (string, bool) {
	var raw map[string]map[string]string
	if !ok || json.Unmarshal(out, &raw) != nil {
		return "", false
	}
	return raw["hookSpecificOutput"]["permissionDecisionReason"], true
}

// A refused command of several lines, a heredoc written before a bare go
// test, names the one part a job needs and shows that part under its own
// skein job; every other line is the caller's to send again as written.
// With the part written in its form, the same command passes. A part the
// command holds twice, here in the heredoc's body too, is said in words,
// and its form is shown there as well.
//
// What it costs when this fails: the hook refuses the whole command with
// "go test … under skein job tests, as a command of its own", the heredoc
// written earlier in it is lost, and the caller rewrites the lot by hand.
func TestARefusedCompoundCommandNamesThePartToWrapAndItsForm(t *testing.T) {
	t.Parallel()
	jobs := map[string]roster.Job{"tests": {Slots: 2, Commands: []string{"Bash(go test *)"}}}
	const (
		heredoc = "cat > internal/a/a_test.go <<'EOF'\npackage a\n\nfunc TestA(t *testing.T) {}\nEOF\n"
		part    = "go test -run TestA ./internal/a/"
		wrapped = "skein job tests -- " + part
	)
	for _, tail := range []string{"", " 2>&1 | tail -5"} {
		cmd := heredoc + part + tail
		in := ToolUse{ToolName: "Bash"}
		in.ToolInput.Command = cmd
		why, ok := reasonOf(Decide(jobs, in, "skein", nil))
		if !ok || !strings.HasPrefix(why, "skein: "+part+" needs ") || !strings.Contains(why, "changed, to: "+wrapped+". Every other line stays as written") {
			t.Errorf("%q was told %q", cmd, why)
		}
		if strings.Contains(why, "package a") || strings.Contains(why, "a command of its own") {
			t.Errorf("%q was told more than its part: %q", cmd, why)
		}
		in.ToolInput.Command = heredoc + wrapped + tail
		if again, denied := Decide(jobs, in, "skein", nil); denied {
			t.Errorf("%q, its part changed as told, is denied in turn: %s", in.ToolInput.Command, again)
		}
	}
	twice := "cat > notes.sh <<EOF\n" + part + "\nEOF\n" + part
	in := ToolUse{ToolName: "Bash"}
	in.ToolInput.Command = twice
	if why, ok := reasonOf(Decide(jobs, in, "skein", nil)); !ok || !strings.Contains(why, "Run it as: "+wrapped+", as a command of its own") {
		t.Errorf("%q was told %q", twice, why)
	}
}

// A job whose commands name git push holds an agent's push however the
// line is spelled, a VAR=value or a cd before it, so the push, and the
// pre-push gate it starts, run through skein job with the job's cores
// (SKEIN_CORES and the job's env table, which the hook's gate inherits);
// a push already wrapped in skein job, or a fetch, needs nothing more.
//
// What it costs when this fails: two agents push at once, each push hook
// runs its gate at every core, and the machine's load passes 80 with no
// slot held, as on 10 Dec.
func TestAPushIsHeldByAJobThatNamesIt(t *testing.T) {
	t.Parallel()
	jobs := map[string]roster.Job{"push": {Slots: 1, Cores: 4, Commands: []string{"Bash(git push)", "Bash(git push *)"}}}
	for _, cmd := range []string{
		"git push origin skein/x",
		"GOMAXPROCS=4 git push -u origin HEAD:refs/heads/skein/x",
		"cd /srv/acme && git push",
		"git add -A && git commit -m x && git push origin x",
	} {
		if name, part, ok := Matched(jobs, cmd); !ok || name != "push" || !strings.HasPrefix(part, "git push") {
			t.Errorf("%q: matched %q at %q (%v), want the push job at its git push", cmd, name, part, ok)
		}
	}
	for _, cmd := range []string{"skein job push -- git push origin x", "git fetch origin", "git pushd", `echo "git push"`} {
		if name, part, ok := Matched(jobs, cmd); ok {
			t.Errorf("%q needs no slot, and matched the %s job at %q", cmd, name, part)
		}
	}
}

// A job's command is read as the shell would read it: a script of sh -c that
// can't be read is said so, and a word that only looks like shell text is a
// word.
//
// What it costs when this fails: skein job runs a script it could not read, or
// refuses an ordinary command for a quote in a word.
func TestAJobsCommandIsUnreadOnlyWhereItsScriptIs(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		argv   []string
		unread bool
	}{
		{[]string{"sh", "-c", "echo 'a"}, true},
		{[]string{"bash", "-c", "alias a=ls"}, true},
		{[]string{"env", "A=1", "bash", "-c", "echo $(# a\nls)", "name"}, true},
		{[]string{"sh", "-c", "echo 'a'"}, false},
		{[]string{"echo", "it's", "$(ls", "!(a)"}, false},
		{[]string{"go", "test", "-run", "^TestA$", "./..."}, false},
		{[]string{"sh", "script.sh"}, false},
	} {
		if err := Unread(c.argv); (err != nil) != c.unread {
			t.Errorf("%q: %v, want unread %v", c.argv, err, c.unread)
		}
	}
}
