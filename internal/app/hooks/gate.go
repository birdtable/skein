package hooks

// The push and deploy gate's reads (7.2, R9): the line is matched against
// what the roster gates (domain/gate), then the phase, the push's remote and
// what the push carries are read only as far as the line needs them, and
// handed to guard.Gate, which decides. What is read and what is recorded
// stay here; what is decided is domain/guard's.

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/go-shell/shell"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/gate"
	"github.com/birdtable/skein/internal/domain/gate/dir"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/phase"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The words a guard's entry is called by, after PreToolUse on its line.
const (
	GuardGate   = "gate"
	GuardAsk    = spec.GuardAskName
	decideAllow = "allow"
)

// A verdict is a guard's answer: deny with a reason, or let it through,
// and whether the command was one the guard holds at all.
type verdict struct {
	deny   bool
	reason string
	held   bool   // a gated command or a question in a guarded phase: recorded either way
	rule   string // the deny rule that refused, for status's count
	phase  string // the phase a question was asked in, for the minutes it waits
}

// verdictOf is a guard's decision as the hook records and prints it.
func verdictOf(v guard.Decision) verdict {
	return verdict{deny: v.Deny, held: v.Held, reason: v.Reason}
}

// ctx is the context the hook handed in; the edge sets it before any guard runs.
func (d Deps) ctx() context.Context { return d.Ctx }

func (d Deps) now() time.Time {
	if d.Now == nil {
		return time.Now()
	}
	return d.Now()
}

// Guard runs the closed guard called name on in, which perr says could not
// be read whole, and answers as a Reply: Deny is why the call is refused,
// "" lets it through. An unknown name refuses, and anything a guard could
// not read denies (R9). A session skein did not start is let through (R2).
// A deny or a held call is recorded as a guard.decision line.
func Guard(name string, in spec.Event, perr error, d Deps) spec.Reply {
	if !d.Env.Skein() {
		return spec.Reply{}
	}
	switch name {
	case GuardAsk:
		return Ask(in, perr, d)
	case GuardGate:
		return Gate(in, perr, d)
	}
	v := verdict{deny: true, reason: fmt.Sprintf("skein: no guard called %q, so this entry refuses", name)}
	return v.answer(name, in, d)
}

// Gate is the push and deploy gate's answer to in: a deny rule of the
// roster's first, then the gate. A deny or a held push is recorded.
func Gate(in spec.Event, perr error, d Deps) spec.Reply {
	var v verdict
	if rule, why := ruleDenied(in, perr, d); why != "" {
		v = verdict{deny: true, reason: why, rule: rule}
	} else {
		v = gateVerdict(in, perr, d)
	}
	return v.answer(GuardGate, in, d)
}

// answer records v as guard's decision when it denies or holds, and is the
// Reply that refuses when it denies. A record that fails is dropped: the
// answer stands (R9).
func (v verdict) answer(guard string, in spec.Event, d Deps) spec.Reply {
	if v.deny || v.held {
		decision := decideAllow
		if v.deny {
			decision = decideDeny
		}
		data := map[string]any{keyGuard: guard, keyDecision: decision, keyReason: v.reason, keyTool: in.Tool}
		if v.rule != "" {
			data["rule"] = v.rule
		}
		if v.phase != "" {
			data["phase"] = v.phase
		}
		if in.ToolUse != "" {
			data[spec.KeyUseID] = in.ToolUse
		}
		_ = RecordKind(d.ctx(), in, event.GuardDecision, data, d) //nolint:errcheck // R9: fails open
	}
	if v.deny {
		return spec.Reply{Deny: v.reason}
	}
	return spec.Reply{}
}

