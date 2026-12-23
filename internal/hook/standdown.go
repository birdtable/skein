package hook

// The stand-down's two deliveries: the request file is a
// Watcher (app/hooks's), so the brief names it in watchPaths and FileChanged
// wakes an idle session with it; a busy session's Stop is blocked once with
// the same words. Each tells only the session the request names, once per
// request between the two, never both (#952), and nothing for a request it
// cannot read. The words are the runtime's,
// handed in (spec.StandDownSayer): a hook with none tells nothing, and
// the request stays to be told. A request a stop already refused over unsaved
// work is answered, and is never told again: the session works on, and only a
// new ask, with a new nonce, tells it. Each telling names who asked
// and when, and leaves a guard.decision line with that cause in the record.

import (
	"os"
	"path"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/app/hooks"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/gate"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// StandDown is app/hooks's stand-down request, as a Watcher.
type StandDown = hooks.StandDown

// stopBlock keeps a busy session going to stand down, once per request,
// and never while it is already continuing for a stop hook. A stop it
// blocks goes on with the same turn, so the step the Stop's line closed is
// open again.
func stopBlock(in spec.Event, d Deps) {
	if !in.StopActive && (StandDown{Says: d.Says}).Words() != "" {
		if r, ok := hooks.TellAtStop(d.Dirs, d.Env, in.Session); ok {
			b := d.Says.StandDownBlock()
			b.StopBlock += "\n" + hooks.AskedBy(r)
			if d.reply(EvStop, b) == nil {
				_, _ = d.Step(in.Session, hooks.Reopens) //nolint:errcheck // fails open
				// after the reopen, so the telling is under the turn it goes on with
				d.record(in, spec.SpoolGuardDecision, hooks.ToldData(r, "stop"))
			}
			return
		}
	}
	heldAtStop(in, d)
}

// heldAtStop blocks a stop with the notes held for the session, the ones a
// FileChanged the OS's file events dropped never carried, and takes
// them once the block is written, so the next stop goes through. It runs
// while the session continues for a stop hook too: what it takes is not
// held again, so it cannot loop. Nothing held, or nothing read, lets the
// stop go.
func heldAtStop(in spec.Event, d Deps) {
	for _, w := range d.Watchers {
		i, ok := w.(*Inbox)
		if !ok {
			continue
		}
		say, err := i.Wake(d.Env, in)
		if err != nil || say == "" {
			return
		}
		r := spec.Reply{StopBlock: say}
		if i.Informs() {
			r = spec.Reply{StopContext: say} // news, not a blocker: no "blocking error"
		}
		if d.reply(EvStop, r) == nil {
			_ = i.Ack(d.Env)                         //nolint:errcheck // an unconfirmed note is read again; a double wake is no loss
			_, _ = d.Step(in.Session, hooks.Reopens) //nolint:errcheck // fails open
		}
		return
	}
}

// MachineJobs is the heavy-job answer from machine.toml's [jobs] in d's
// config folder, its slots in d's state folder, for the skein binary that
// runs the hook: nothing when there are none, or when anything could not be
// read.
func MachineJobs(d paths.Dirs) func(command string) ([]byte, bool) {
	return func(command string) ([]byte, bool) {
		exe, err := os.Executable()
		if err != nil {
			return nil, false
		}
		return machineJobs(d, exe, command)
	}
}

// JobsAs is MachineJobs for a process that is not skein: a refusal names
// skein, the program by its full path.
func JobsAs(d paths.Dirs, skein string) func(command string) ([]byte, bool) {
	return func(command string) ([]byte, bool) { return machineJobs(d, skein, command) }
}

func machineJobs(d paths.Dirs, exe, command string) ([]byte, bool) {
	p, err := machine.ConfigPath(d)
	if err != nil {
		return nil, false
	}
	c, err := rostertree.ReadMachine(p)
	if err != nil || len(c.Jobs) == 0 {
		return nil, false
	}
	var tu jobs.ToolUse
	tu.ToolName, tu.ToolInput.Command = ToolBash, command
	return jobs.Decide(c.Jobs, tu, exe, func(name string) []jobs.Holder {
		dir, err := jobs.DirOf(d, name, c.Jobs[name])
		if err != nil {
			return nil
		}
		st, _ := jobs.Read(dir, c.Jobs[name].Slots)
		return st.Holders
	})
}

// ToolBash is Claude's shell tool, which the gate and the job slot read.
const ToolBash = hooks.ToolBash

// A pattern kill: pkill and killall end every process on the
// machine whose name or command line answers to them, other agents' runs
// among them. A roster may deny one as config, Bash(pkill -f*) in a deny
// list; the runtime's own denial then says nothing of what to run instead. The
// hook answers such a line first, with a deny that names skein job stop,
// which ends the caller's own runs by the slot each holds. The rule stays
// the roster's: a line it does not deny is left alone. It fails open:
// a roster or a line it can't read says nothing, and the runtime's rule holds.
var patternKills = []string{"pkill", "killall"}

// killDenied is the deny reason for command, a pattern kill one of the
// agent's deny rules names, and "" for any other line.
func killDenied(command string, d Deps) string {
	// every Bash call passes here: the roster is read only for a line that
	// names a pattern kill at all
	if d.Load == nil || !slices.ContainsFunc(patternKills, func(k string) bool { return strings.Contains(strings.ToLower(command), k) }) {
		return ""
	}
	p, err := d.Load(d.Env.Project)
	if err != nil {
		return ""
	}
	e, err := p.Tree.Resolve(d.Env.Agent)
	if err != nil {
		return ""
	}
	cmds, err := gate.Commands(command)
	if err != nil {
		return ""
	}
	for _, words := range cmds {
		if len(words) == 0 || !slices.Contains(patternKills, strings.ToLower(path.Base(words[0]))) {
			continue
		}
		for _, r := range e.Deny {
			if pat, ok := formation.GatePattern(r); ok && jobs.Pattern(pat, words) {
				stop := names.Expand(names.Tool + " {job} stop")
				return "skein: the roster denies Bash(" + pat + "): " + path.Base(words[0]) + " ends every process on the machine that answers to it, other agents' runs among them. " +
					stop + " ends your own heavy runs, each by the slot it holds, and " + stop + " <name> one job's; " + names.Expand(names.Tool+" {job}") + " lists every run and whose it is"
			}
		}
	}
	return ""
}
