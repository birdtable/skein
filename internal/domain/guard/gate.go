package guard

// The push and deploy gate's decision: a Bash line
// that runs a gated command is held to the phase's repos, a push carrying
// only the gate's allow_paths goes through, and anything unread
// holds. It reads nothing: the hook matches the line (domain/gate),
// reads the roster, the phase, the push's remote and what the push carries,
// and hands them in as values.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/domain/gate"
)

// A GateInput is what the gate decides on, for a Bash line.
type GateInput struct {
	// Payload is why the hook's payload could not be read, nil when it was.
	Payload error
	// Tool is the tool the session is about to call; the gate holds the
	// shell tools, ShellTools.
	Tool string
	// Command is the shell line as the session wrote it.
	Command string
	// Roster is why the roster could not be read, nil when it was; Rule is
	// then the match against every push, the gate's default.
	Roster error
	// Rule is the gate pattern the line runs, "" for none, and Words the
	// command that runs it, as domain/gate parsed the line.
	Rule  string
	Words []string
	// Phase is the phase now, read only for a line the gate holds.
	Phase HookPhase
	// Remote is the repo the push's origin names, "" when unread, and
	// Agent's the roster's repo for the agent; the remote outranks it.
	Remote, Agent string
	// AllowPaths are the paths a push may carry in a phase that holds its
	// repo; Carries is what the push carries, read only when they decide,
	// and CarriesErr why it could not be read.
	AllowPaths []string
	Carries    []string
	CarriesErr error
}

// RepoAllowed is whether p lets a gated command reach repo: always with no
// [phase], never while the phase is unread.
func (p HookPhase) RepoAllowed(repo string) bool {
	return !p.Configured || (p.Err == nil && allows(p.Repos, repo))
}

// Repo is the repo a gated line reaches: the push's remote, else the
// roster's.
func (in GateInput) Repo() string {
	if in.Remote != "" {
		return in.Remote
	}
	return in.Agent
}

// DocsPush is whether what the push carries decides it: the gate names
// allow_paths and the line is a git push.
func (in GateInput) DocsPush() bool {
	return len(in.AllowPaths) > 0 && len(in.Words) >= 2 && in.Words[0] == "git" && in.Words[1] == "push"
}

// Gate is the gate's decision on in. It fails closed: an unread
// payload, roster, phase or push holds a line the gate holds.
func Gate(in GateInput) Decision {
	switch {
	case in.Payload != nil:
		return Decision{Deny: true, Reason: "skein gate: the hook's payload could not be read, so the command is held: " + in.Payload.Error()}
	case in.Tool == PowerShellTool:
		return Decision{Deny: true, Reason: "skein gate: skein cannot read a PowerShell line, so it is refused and nothing runs: run the command through Bash"}
	case !ReadsLine(in.Tool) || in.Rule == "":
		return Decision{}
	case in.Roster != nil:
		return Decision{Deny: true, Held: true, Reason: "skein gate: the roster could not be read, so the gate holds every push until it can: " + in.Roster.Error()}
	}
	shown := in.Tool + "(" + in.Rule + ")"
	p := in.Phase
	if !p.Configured {
		return Decision{Held: true, Reason: "no [phase]: always building"}
	}
	if p.Err != nil {
		return Decision{Deny: true, Held: true, Reason: fmt.Sprintf("skein gate: the phase could not be read, so %s is held until it can: %v", shown, p.Err)}
	}
	repo := in.Repo()
	if p.RepoAllowed(repo) {
		return Decision{Held: true, Reason: fmt.Sprintf("phase %s lets %s reach %s", p.Name, shown, repo)}
	}
	if docs, why := docsOnly(in); docs {
		return Decision{Held: true, Reason: fmt.Sprintf("phase %s holds %s, and this push carries only %s", p.Name, repo, strings.Join(in.AllowPaths, ", "))}
	} else if why != "" {
		return Decision{Deny: true, Held: true, Reason: fmt.Sprintf("%s (phase %s, %s)", why, p.Name, p.Decision)}
	}
	reach := "no repo"
	if len(p.Repos) > 0 {
		reach = strings.Join(p.Repos, ", ")
	}
	return Decision{Deny: true, Held: true, Reason: fmt.Sprintf(
		"skein gate: the phase is %s (%s), and it lets %s reach only %s. This command, to %s, is held until the phase changes: don't retry it. Tell your lead in one message if the work needs it.",
		p.Name, p.Decision, shown, reach, orUnread(repo))}
}

// Misnamed holds a line whose wrapper or shell, word, is named so that skein
// can't read what it runs (gate.Misnamed), where that could matter: the phase
// limits repos or is unread, a landing needs a verdict (strict), or a rule of
// patterns names push. Elsewhere, and with no word, it says nothing.
func Misnamed(word string, p HookPhase, strict bool, patterns []string) Decision {
	push := slices.ContainsFunc(patterns, func(r string) bool { return strings.Contains(r, "push") })
	if word == "" || (p.RepoAllowed("") && !strict && !push) {
		return Decision{}
	}
	return Decision{Deny: true, Held: true, Reason: fmt.Sprintf(
		"skein gate: skein can't read what %s runs, so the line is held: name the wrapper or shell in lower case, with no .exe and no backslash path", word)}
}

// The runtime's shell tools, each a command line in tool_input.command
// (the runtime's 2.1.336). The gate reads Bash's and Monitor's as a POSIX
// line; a PowerShell line it cannot read, so it refuses every one by name and
// never passes it (R9).
const (
	BashTool       = "Bash"
	MonitorTool    = "Monitor"
	PowerShellTool = "PowerShell"
)

// ShellTools is the gate's matcher: every shell tool, one hook entry.
const ShellTools = BashTool + "|" + MonitorTool + "|" + PowerShellTool

// ReadsLine is whether the gate reads tool's command as a POSIX line.
func ReadsLine(tool string) bool { return tool == BashTool || tool == MonitorTool }

// docsOnly is whether the push carries only the gate's allow_paths, and,
// when it can't tell, why it holds the push.
func docsOnly(in GateInput) (bool, string) {
	if !in.DocsPush() {
		return false, ""
	}
	if in.CarriesErr != nil {
		return false, "skein gate: could not read what this push carries, so it is held: " + in.CarriesErr.Error()
	}
	allowed := strings.Join(in.AllowPaths, ", ")
	if len(in.Carries) == 0 && !strings.Contains(in.Command, "git commit") {
		return false, ""
	}
	if len(in.Carries) == 0 {
		// Nothing is ahead of the upstream yet, and the line commits and
		// pushes in one command, so what the push will carry is not there to
		// read. Held, and told how to let the gate see it: in the live trial a
		// docs-only push written as one line was told only "held until the
		// phase changes: don't retry it".
		return false, fmt.Sprintf("skein gate: this push carries nothing yet, so the gate can't tell whether it is only %s. Commit first, then run git push in a command of its own: a push carrying only %s goes through in this phase, and any other is held", allowed, allowed)
	}
	for _, p := range in.Carries {
		if !anyMatch(in.AllowPaths, p) {
			return false, fmt.Sprintf("skein gate: the phase holds this push, which carries %s, outside %s, the only paths it lets through. Don't retry it: tell your lead in one message if the work needs it", p, allowed)
		}
	}
	return true, ""
}

func anyMatch(patterns []string, p string) bool {
	for _, pat := range patterns {
		if gate.MatchPath(pat, p) {
			return true
		}
	}
	return false
}

func orUnread(s string) string {
	if s == "" {
		return "a repo skein could not read"
	}
	return s
}