// gateVerdict is the push and deploy gate: it matches the line
// against what the roster gates (domain/gate), reads the phase, the
// push's remote and what the push carries only as far as the line needs
// them, and hands them to guard.Gate, which decides; a held push to a
// default branch then meets the landing rule. Every gated command of the
// line is judged, in the folder it runs in (gatefolder.go). A line that can't
// be read is refused before any of it, whatever words it holds.
func gateVerdict(in spec.Event, perr error, d Deps) verdict {
	g := guard.GateInput{Payload: perr, Tool: in.Tool, Command: in.Command}
	if perr != nil || !guard.ReadsLine(in.Tool) {
		return verdictOf(guard.Gate(g))
	}
	if _, err := gate.Judged(in.Command); err != nil {
		return unreadLine()
	}
	refused, repairs := rosterPushes(in, d)
	if refused != "" {
		return verdict{deny: true, held: true, reason: refused}
	}
	p, err := d.Load(d.Env.Project)
	if err != nil {
		if repairs {
			return verdict{held: true, reason: "the roster could not be read, and this push carries one that loads"}
		}
		g.Roster = err
		g.Rule, _, _ = gate.Gated(gate.Patterns(nil, err), in.Command) //nolint:errcheck // R9: an unreadable line was refused above, and a rule comes with any other error
		if g.Rule == "" && gate.Hidden(gate.Unread, in.Command) != "" {
			g.Rule = gate.Unread[0]
		}
		if g.Rule == "" {
			g.Rule, _ = gate.Valued(gate.Unread, in.Command)
		}
		return verdictOf(guard.Gate(g))
	}
	f := p.Tree.Formation
	held, err := Rules(f)
	if err != nil {
		g.Roster = err
	}
	patterns := gate.Patterns(held.Commands, err)
	rule, words, lineErr := gate.Gated(patterns, in.Command)
	g.Rule, g.Words = rule, words
	if lineErr != nil {
		g.Words = nil // a line no shell reads is held by its rule's literal words alone
	}
	hidden := gate.Hidden(patterns, in.Command)
	inValue, name := gate.Valued(patterns, in.Command)
	if g.Rule == "" && hidden == "" && inValue == "" {
		return verdict{}
	}
	g.Phase = guardPhase(d.readPhase(f))
	// A push no pattern can be matched against is held wherever a push could be refused, and so is
	// a gated command in a variable's text.
	if hidden != "" && (limits(g.Phase) || strict(f)) {
		return unreadProgram(hidden)
	}
	if inValue != "" && (limits(g.Phase) || strict(f)) {
		return commandInValue(inValue, name)
	}
	// Each gated command is judged where it runs: the first refusal answers,
	// else every reason is kept, once.
	out := verdict{}
	var reasons []string
	for _, c := range heldCommands(in, patterns, g) {
		v := judge(c, g, in, f, held.AllowPaths, d)
		if v.deny {
			return v
		}
		out.held = out.held || v.held
		if v.reason != "" && !slices.Contains(reasons, v.reason) {
			reasons = append(reasons, v.reason)
		}
	}
	out.reason = strings.Join(reasons, "; ")
	return out
}

// readPush fills in what the gate reads of a held command in in's folder:
// the repo its remote names and the roster's, and, only when the phase holds
// that repo and the gate names allow_paths, the paths a push carries. It
// returns why the folder's remote was not read, nil when it was.
func readPush(g *guard.GateInput, in spec.Event, f *roster.Formation, allow []string, d Deps) (unread error) {
	if d.Remote != nil {
		g.Remote, unread = d.Remote(d.ctx(), in.Cwd) // unread, the roster's repo stands for the session's own folder
	}
	if a, ok := f.Agent(d.Env.Agent); ok {
		g.Agent = a.Repo
	}
	if d.Outgoing != nil {
		g.AllowPaths = allow
	}
	if g.Phase.RepoAllowed(g.Repo()) || !g.DocsPush() {
		return unread
	}
	g.Carries, g.CarriesErr = d.Outgoing(d.ctx(), in.Cwd)
	return unread
}

// readPhase is the phase now, fetched when the cache is stale: a guard
// never takes a stale read.
func (d Deps) readPhase(f *roster.Formation) phase.Reading {
	src, err := d.Phase(f)
	if err != nil {
		return phase.Reading{Configured: f.Phase != nil, Err: err}
	}
	return observe.Phase(d.ctx(), f, src, observe.PhaseOptions{Fetch: true, Now: d.now, Dirs: d.Dirs})
}

