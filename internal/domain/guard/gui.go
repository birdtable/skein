package guard

// The GUI guard's decision: a call that drives the machine's screen
// is held while the screen is locked or a person used the keyboard or pointer
// in the last Idle, and a shell line that sends keystrokes or clicks without
// first activating the app they are for is held whatever the screen says, so
// no line types into whatever a person has in front. It reads nothing: the hook reads
// machine.toml's [guards.gui] and the screen and hands them in. It fails open
// (R9): a reading it does not have does not hold the call, and the decision
// says what was unread, never that the screen was free.

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/go-shell/shell"

	"github.com/birdtable/skein/internal/domain/gate"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// GUITools are the runtime tools the GUI guard sees: a shell line, and every
// MCP tool, which [guards.gui] tools narrow to the ones that drive a screen.
const GUITools = BashTool + "|mcp__.*"

// MeasureWords open the reason of a call measure mode let through that it
// would have held, so its count per agent reads from the spool.
const MeasureWords = "measure only, would hold: "

// A GUIRule is [guards.gui] as the guard reads it.
type GUIRule struct {
	// On is a machine whose machine.toml has [guards.gui].
	On bool
	// Measure lets every call through, and records the ones it would hold.
	Measure bool
	// Tools are the MCP tools that drive a screen: a name, or a prefix
	// ending in *.
	Tools []string
	// Commands are regular expressions: a shell line that runs a program one
	// names, a program fed its script by the line among them, sends keystrokes or clicks.
	Commands []string
	// Idle is how long a person must have left the keyboard and pointer.
	Idle time.Duration
}

// A GUIInput is what the GUI guard decides on.
type GUIInput struct {
	// Payload is why the hook's payload could not be read, nil when it was.
	Payload error
	// Tool and Command are the call: its tool, and a shell tool's line.
	Tool, Command string
	// Rule is machine.toml's rule, and RuleErr why it could not be read.
	Rule    GUIRule
	RuleErr error
	Screen  spec.Screen
}

// toldApp is an app a script tells; activates is a script that brings one to
// the front, or a program's windowactivate. The word alone, a Python
// environment's or a message's, is none.
var (
	toldApp   = regexp.MustCompile(`tell app(?:lication)? "([^"]+)"`)
	activates = regexp.MustCompile(`tell app(?:lication)? "[^"]+".*?\bactivate\b|\bactivate app(?:lication)?\b|\.activate\(|\bwindowactivate\b`)
)

// Drives is whether r holds tool, with a shell tool's command: an MCP tool
// its Tools name, or a shell line that runs a program one of its Commands
// names; bare is such a line that does not bring the app its first keystroke
// or click is for to the front before it. A Commands entry that does not
// compile matches nothing: machine.toml's check refuses one before the guard
// reads it.
func (r GUIRule) Drives(tool, command string) (drives, bare bool) {
	if tool != BashTool {
		return slices.ContainsFunc(r.Tools, func(t string) bool {
			p, ok := strings.CutSuffix(t, "*")
			return tool == t || ok && strings.HasPrefix(tool, p)
		}), false
	}
	var res []*regexp.Regexp
	for _, c := range r.Commands {
		if re, err := regexp.Compile(c); err == nil {
			res = append(res, re)
		}
	}
	line := strings.ReplaceAll(command, "\n", " ")
	first := firstEnd(res, line, len(line))
	cmds, err := commandsOf(lookup.ReplaceAllString(command, "${1} true"), false)
	if err != nil { // no shell reads it, so its text is all there is
		return first >= 0, first >= 0 && !fronts(line[:first])
	}
	return drivenBy(res, cmds, line, first)
}

// drivenBy is Drives for the commands cmds of line, whose first match of res
// ends at first, -1 for none.
func drivenBy(res []*regexp.Regexp, cmds []guiCommand, line string, first int) (drives, bare bool) {
	told := "" // what the line told the screen's apps so far
	for _, c := range cmds {
		if first >= 0 && c.variable() {
			return true, !fronts(told)
		}
		if first >= 0 && c.readsPipe(line) {
			return true, !fronts(told + line[:first])
		}
		own, reads := c.program+" "+strings.ReplaceAll(strings.Join(c.args, " "), "\n", " ")+" ", c.handed || fed(c.args, line)
		text := own
		if reads {
			text += line
		}
		if end := firstEnd(res, text, len(c.program)); end >= 0 {
			return true, !fronts(told + text[:end])
		}
		if tellsNothing(c.program) {
			continue
		}
		told += own
		if reads && first >= 0 { // no further than the first key or click: what follows it comes too late
			told += line[:first] + " "
		}
	}
	return false, false
}

