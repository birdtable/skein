package hook

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/guard"
)

// A Bash or Monitor line that can't be read is refused by the gate's entry
// and by the plain one, saying what can't be read and how to write it; the
// record names the refusal and holds nothing of the line. A line that can be
// read goes through.
//
// What it costs when this fails: an agent is refused and not told what to
// change.
func TestAShellLineThatCannotBeReadIsRefusedAndToldHowToWriteIt(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	const how = "Write it another way: close every quote and bracket; give each here-document a command and a line of its own, no quote after it, and its end word a line of its own; end lines with LF alone; "
	for _, tool := range []string{ToolBash, guard.MonitorTool} {
		for _, entry := range []string{GuardGate, ""} {
			for _, c := range []struct{ line, why string }{
				{"echo 'hello", "without closing quote"},
				{"echo $(ls", "without matching"},
				{"if true; then ls", "must end with"},
				{"ls )", "encountered"},
				{"cat <<EOF\nhello", "unclosed here-document"},
				{"cat <<EOF\nhello EOF\n", "unclosed here-document"},
				{"timeout --hello 5 ls", "timeout has no known option --hello"},
				{"bash -c 'echo \"hello'", "without closing quote"},
				{"skein job tests -- bash -c 'echo \"hello'", "without closing quote"},
				{"echo " + strings.Repeat("hello ", 50<<10), "longer than"},
				{"echo 'hello'", ""},
				{"cat <<EOF\nhello\nEOF\n", ""},
				{"cat <<'EOF'\nit's\nEOF\n", ""},
				{"# it's", ""},
				{"", ""},
			} {
				name := fmt.Sprintf("%s, entry %q, %.40q", tool, entry, c.line)
				x := newFixture(t, "builder-2", "building")
				code, got := x.run(EvPreToolUse, entry, shell(tool, c.line)), denied(t, x)
				if c.why == "" {
					if code != 0 || got != "" || !slices.Equal(x.kinds(), []string{"tool.before"}) {
						t.Errorf("%s: exit %d, %q, recorded %v", name, code, got, x.kinds())
					}
					continue
				}
				if code != 0 || !strings.Contains(got, c.why) || !strings.Contains(got, how) {
					t.Errorf("%s: exit %d, %q, want %q and how to write it", name, code, got, c.why)
				}
				if len(x.events) != 2 || x.events[1].Str("guard") != "unread-line" || x.events[1].Str("reason") != unreadLine || strings.Contains(fmt.Sprint(x.events[1].Data), "hello") {
					t.Errorf("%s: recorded %v", name, x.events)
				}
			}
		}
	}
}

// A line that can't be read gets the same refusal whatever it runs, and no
// roster, phase or job list is read for it.
//
// What it costs when this fails: an agent is told of a rule, and not how to
// write its line.
func TestAnUnreadLineIsRefusedBeforeEveryGuard(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	for _, cmd := range []string{"git push origin main", "make deploy prod", "npm publish", "killall node", "cliclick c:1,1", "go test ./...", "ls"} {
		for _, unread := range []string{"echo 'a", "echo $(# a\ndate)", "bash --nosuch -c 'ls'", "alias a=ls", "compgen -W a", "!(ls)", "echo ${a@P}"} {
			for _, phase := range []string{"paused", "building"} {
				x := newFixture(t, "builder-2", phase)
				asked := 0
				load := x.d.Load
				x.d.Load = func(p string) (*Project, error) { asked++; return load(p) }
				x.d.Jobs = func(string) ([]byte, bool) { asked++; return nil, false }
				x.run(EvPreToolUse, GuardGate, bash(cmd+"\n"+unread))
				if got := denied(t, x); !strings.HasPrefix(got, "skein: this command can't be read, so nothing ran: ") || asked != 0 || x.phase.Calls != 0 {
					t.Errorf("%s, %s, %s: %q, %d guards asked, the phase %d times", phase, cmd, unread, got, asked, x.phase.Calls)
				}
			}
		}
	}
}