// guardPhase is r as the guards read it.
func guardPhase(r phase.Reading) guard.HookPhase {
	return guard.HookPhase{Configured: r.Configured, Err: r.Err, Name: r.File.Phase, Decision: r.File.Decision, Unattended: r.Rules.Unattended, Ask: r.Rules.Ask, Repos: r.Rules.Repos}
}

// ruleDenied is the refusal of a Bash line that runs a command one of the
// agent's deny rules names, and "" for any other call: the rule, the file
// and line it is written on, the command of the line that matched, and its
// why. The runtime refuses a launch-time rule with no reason, so the hook
// answers first. It fails open: a payload, a roster or a line it can't read
// says nothing here, the same rules were passed at launch, and the gate
// still reads the line.
func ruleDenied(in spec.Event, perr error, d Deps) (rule, reason string) {
	if perr != nil || in.Tool != ToolBash || d.Load == nil {
		return "", ""
	}
	p, err := d.Load(d.Env.Project)
	if err != nil {
		return "", ""
	}
	e, err := p.Tree.Peek(d.Env.Agent)
	if err != nil || len(e.Denies) == 0 {
		return "", ""
	}
	cmds, err := gate.Judged(in.Command)
	if err != nil {
		return "", ""
	}
	patterns, of := denyPatterns(e.Denies)
	for _, words := range cmds {
		cmd := gate.ReadCommand(words)
		if i := slices.IndexFunc(patterns, cmd.Match); i >= 0 {
			r := of[patterns[i]]
			return r.Rule, denial(r, fmt.Sprintf("%q", strings.Join(words, " ")))
		}
	}
	if pattern, name := gate.ValuedAsRead(patterns, in.Command); pattern != "" {
		r := of[pattern]
		return r.Rule, denial(r, "a command this line runs with the text of $"+name)
	}
	return "", ""
}

// denial is why r refuses a line, what being the command of it that r matches.
func denial(r roster.DenyRule, what string) string {
	why := r.Why
	if why == "" {
		why = "the rule gives no why, so skein can't say what to run instead: ask your lead"
	}
	rule := r.Rule
	if r.Written != "" {
		rule = r.Written + ", so " + r.Rule + " too"
	}
	return fmt.Sprintf("skein: the roster denies %s (%s:%d deny), which %s matches: %s", rule, r.File, r.Line, what, why)
}

// denyPatterns are rules as the gate's matcher takes them, in the order they are tried, and the rule
// each is of. The rules hold their 0.6 names as the runtime matches them, so after all of them each
// written one stands again under those names, as the gate's matcher, whose globs stay within one
// word, needs them.
func denyPatterns(rules []roster.DenyRule) (patterns []string, of map[string]roster.DenyRule) {
	of = make(map[string]roster.DenyRule, len(rules))
	add := func(pat string, r roster.DenyRule) {
		if _, had := of[pat]; !had {
			patterns, of[pat] = append(patterns, pat), r
		}
	}
	for _, r := range rules {
		if pat, ok := gate.RulePattern(r.Rule); ok {
			add(prefixed(pat), r)
		}
	}
	for _, r := range rules {
		pat, ok := gate.RulePattern(r.Rule)
		if !ok || r.Written != "" {
			continue
		}
		for _, now := range gate.Held(prefixed(pat))[1:] {
			as := r
			as.Rule, as.Written = ToolBash+"("+now+")", r.Rule
			add(now, as)
		}
	}
	return patterns, of
}

// prefixed is a deny rule's pattern as the gate's matcher takes it. The
// runtime reads a trailing * as any rest of the line, "comment*" and
// "push:*" too, where the matcher's globs stay within one word.
func prefixed(pat string) string {
	if p, ok := strings.CutSuffix(pat, ":*"); ok {
		return p + " *"
	}
	if strings.HasSuffix(pat, "*") && !strings.HasSuffix(pat, " *") && pat != "*" {
		return pat + " *"
	}
	return pat
}

