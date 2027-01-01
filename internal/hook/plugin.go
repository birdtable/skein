package hook

// What skein's plugin holds, the hook's side of it: the events the hook
// answers, each entry's budget, the entries that wake an idle session, the
// guards that fail closed and the skills. Plugin hands them to the runtime,
// whose adapter writes the plugin in its own format (#947): the hook names
// no runtime's file (P12).

import (
	"github.com/birdtable/skein/internal/app/hookask"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Runtime is the runtime word on the hook line: hookask's.
const Runtime = hookask.Runtime

// Claude's event names (hooks): app/hooks's, where Record reads them (#940).
const (
	EvSessionStart        = hooks.EvSessionStart
	EvUserPromptSubmit    = hooks.EvUserPromptSubmit
	EvUserPromptExpansion = hooks.EvUserPromptExpansion
	EvPreToolUse          = hooks.EvPreToolUse
	EvPostToolUse         = hooks.EvPostToolUse
	EvPostToolUseFailure  = hooks.EvPostToolUseFailure
	EvPermissionRequest   = hooks.EvPermissionRequest
	EvNotification        = hooks.EvNotification
	EvStop                = hooks.EvStop
	EvStopFailure         = hooks.EvStopFailure
	EvSubagentStart       = hooks.EvSubagentStart
	EvSubagentStop        = hooks.EvSubagentStop
	EvPreCompact          = hooks.EvPreCompact
	EvPostCompact         = hooks.EvPostCompact
	EvPreModelSwitch      = hooks.EvPreModelSwitch
	EvPostModelSwitch     = hooks.EvPostModelSwitch
	EvElicitation         = hooks.EvElicitation
	EvElicitationResult   = hooks.EvElicitationResult
	EvFileChanged         = hooks.EvFileChanged
	EvSessionEnd          = hooks.EvSessionEnd
)

// Events are the Claude events skein registers (D1): the rest of Claude's
// are kept out until something reads them.
var Events = []string{
	EvSessionStart, EvUserPromptSubmit, EvUserPromptExpansion, EvPreToolUse, EvPostToolUse, EvPostToolUseFailure, EvPermissionRequest, EvNotification, EvStop, EvStopFailure, EvSubagentStart, EvSubagentStop, EvPreCompact, EvPostCompact, EvPreModelSwitch, EvPostModelSwitch, EvElicitation, EvElicitationResult, EvFileChanged, EvSessionEnd,
}

// The guards a PreToolUse entry runs, by the word after the event, and the
// tools each matches by exact name (hooks, Matcher patterns: letters only
// is an exact string, and names joined by | match any of them).
const (
	GuardGate = hooks.GuardGate
	GuardAsk  = hooks.GuardAsk
)

// WakeAtBind is the word after SessionStart on its second entry, the one
// that delivers the notes held while the session started (#398, B-600):
// asyncRewake, as FileChanged's, so its exit 2 wakes a session idle at
// its prompt, and apart from the brief's entry, which must answer first.
const WakeAtBind = hookask.WakeAtBind

// WaitAtStop is the word after Stop on its second entry, the one that
// waits while the session sits at its prompt and wakes it when a watched
// file changes, read by its size and time, not by a file event, which a
// loaded fseventsd drops: asyncRewake, so its exit 2 wakes the idle
// session, as FileChanged's would have.
const WaitAtStop = hookask.WaitAtStop

// Closed are the guards that fail closed, with Claude's own switch,
// onFailure "block" (v2.1.295+): a hook that can't start, times out or
// exits with anything but 0 or 2 then does what exit 2 does (R9). No other
// entry carries it (T-14). It is read from the Closed entries of guard.Tools,
// where each guard declares its kind.
var Closed = guard.ClosedTools()

// Skills are the skills the plugin carries, by name: each is a SKILL.md
// the runtime's adapter writes.
func Skills() map[string]string {
	return map[string]string{"standdown": StandDownSkill, "pickup": PickupSkill, "dispatch": DispatchSkill, "team": TeamSkill,
		"focus": FocusSkill, "unfocus": UnfocusSkill}
}

// Plugin is the spec of the plugin whose entries run skein at program, which
// must be absolute, and, where the caller sets Small, the small hook program on
// each entry it asks the Engine for: the events, each entry's budget from the
// one table Run's deadline reads (budgetOf), the SessionStart and Stop
// entries that wake an idle session by their second entry and FileChanged
// by its own, the closed guards and the skills, for this build's contract.
func Plugin(program string) spec.PluginSpec {
	return spec.PluginSpec{Program: program, Own: func(event, _ string) bool { return hookask.SkeinRuns(event) }, Events: Events, Budget: budgetOf,
		Rewake: map[string]string{EvSessionStart: WakeAtBind, EvStop: WaitAtStop, EvFileChanged: ""},
		Closed: Closed, Skills: Skills(), Contract: spec.ContractVersion}
}

// StandDownSkill is the plugin's standdown skill, which the wake and the
// Stop block name. Its commands are ones Claude runs
// without a permission prompt under acceptEdits: it named git log @{u}..,
// whose brace Claude asks a person about, so every stand-down of the live
// trial stopped at a prompt with nobody there.
const StandDownSkill = `---
name: standdown
description: Stand down when skein asks: write your NOW line, commit, push, then stop working.
---

skein has asked this session to stand down. Do this, in order, and nothing else:

1. Finish or set aside the step you are on. Start no new work.
2. Write your NOW line in your team's run log: ` + "`skein log now \"<what you were doing, at a gated sha or a ticket number>\"`" + `.
   skein writes it as you, so run no git for it. Cite only facts that cannot move: a sha, a
   ticket, a decision's id. Never HEAD.
3. Commit everything in your worktree that should be kept, and push your branch
   (` + "`git push -u origin HEAD`" + `). If your brief has a save ref line, run the push it
   names instead: the repo's push gate lets that ref through, so the push needs nothing added
   to it. Then run ` + "`git status -sb`" + `: it must list no changed file, and no ` + "`[ahead N]`" + `
   unless you pushed to the save ref, which holds those commits. Run each command on its own,
   from your worktree as you are, with no ` + "`cd`" + `: a line with a brace or a cd before git asks
   a person, and nobody is there to answer.
4. Say "stood down" and stop. skein checks the tree, and closes the session only when it is
   clean and pushed. If it is not, skein says what is unsaved and leaves you running: save it.
`

// TeamSkill is the plugin's team skill, for a lead or a top agent to see
// its own agents and put away or wake them (#132; operator, 2026-10-22: "if
// a lead knows his agent is not doing anything why wont he park or stop or
// sleep him"). skein holds the scope, not the skill: a lead's park, stop or
// start of an agent outside its tree is refused, naming who may.
// Every command is one skein line, with no brace, cd or chain.
const TeamSkill = `---
name: team
description: See your own agents, and pause, stop or wake them: an idle one is paused, a finished one stopped, a needed one sent its ticket.
---

You lead agents: the ones whose reports_to is you, and theirs below them. A top agent (no
reports_to) leads the whole roster. Act only on your own: skein refuses the rest, and says
who may.

1. See them: run ` + "`skein agent`" + `, and read the branch under your name. Each
   agent is working, idle, waiting on you, paused, off, queued or stopped.
2. Pause any idle agent with nothing to do, or whose ticket is done and pushed:
   ` + "`skein agent pause <name>`" + `. It closes the agent at its prompt with no stand-down and
   keeps its worktree and its conversation. skein refuses a pause mid turn or waiting on a
   person: leave that one be.
3. Stop an agent that finished and will not be needed again today:
   ` + "`skein agent stop <name>`" + `. It asks for a stand-down, and closes the agent once its
   tree is clean and pushed (R3). A refused stop says what is unsaved: tell the agent.
4. Wake an agent you need with its ticket: ` + "`skein agent send <name> \"<the ticket, and what to do>\"`" + `.
   A paused or off agent is resumed with the note as its first prompt, inside the
   guards. A stopped one waits for ` + "`skein agent start <name>`" + `.
5. With ` + "`--dry-run`" + `, each command says what it would do and
   changes nothing. Run that first when you are unsure.

Do this whenever an agent of yours finishes a ticket, and before you ask for a new agent:
an idle agent holds room that another start waits for.
`