// xargs is the one program that hands the command it runs words of its input.
const xargs = "xargs"

// tellsNothing is whether program's words bring no app to the front: it
// prints them, or they are another command, which commandsOf gives after it.
func tellsNothing(program string) bool {
	switch program {
	case "echo", "printf", "cat", "skein", xargs, "find", "caffeinate":
		return true
	}
	return false
}

// A guiCommand is one command a line runs: its program, by name, and its
// arguments. handed is one xargs runs, whose further words come from the line.
type guiCommand struct {
	program string
	args    []string
	handed  bool
}

// commandsOf is the commands line runs as the gate judges them, each that
// runs another out of its arguments followed by that one.
func commandsOf(line string, handed bool) ([]guiCommand, error) {
	cmds, err := gate.Judged(line)
	if err != nil {
		return nil, err
	}
	var out []guiCommand
	for _, c := range cmds {
		if len(c) == 0 {
			continue
		}
		g := guiCommand{program: gate.Program(c[0]), args: c[1:], handed: handed}
		out = append(out, g)
		for _, words := range carried(g.program, g.args) {
			script, err := shell.Quote(shell.POSIX, words)
			if err != nil {
				return nil, err
			}
			inner, err := commandsOf(script, handed || g.program == xargs)
			if err != nil {
				return nil, err
			}
			out = append(out, inner...)
		}
	}
	return out, nil
}

// variableWord is a program word that is one variable and nothing else.
var variableWord = regexp.MustCompile(`^\$\{?\w+\}?$`)

// variable is whether c's program is a variable, so that any the line names
// may be the one it runs.
func (c guiCommand) variable() bool { return variableWord.MatchString(c.program) }

// readsPipe is whether c is a shell given no script of its own in a line with
// a pipe, which runs what it reads.
func (c guiCommand) readsPipe(line string) bool {
	name, args := gate.Shell(append([]string{c.program}, c.args...))
	return name != "" && strings.Contains(line, "|") &&
		!slices.ContainsFunc(args, func(a string) bool { return !strings.HasPrefix(a, "-") || a == "-c" })
}

// carried is the commands program runs out of its arguments: what follows the
// options of xargs and caffeinate, and each of find's -exec and -ok.
func carried(program string, args []string) [][]string {
	switch program {
	case xargs:
		return afterOptions(args, "adEIJLnPRSs", "--arg-file", "--delimiter", "--max-args", "--max-procs", "--max-chars", "--process-slot-var")
	case "caffeinate":
		return afterOptions(args, "tw")
	case "find":
		var out [][]string
		for i := 0; i < len(args); i++ {
			if !slices.Contains([]string{"-exec", "-execdir", "-ok", "-okdir"}, args[i]) {
				continue
			}
			end := i + 1
			for end < len(args) && args[end] != ";" && args[end] != "+" {
				end++
			}
			if end > i+1 {
				out = append(out, args[i+1:end])
			}
			i = end
		}
		return out
	}
	return nil
}

// afterOptions is the command after a program's options, where a letter of
// valued, or a long option of long, takes the next word as its value.
func afterOptions(args []string, valued string, long ...string) [][]string {
	i := 0
	for ; i < len(args) && strings.HasPrefix(args[i], "-"); i++ {
		a := args[i]
		if a == "--" {
			i++
			break
		}
		if strings.HasPrefix(a, "--") {
			if slices.Contains(long, a) {
				i++
			}
			continue
		}
		// the first letter that takes a value has the rest of the word as it
		if at := strings.IndexAny(a[1:], valued); at >= 0 && at == len(a)-2 {
			i++
		}
	}
	if i >= len(args) {
		return nil
	}
	return [][]string{args[i:]}
}

// lookup is a command -v or -V standing as a command of its own: it names a
// program and runs none, and a shell reading takes command for a wrapper.
var lookup = regexp.MustCompile(`(^|[;&|!\n]|\bif\b)\s*command\s+-[vV]\b[^;&|\n]*`)