// rosterPushes reads each push of the line that lands on a default branch.
// refused is why one carries a roster that does not load, "" for none; a program
// the shell expands that may push is read as git.
// repairs is true when the line pushes only rosters that load, each from a
// directory the line names for certain.
func rosterPushes(in spec.Event, d Deps) (refused string, repairs bool) {
	if d.PushedRoster == nil || d.Default == nil || !strings.Contains(in.Command, "push") {
		return "", false
	}
	cmds, err := dir.Of(shell.LocalSystem(), in.Cwd, in.Command)
	if err != nil {
		return "", false
	}
	var t tally
	for _, c := range cmds {
		if path.Base(c.Words[0]) != "git" {
			if !gate.MayPush(c.Words) {
				continue
			}
			t.other++ // what it runs is not known, so its roster repairs nothing
		}
		t.commits = t.commits || slices.Contains(c.Words, "commit")
		if i := slices.Index(c.Words, "push"); i > 0 {
			for _, at := range pushedFrom(c) {
				if refused := t.push(in, at, c.Words[i:], d); refused != "" {
					return refused, false
				}
			}
		}
	}
	return "", t.loaded > 0 && t.other == 0
}

// pushedFrom is c once for each repo its push may be of: the ones git is told by name, and the
// folder's, unless c names its repo itself. A repo found by name is never one the line names for
// certain, so its roster repairs nothing.
func pushedFrom(c dir.Command) []dir.Command {
	if !c.Folder || len(c.Told) == 0 && c.Unknown == "" {
		return []dir.Command{c}
	}
	var out []dir.Command
	if !c.Own {
		here := c
		if c.Unknown != "" && len(c.Maybe) == 0 {
			here.Maybe = []dir.Place{c.Place} // not certain, so its roster repairs nothing
		}
		here.Unknown = ""
		out = append(out, here)
	}
	for _, to := range c.Told {
		named := c
		named.Place, named.Maybe, named.Unknown = to, []dir.Place{to}, ""
		out = append(out, named)
	}
	if len(out) == 0 {
		return []dir.Command{c}
	}
	return out
}

// tally is what a line's pushes were found to be: rosters that load, and
// everything else.
type tally struct {
	commits       bool
	loaded, other int
}

// push judges one git push of the line, whose words from "push" on are
// words, and is why it is refused, "" when it is not.
func (t *tally) push(in spec.Event, c dir.Command, words []string, d Deps) string {
	if c.Unplaced != "" {
		return "skein gate: this push is refused: it runs in " + c.Unplaced + ", so where it lands can't be read: name the folder with its drive, as git -C C:/repo push, or cd there in a call of its own and push from it"
	}
	if c.Unknown != "" {
		t.other++
		return ""
	}
	at := c.Dir
	// Held for every agent, whatever the phase and the landing rule: a line
	// can clone the roster's repo into a folder and push it, and that folder
	// reads as no roster until it is there.
	if at != in.Cwd && !d.there(at) {
		return "skein gate: this push is refused: it runs in " + at + ", a folder that can't be read, so what it carries can't be: make the folder in a call of its own, then push"
	}
	pushes, ok := gate.Pushes(append([]string{"git"}, words...))
	def, err := d.Default(d.ctx(), at)
	if !ok || err != nil {
		return t.unread(at, ok, err, d)
	}
	if len(pushes) == 0 {
		pushes = []gate.Push{{Src: "HEAD", Dst: d.Branch(d.ctx(), at)}}
	}
	for _, p := range pushes {
		if p.Dst != def || p.Src == "" {
			t.other++
			continue
		}
		switch fleet, err := d.PushedRoster(d.ctx(), d.Env.Project, at, p.Src, t.commits); {
		case errors.Is(err, ErrRosterUnread):
			return fmt.Sprintf("skein gate: this push to %s is refused: %v", def, err)
		case !fleet:
			t.other++
		case err != nil:
			return fmt.Sprintf("skein gate: this push would put a roster that does not load on %s, so it is refused: %v", def, err)
		case len(c.Maybe) > 0:
			t.other++
		default:
			t.loaded++
		}
	}
	return ""
}

