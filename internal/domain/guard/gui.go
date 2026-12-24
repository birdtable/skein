package guard

// The GUI guard's decision: a call that drives the machine's screen
// is held while the screen is locked or a person used the keyboard or pointer
// in the last Idle, and a shell line that sends keystrokes or clicks without
// activating an app is held whatever the screen says, so no line types into
// whatever a person has in front. It reads nothing: the hook reads
// machine.toml's [guards.gui] and the screen and hands them in. It fails open
// (R9): a reading it does not have does not hold the call, and the decision
// says what was unread, never that the screen was free.

import (
	"fmt"
	"path"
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
	// names sends keystrokes or clicks.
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

// activates is a line that brings an app to the front itself, as AppleScript
// says it. A path ending in activate, a Python environment's, is not one.
var activates = regexp.MustCompile(`(^|[^-./\\\w])activate\b`)

// Drives is whether r holds tool, with a shell tool's command: an MCP tool
// its Tools name, or a shell line that runs a program one of its Commands names; bare is such a
// line that activates no app. A Commands entry that does not compile matches
// nothing: machine.toml's check refuses one before the guard reads it.
func (r GUIRule) Drives(tool, command string) (drives, bare bool) {
	if tool != BashTool {
		for _, t := range r.Tools {
			if p, ok := strings.CutSuffix(t, "*"); (ok && strings.HasPrefix(tool, p)) || tool == t {
				return true, false
			}
		}
		return false, false
	}
	for _, c := range r.Commands {
		if re, err := regexp.Compile(c); err == nil && runs(re, command) {
			return true, !activates.MatchString(command)
		}
	}
	return false, false
}

// lookup is a command -v or -V standing as a command of its own: it names a
// program and runs none, and a shell reading takes command for a wrapper.
var lookup = regexp.MustCompile(`(^|[;&|!\n]|\bif\b)\s*command\s+-[vV]\b[^;&|\n]*`)

// variable is a program word that is one variable and nothing else.
var variable = regexp.MustCompile(`^\$\{?\w+\}?$`)

// runs is whether line runs a program re names: a match that begins in the
// name of a command's program, its words read as the gate reads them, so a
// word that only stands in the line, as in which or an install, is none. A
// program fed a heredoc, a here-string or xargs's input is matched against
// the whole line, which holds the text it reads, and so is a line whose
// program is a variable or a shell reading a pipe. A line that can't be read
// is matched whole.
func runs(re *regexp.Regexp, line string) bool {
	cmds, err := gate.Commands(lookup.ReplaceAllString(line, "${1} true"))
	if err != nil {
		return re.MatchString(line)
	}
	fed := strings.Contains(line, "<<")
	return slices.ContainsFunc(cmds, func(c []string) bool { return commandRuns(re, c, line, fed) })
}

// commandRuns is runs for one command c of line, and for the command c runs
// where its program is one that runs another.
func commandRuns(re *regexp.Regexp, c []string, line string, fed bool) bool {
	if len(c) == 0 {
		return false
	}
	program := path.Base(c[0])
	if variable.MatchString(c[0]) || (strings.Contains(line, "|") && readsPipe(program, c[1:])) {
		return re.MatchString(line)
	}
	rest := []string{strings.Join(c[1:], " ")}
	if fed {
		rest = append(rest, line)
	}
	for _, r := range rest {
		at := re.FindStringIndex(program + " " + strings.ReplaceAll(r, "\n", " "))
		if at != nil && at[0] < len(program) {
			return true
		}
	}
	for _, words := range carried(program, c[1:]) {
		script, err := shell.Quote(shell.POSIX, words)
		if err != nil {
			return re.MatchString(line)
		}
		inner, err := gate.Commands(script)
		if err != nil {
			return re.MatchString(line)
		}
		// xargs hands its command words from its input, which the line holds
		if slices.ContainsFunc(inner, func(in []string) bool { return commandRuns(re, in, line, fed || program == "xargs") }) {
			return true
		}
	}
	return false
}

// readsPipe is a shell given no script of its own, which runs what it reads.
func readsPipe(program string, args []string) bool {
	return slices.Contains(gate.Shells(), program) &&
		!slices.ContainsFunc(args, func(a string) bool { return !strings.HasPrefix(a, "-") || a == "-c" })
}

// carried is the commands program runs out of its arguments: what follows the
// options of xargs and caffeinate, and each of find's -exec and -ok.
func carried(program string, args []string) [][]string {
	switch program {
	case "xargs":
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
	if s.Idle != nil {
		if *s.Idle < in.Rule.Idle {
			holds = append(holds, fmt.Sprintf("a person used the keyboard or pointer within the last %s", in.Rule.Idle))
		} else {
			read = append(read, "idle "+s.Idle.Round(time.Second).String())
		}
	}
	advice := "Try again when the screen is free."
	if bare {
		advice = "Bring the app it is for to the front in the same line (osascript -e 'tell application \"NAME\" to activate')."
		if len(holds) > 0 {
			advice += " Then try again when the screen is free."
		}
		holds = append(holds, "the line sends keystrokes or clicks and activates no app, so they would go to whatever is in front")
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