// fed is whether a program given args may read what it runs from the text of
// line, by a pipe, a heredoc or a here-string: it is given no script of its
// own, by -e or as a file.
func fed(args []string, line string) bool {
	if !strings.Contains(line, "<<") && !strings.Contains(line, "|") {
		return false
	}
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-":
			return true
		case strings.HasPrefix(a, "-e"), !strings.HasPrefix(a, "-"):
			return false
		case a == "-l", a == "-s": // AppleScript's language and output form, each a word of its own
			i++
		}
	}
	return true
}

// maxEnds is how many matches of one pattern firstEnd looks back through.
const maxEnds = 200

// firstEnd is where the first match of any of res in s ends, -1 for none: a
// greedy pattern's own match runs to the last keystroke. A match counts only
// where it begins before within, in the program's name, so a word that only
// stands in the line, as in which or an install, is none.
func firstEnd(res []*regexp.Regexp, s string, within int) int {
	end := -1
	for _, re := range res {
		at := len(s)
		for range maxEnds {
			m := re.FindStringIndex(s[:at])
			if m == nil || m[0] >= within || m[1] == 0 {
				break
			}
			if end < 0 || m[1] < end {
				end = m[1]
			}
			at = m[1] - 1
		}
	}
	return end
}

// fronts is whether text, up to and with its first keystroke or click, brings
// the app it tells to the front: any app, where it tells none or System
// Events, which types into the one in front.
func fronts(text string) bool {
	app := lastTold(text)
	return slices.ContainsFunc(activates.FindAllStringIndex(text, -1), func(m []int) bool {
		return app == "" || app == "System Events" || lastTold(text[:m[1]]) == app
	})
}

// lastTold is the last app text tells, "" for none.
func lastTold(text string) string {
	all := toldApp.FindAllStringSubmatch(text, -1)
	if len(all) == 0 {
		return ""
	}
	return all[len(all)-1][1]
}

// GUI is the GUI guard's decision on in: a call it does not hold passes
// unrecorded; one it holds is denied with every reason it is held, or, in
// measure mode, let through with them; one it would let through passes,
// recorded with what it read and what it could not.
func GUI(in GUIInput) Decision {
	switch {
	case in.Payload != nil:
		return Decision{Held: true, Reason: "the hook's payload could not be read, so the call passed: " + in.Payload.Error()}
	case in.RuleErr != nil:
		return Decision{Held: true, Reason: "machine.toml could not be read, so the call passed: " + in.RuleErr.Error()}
	case !in.Rule.On:
		return Decision{}
	}
	drives, bare := in.Rule.Drives(in.Tool, in.Command)
	if !drives {
		return Decision{}
	}
	s := in.Screen
	var holds, read []string
	switch {
	case s.Locked == nil:
	case *s.Locked:
		holds = append(holds, "the screen is locked")
	default:
		read = append(read, "unlocked")
	}
	switch {
	case s.Input == nil:
	case *s.Input:
		holds = append(holds, fmt.Sprintf("a person used the keyboard or pointer within the last %s", in.Rule.Idle))
	default:
		read = append(read, fmt.Sprintf("no input in the last %s", in.Rule.Idle))
	}
	advice := "Try again when the screen is free."
	if bare {
		advice = "Bring that app to the front earlier in the same line (osascript -e 'tell application \"NAME\" to activate')."
		if len(holds) > 0 {
			advice += " Then try again when the screen is free."
		}
		holds = append(holds, "the line sends keystrokes or clicks and does not first activate the app they are for, so they would go to whatever is in front")
	}
	unread := ""
	if len(s.Unread) > 0 {
		unread = "; unread, so not held on: " + strings.Join(s.Unread, "; ")
	}
	switch {
	case len(holds) == 0:
		return Decision{Held: true, Reason: "the screen is free: " + strings.Join(read, ", ") + unread}
	case in.Rule.Measure:
		return Decision{Held: true, Reason: MeasureWords + strings.Join(holds, "; ") + unread}
	}
	return Decision{Deny: true, Held: true, Reason: "skein holds this call, which drives the screen: " + strings.Join(holds, "; ") + unread + ". " + advice}
}
