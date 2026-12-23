package hook

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A Bash or Monitor line that holds a carriage return is refused wherever it
// is, by the gate's entry and by the plain one, and so is one whose text was
// not read; the step and the refusal are recorded. A line without one goes
// through, one that only spells it out too.
//
// What it costs when this fails: an agent is refused a line it wrote as it
// was told to, or not told how its lines end.
func TestAShellLineHasToEndItsLinesWithLFAlone(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	input := func(tool, in string) string {
		return `{"session_id":"s1","hook_event_name":"PreToolUse","tool_name":"` + tool + `"` + in + `}`
	}
	type line struct {
		name, payload string
		held          bool
	}
	var lines []line
	for _, tool := range []string{ToolBash, guard.MonitorTool} {
		lines = append(lines,
			line{tool + ": inside a line", shell(tool, "echo a\rb"), true},
			line{tool + ": at a line's end", shell(tool, "git status\r\nls"), true},
			line{tool + ": at the last line's end", shell(tool, "ls\r\n"), true},
			line{tool + ": at a here-document's end word", shell(tool, "cat <<EOF\nhi\nEOF\r\nls\n"), true},
			line{tool + ": a command that is not text", input(tool, `,"tool_input":{"command":5}`), true},
			line{tool + ": an input that is not an object", input(tool, `,"tool_input":"ls"`), true},
			line{tool + ": an input with no command", input(tool, `,"tool_input":{"description":"d"}`), true},
			line{tool + ": no input", input(tool, ""), true},
			line{tool + ": one line", shell(tool, "ls"), false},
			line{tool + ": several lines", shell(tool, "git status\ncat <<EOF\nhi\nEOF\nls\n"), false},
			line{tool + ": spelled out", shell(tool, `printf 'a\r\n'`), false},
			line{tool + ": an empty line", shell(tool, ""), false},
		)
	}
	lines = append(lines, line{"Monitor: a socket, which runs no line", input(guard.MonitorTool, `,"tool_input":{"ws":{"url":"wss://example.com"}}`), false})
	for _, entry := range []string{GuardGate, ""} {
		for _, l := range lines {
			x := newFixture(t, "builder-2", "building")
			want, kinds := "", []string{"tool.before"}
			if l.held {
				want, kinds = "skein: end lines with LF alone", []string{"tool.before", "guard.decision"}
			}
			if code := x.run(EvPreToolUse, entry, l.payload); code != 0 || denied(t, x) != want {
				t.Errorf("entry %q, %s: exit %d, %q, want %q", entry, l.name, code, denied(t, x), want)
			}
			if !slices.Equal(x.kinds(), kinds) || (l.held && x.events[1].Str("guard") != "line-ends") {
				t.Errorf("entry %q, %s: recorded %v", entry, l.name, x.events)
			}
		}
	}
}

// The line ends are asked about before every guard that reads the line: each
// guard refuses its line in its own words, and the same line with a carriage
// return at each line's end is refused for that alone.
//
// What it costs when this fails: an agent is told of a rule, and not first
// how to write its line.
func TestTheLineEndsAreAskedBeforeEveryGuard(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	dir := filepath.Join(isolate.TempDir(t), "acme")
	if err := os.CopyFS(dir, os.DirFS("testdata/acme")); err != nil {
		t.Fatal(err)
	}
	kind := filepath.Join(dir, "kinds", "builder.toml")
	b, err := os.ReadFile(kind)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kind, append([]byte("deny = [\"Bash(npm publish:*)\", \"Bash(killall:*)\"]\n"), b...), 0o600); err != nil {
		t.Fatal(err)
	}
	denying := func(x *fixture) {
		x.d.Load = func(string) (*Project, error) {
			tr, err := rostertree.Load(rostertree.Paths{Roster: filepath.Join(dir, "skein.toml"), Machine: "testdata/machine.toml"})
			if err != nil {
				return nil, err
			}
			return &Project{Tree: tr}, nil
		}
	}
	for _, c := range []struct {
		guard, phase, line, own string
		set                     func(*fixture)
	}{
		{"the push gate", "paused", "git push origin main", "the phase is paused", nil},
		{"the gate's other rules", "paused", "make deploy prod", "the phase is paused", nil},
		{"a roster that can't be read", "building", "git push origin main", "the roster could not be read", func(x *fixture) { x.loadErr = errAny }},
		{"a push of a roster that does not load", "building", "git push origin bad:main", "skein.toml:174", func(x *fixture) {
			x.d.Default = func(context.Context, string) (string, error) { return "main", nil }
			x.d.PushedRoster = func(context.Context, string, string, string, bool) (bool, error) {
				return true, errors.New("skein.toml:174: summary is 221 characters")
			}
		}},
		{"the roster's deny rules", "building", "npm publish", "Bash(npm publish:*)", denying},
		{"the kill guard", "building", "killall node", "Bash(killall:*)", denying},
		{"the heavy-job slot", "building", "go test ./...", "skein job tests", func(x *fixture) {
			x.d.Jobs = func(string) ([]byte, bool) {
				return []byte(`{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"run it as: skein job tests -- go test"}}`), true
			}
		}},
	} {
		said := func(line string) string {
			x := newFixture(t, "builder-2", c.phase)
			if c.set != nil {
				c.set(x)
			}
			if code := x.run(EvPreToolUse, GuardGate, bash(line)); code != 0 {
				t.Errorf("%s: exit %d", c.guard, code)
			}
			return denied(t, x)
		}
		line := "git status\n" + c.line + "\n"
		if got := said(line); !strings.Contains(got, c.own) {
			t.Errorf("%s: %q, want its own words, %q", c.guard, got, c.own)
		}
		if got := said(strings.ReplaceAll(line, "\n", "\r\n")); got != lineEnds {
			t.Errorf("%s was asked first: %q, want %q", c.guard, got, lineEnds)
		}
	}
}