// Where the reader's reason says what to write instead, the refusal says it
// to the end; a reason that quotes a long piece of the line is still cut.
//
// What it costs when this fails: an agent reads half a sentence of advice and
// tries the same line again.
func TestTheWayToWriteAnUnreadLineIsSaidWhole(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	for _, c := range []struct{ line, how string }{
		{"git commit -m \"$(cat <<'EOF'\nmend #12 (one\ntwo)\nEOF\n)\"", "write the text to a file and pass the file, as git commit -F does. "},
		{"test -v 'm[$k]'", "set it in a variable in a line before, a key too: then m[\"$k\"], and write a comparison with blanks, as in i < (n+1). "},
		{"declare -a 'x=($y)'", "set it in a variable in a line before, or write the array without the quotes. "},
		{"echo $(# a\ndate)", "put a blank or a line end after the $(. "},
		{"{a,b}{c,d} e", "write the program out. "},
		{"compgen -W a", "write the command out, a function for an alias, and -- before a word from a variable. "},
		{"echo ${a@P}", "set or print the value without @P. "},
		{"!(ls)", "put a blank behind the ! to negate a subshell. "},
		{"bash --nosuch -c 'ls'", "a name after -o as a word of its own, as bash -e -o pipefail -c 'the script'"},
		{"zsh -oerrexit -c 'ls'", "a name after -o as a word of its own, as bash -e -o pipefail -c 'the script'"},
	} {
		x := newFixture(t, "builder-2", "building")
		x.run(EvPreToolUse, "", bash(c.line))
		if got := denied(t, x); !strings.Contains(got, c.how) {
			t.Errorf("%q: %q does not say %q", c.line, got, c.how)
		}
	}
	x := newFixture(t, "builder-2", "building")
	x.run(EvPreToolUse, "", bash("cat <<"+strings.Repeat("E", 5000)+"\na"))
	if got := denied(t, x); got == "" || len(got) > 2000 {
		t.Errorf("a refusal of %d bytes", len(got))
	}
}

// Only a skein session's shell lines have to be read: a session skein did not
// start and another tool's input are answered as they were, and a refusal
// that can't be written is exit 2.
//
// What it costs when this fails: a person's own session is refused a line, or
// a refusal is lost and nobody is told.
func TestOnlyASkeinSessionsShellLinesHaveToBeRead(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "builder-2", "building")
	x.d.Env = Env{}
	if code := x.run(EvPreToolUse, "", bash("echo 'a")); code != 0 || denied(t, x) != "" || len(x.events) != 0 {
		t.Errorf("a session skein did not start: exit %d, %q, recorded %v", code, denied(t, x), x.kinds())
	}
	y := newFixture(t, "builder-2", "building")
	if code := y.run(EvPreToolUse, "", `{"session_id":"s1","tool_name":"Write","tool_input":{"file_path":"a.txt","content":"it's"}}`); code != 0 || denied(t, y) != "" {
		t.Errorf("another tool: exit %d, %q", code, denied(t, y))
	}
	z := newFixture(t, "builder-2", "building")
	z.d.Out = failWriter{}
	if code := z.run(EvPreToolUse, GuardGate, bash("echo 'a")); code != 2 || !strings.Contains(z.err.String(), "can't be read") {
		t.Errorf("a refusal that can't be written: exit %d, %q", code, z.err.String())
	}
}

// A here-document inside a substitution that can't be read is answered with
// the way that does work for a message, whole, however long what can't be
// read is; no other refusal says it, and the advised lines are read.
//
// What it costs when this fails: an agent writes its commit message the same
// way again, or is refused the way it was told to use.
func TestAHereDocumentInASubstitutionIsToldHowToSendAMessage(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	const advice = "For a commit message, run git commit -F - <<'EOF', then the text, then EOF on a line of its own; for a pull request's body, the same with gh pr create --body-file -"
	for _, c := range []struct {
		line    string
		advised bool
	}{
		{"git commit -m \"$(cat <<'EOF'\nit's\nEOF)\"", true},
		{"git commit -m \"$(cat <<'EOF'\nit's\n EOF\n)\"", true},
		{"git commit -m \"$(cat <<EOF\nit's `x\nEOF\n)\"", true},
		{"git commit -m \"`cat <<'EOF'\nit's\nEOF\n`\"", true},
		{"gh pr create --body \"$(cat <<'" + strings.Repeat("E", 2*HeadLen) + "'\ntext\n)\"", true},
		{"cat <<EOF\nhello", false},
		{"echo $((1<<2)) 'a", false},
		{"cat <<<$(ls) 'a", false},
		{"echo $(ls) 'a\ncat <<EOF\n", false},
	} {
		x := newFixture(t, "builder-2", "building")
		x.run(EvPreToolUse, GuardGate, bash(c.line))
		got := denied(t, x)
		if got == "" || strings.HasSuffix(got, advice) != c.advised || strings.Contains(got, "git commit -F -") != c.advised {
			t.Errorf("%.60q: %q, advised %v", c.line, got, c.advised)
		}
	}
	for _, line := range []string{
		"git commit -F - <<'EOF'\nit's a ) and a ` and a $(\nEOF\n",
		"gh pr create --body-file - <<'EOF'\nit's a ) and a ` and a $(\nEOF\n",
	} {
		x := newFixture(t, "builder-2", "building")
		x.run(EvPreToolUse, "", bash(line))
		if got := denied(t, x); strings.Contains(got, "can't be read") {
			t.Errorf("the advised line %q: %q", line, got)
		}
	}
}