// unread judges a push from at, a folder the line names, whose push words (ok
// false) or default branch (err) could not be read, so where it lands is
// not known: one from the roster's repo is refused, naming what was not
// read, as a gate that can't run refuses (R9); one from another repo is
// another's, as before.
func (t *tally) unread(at string, ok bool, err error, d Deps) string {
	what := "its default branch was not read: " + fmt.Sprint(err)
	if !ok {
		what = "the line's push could not be read whole"
	}
	fleet, ferr := d.PushedRoster(d.ctx(), d.Env.Project, at, "HEAD", t.commits)
	switch {
	case errors.Is(ferr, ErrRosterUnread):
		return "skein gate: this push is refused: " + what + "; and " + ferr.Error()
	case fleet:
		return "skein gate: this push from the fleet's roster repo is refused: " + what
	}
	t.other++
	return ""
}

// landWindow is how far back the run logs are read for a proof, as skein
// proven reads.
const landWindow = 3 * 24 * time.Hour

// landVerdict is the gate's answer to a push in words, empty when it lands
// nothing on the default branch or its tree has a verdict. Without
// land_requires a landing with none is held only to be recorded; with it,
// it is denied.
func landVerdict(in spec.Event, words []string, f *roster.Formation, allow []string, d Deps) verdict {
	if d.Default == nil || d.Recent == nil || d.Runs == nil {
		return verdict{}
	}
	return verdictOf(guard.Land(readLand(in, words, f, allow, d)))
}

// readLand reads what guard.Land decides on: the pushes words make, the
// default branch, the commits of each push to it, and, once any were read,
// the run logs' proofs of their trees. It stops at what the rule cannot
// pass: a push it cannot parse, or a default branch it cannot read.
func readLand(in spec.Event, words []string, f *roster.Formation, allow []string, d Deps) guard.LandInput {
	l := guard.LandInput{Strict: f.Gate != nil && f.Gate.LandRequires == roster.LandVerdict}
	pushes, ok := gate.Pushes(words)
	if !ok {
		l.Unparsed = true
		return l
	}
	if l.Default, l.DefaultErr = d.Default(d.ctx(), in.Cwd); l.DefaultErr != nil {
		return l
	}
	if len(pushes) == 0 {
		pushes = []gate.Push{{Src: "HEAD", Dst: d.Branch(d.ctx(), in.Cwd)}}
	}
	docsGate := len(allow) > 0
	if docsGate {
		l.AllowPaths = allow
	}
	var trees []string
	for _, p := range pushes {
		lp := guard.LandPush{Push: p}
		if p.Dst != "" && p.Dst == l.Default && p.Src != "" {
			lp.Commits, lp.Err = d.Recent(d.ctx(), in.Cwd, p.Src, guard.LandWalk)
			if docsGate && d.Changed != nil {
				lp.Carries, lp.CarriesErr = d.Changed(d.ctx(), in.Cwd, p.Src)
			}
			for _, c := range lp.Commits {
				trees = append(trees, c.Tree)
			}
		}
		l.Pushes = append(l.Pushes, lp)
	}
	if len(trees) > 0 {
		l.Proven, l.ProofsErr = d.proven(f, trees)
	}
	return l
}

// proven is which of trees the run logs prove, and what could not be read.
func (d Deps) proven(f *roster.Formation, trees []string) (map[string]bool, []string) {
	if d.Proofs == nil {
		return nil, []string{"the run logs were not handed in"}
	}
	proof, errs := d.Proofs(d.ctx(), f, d.now().Add(-landWindow), d.Runs)
	got := map[string]bool{}
	for _, t := range trees {
		if proof(t) {
			got[t] = true
		}
	}
	return got, errs
}