// A line that holds $' and a control escape for a tab, a line feed, a carriage
// return or a NUL is refused, wherever the two are, and so is one before a
// character outside ASCII. A line with one of the two marks alone, or with
// \c before any other character, goes through.
//
// What it costs when this fails: an agent is refused a path or a psql command
// it has every reason to run, or not told to leave the escape out.
func TestAShellLineSpellsNoLineEndAsAControlEscape(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	const refused = "skein: write the text without a control escape"
	for _, tool := range []string{ToolBash, guard.MonitorTool} {
		for _, c := range []struct{ line, want string }{
			{`echo $'a\cib'`, refused},
			{`echo $'a\cIb'`, refused},
			{`echo $'a\c)b'`, refused},
			{`echo $'a\c` + "\tb'", refused},
			{`echo $'a\cjb'`, refused},
			{`echo $'a\cJb'`, refused},
			{`echo $'a\c*b'`, refused},
			{`echo $'a\c` + "\nb'", refused},
			{`echo $'a\cmb'`, refused},
			{`echo $'a\cMb'`, refused},
			{`echo $'a\c-b'`, refused},
			{`echo $'a\c@b'`, refused},
			{`echo $'a\c b'`, refused},
			{"echo $'a" + `\c` + "`b'", refused},
			{`echo $'a\céb'`, refused},
			{`echo $'a\c中b'`, refused},
			{"echo a\n" + `echo $'b' '\cM'`, refused},
			{"echo $\\\n" + `'a\cMb'`, refused},
			{`echo $'a\cAb\cM'`, refused},
			{`echo $'a\cMb'` + "\r\n", lineEnds},
			{`echo $'a\tb\r\n'`, ""},
			{`echo $'a\cAb'`, ""},
			{`echo $'a' 'C:\work\core'`, ""},
			{`echo $'a' # \c`, ""},
			{`echo 'a\cMb'`, ""},
			{`echo $'a' cM`, ""},
			{`psql -c '\copy t from stdin'`, ""},
		} {
			x := newFixture(t, "builder-2", "building")
			if code := x.run(EvPreToolUse, GuardGate, shell(tool, c.line)); code != 0 || denied(t, x) != c.want {
				t.Errorf("%s: %q: exit %d, %q, want %q", tool, c.line, code, denied(t, x), c.want)
			}
			if c.want != "" && (len(x.events) != 2 || x.events[1].Str("guard") != "line-ends" || x.events[1].Str("reason") != c.want) {
				t.Errorf("%s: %q: recorded %v", tool, c.line, x.events)
			}
		}
	}
}

// Nothing else is asked about its line ends: a session skein did not start,
// a tool whose input is no shell line, and PowerShell's, which the gate
// refuses by name.
//
// What it costs when this fails: a message or a file with Windows' line ends
// is refused, or a person's own session is.
func TestOnlyASkeinSessionsShellLinesAreHeldToLF(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "builder-2", "building")
	x.d.Env = Env{}
	for _, tool := range []string{ToolBash, guard.MonitorTool} {
		if code := x.run(EvPreToolUse, "", shell(tool, "ls\r\n")); code != 0 || denied(t, x) != "" || len(x.events) != 0 {
			t.Errorf("a session skein did not start: %s: exit %d, %q, recorded %v", tool, code, denied(t, x), x.kinds())
		}
	}
	y := newFixture(t, "builder-2", "building")
	for _, payload := range []string{
		`{"session_id":"s1","tool_name":"Write","tool_input":{"file_path":"a.txt","content":"a\r\n"}}`,
		`{"session_id":"s1","tool_name":"Read","tool_input":{}}`,
	} {
		if code := y.run(EvPreToolUse, "", payload); code != 0 || denied(t, y) != "" {
			t.Errorf("%s: exit %d, %q", payload, code, denied(t, y))
		}
	}
	z := newFixture(t, "builder-2", "building")
	if z.run(EvPreToolUse, GuardGate, shell(guard.PowerShellTool, "ls\r\n")); !strings.Contains(denied(t, z), "cannot read a PowerShell line") {
		t.Errorf("a PowerShell line: %q", denied(t, z))
	}
}

// A refusal that can't be written is exit 2, which the runtime reads as one.
//
// What it costs when this fails: a refusal is lost, and nobody is told.
func TestALineEndsRefusalThatCannotBeWrittenStillRefuses(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	for _, entry := range []string{GuardGate, ""} {
		x := newFixture(t, "builder-2", "building")
		x.d.Out = failWriter{}
		if code := x.run(EvPreToolUse, entry, bash("ls\r\n")); code != 2 || x.err.String() != lineEnds {
			t.Errorf("entry %q: exit %d, %q", entry, code, x.err.String())
		}
	}
}
