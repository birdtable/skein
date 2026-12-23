package roster

// [states], [phases], [gate] and [runs]: what each state allows, the gated lines,
// and where the run logs are.

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/domain/roster/tags"
	"github.com/birdtable/skein/internal/kernel/gaterule"
)

// GatePattern is rule's command pattern, "git push *" for Bash(git push *),
// and false for a rule the gate cannot hold: the gate's.
func GatePattern(rule string) (string, bool) { return gaterule.RulePattern(rule) }

// StateRules is one [states.<name>]: who may start, where a push may go,
// whether nobody watches and who may still ask. rollout stays in [phases].
type StateRules struct {
	Roles      []string `toml:"roles"`
	Repos      []string `toml:"repos"`
	Unattended bool     `toml:"unattended"`
	Ask        []string `toml:"ask"`
	// Tell is the notice kinds a person is still sent in an unattended
	// state; empty sends none, and every finding goes to its lead alone.
	Tell []string `toml:"tell"`
	// AskMode is what a question to a person does in an unattended state,
	// from an agent Ask names or one with no lead: AskRecord (the default)
	// records it and the agent goes on, AskBlock lets it wait for a person.
	// An agent's or a kind's ask_mode wins over it.
	AskMode string `toml:"ask_mode"`
}

// The ask modes: a question recorded while the agent goes on, or one that
// waits for a person.
const (
	AskRecord = "record"
	AskBlock  = "block"
)

// AskModes are the values ask_mode takes.
func AskModes() []string { return []string{AskRecord, AskBlock} }

// AskModeOf is the ask mode of an agent whose own or kind's ask_mode is
// own, in a state whose ask_mode is state: own when set, else state, else
// AskRecord.
func AskModeOf(state, own string) string {
	switch {
	case own != "":
		return own
	case state != "":
		return state
	}
	return AskRecord
}

// foldStates puts each [states.<name>] into Phases, the map the phase
// reader reads: its four keys are the phase's, and the phase keeps the
// rollout a [phases.<name>] sets. A [phases.<name>] that sets one of the
// four is refused (movedPhases), so nothing else writes them.
func (f *Formation) foldStates() {
	for name, s := range f.States {
		if f.Phases == nil {
			f.Phases = map[string]PhaseRules{}
		}
		r := f.Phases[name]
		r.Roles, r.Repos, r.Unattended, r.Ask, r.Tell, r.AskMode = s.Roles, s.Repos, s.Unattended, s.Ask, s.Tell, s.AskMode
		f.Phases[name] = r
	}
}

// stateKeys are the keys [phases.<name>] held and [states.<name>] holds now.
func stateKeys() []string { return []string{"roles", "repos", "unattended", "ask"} }

// movedPhases refuses each [phases.<name>] that sets roles, repos,
// unattended or ask, at its own line: those moved to [states.<name>] and
// are not read from the old table, and where both are set the old one's
// would decide nothing. A [phases.<name>] holding only rollout stays.
func (f *Formation) movedPhases() []error {
	phases := f.table("phases")
	if phases == nil {
		return nil
	}
	var errs []error
	written := phases.Keys()
	slices.Sort(written)
	for _, name := range written {
		var set []string
		for _, k := range stateKeys() {
			if _, ok := f.table("phases", name).Get(k); ok {
				set = append(set, k)
			}
		}
		if len(set) == 0 {
			continue
		}
		old, now := "[phases."+name+"]", "[states."+name+"]"
		at := f.line("phases." + name)
		if _, both := f.States[name]; both {
			errs = append(errs, f.errAt(at, "%s is now %s, and %s is set too: move %s into it and delete them here", old, now, now, strings.Join(set, ", ")))
			continue
		}
		errs = append(errs, f.errAt(at, "%s is now %s: write %s under %s, which is where they are read", old, now, strings.Join(set, ", "), now))
	}
	return errs
}

func (f *Formation) checkPhases() []error {
	var errs []error
	bad := func(line int, format string, a ...any) { errs = append(errs, f.errAt(line, format, a...)) }
	errs = append(errs, f.movedPhases()...)
	if len(f.States) > 0 && f.Phase == nil {
		bad(f.line("states"), "[states] says what each state allows, and there is no [phase] naming the file that says which one holds")
	}
	if f.Gate != nil && f.Phase == nil {
		bad(f.line("gate"), "[gate] holds pushes to the phase, and there is no [phase]")
	}
	if f.irreversible() != nil && f.Phase == nil {
		bad(f.line("rules.irreversible"), "[rules.irreversible] holds pushes to the phase, and there is no [phase]")
	}
	errs = append(errs, f.checkIrreversible()...)
	errs = append(errs, f.checkPhaseTables()...)
	errs = append(errs, f.checkGateAndRuns()...)
	return errs
}

// checkPhaseTables checks each [states.<name>] at its own line.
func (f *Formation) checkPhaseTables() []error {
	var errs []error
	bad := func(line int, format string, a ...any) { errs = append(errs, f.errAt(line, format, a...)) }
	for _, name := range sortedKeys(f.States) {
		r := f.States[name]
		at := f.line("states." + name)
		for _, a := range r.Ask {
			if _, ok := f.Agent(a); !ok && !f.hasRole(a) {
				bad(at, "states.%s ask names %q, which is no agent, kind or role in the roster", name, a)
			}
		}
		if len(r.Ask) > 0 && !r.Unattended {
			bad(at, "states.%s ask lists who may ask a person in an unattended state, and the state is not unattended", name)
		}
		for _, k := range r.Tell {
			if !slices.Contains(NoticeKinds(), k) {
				bad(at, "states.%s tell holds %q, which is no notice kind: one of %s", name, k, strings.Join(NoticeKinds(), ", "))
			}
		}
		if r.AskMode != "" && !slices.Contains(AskModes(), r.AskMode) {
			bad(at, "states.%s ask_mode is %q: one of %s", name, r.AskMode, strings.Join(AskModes(), ", "))
		}
		if r.AskMode != "" && !r.Unattended {
			bad(at, "states.%s ask_mode says what a question to a person does in an unattended state, and the state is not unattended", name)
		}
		if len(r.Tell) > 0 && !r.Unattended {
			bad(at, "states.%s tell lists what a person is still sent in an unattended state, and the state is not unattended", name)
		}
		for _, repo := range r.Repos {
			if repo != "*" && strings.Count(repo, "/") != 1 {
				bad(at, "states.%s repos holds %q, which is not owner/name or *", name, repo)
			}
		}
	}
	return errs
}

func (f *Formation) irreversible() *Irreversible {
	if f.Rules == nil {
		return nil
	}
	return f.Rules.Irreversible
}

// checkIrreversible refuses a tag the gate cannot hold, so no roster says it
// gates what nothing reads: the gate holds Bash lines only.
func (f *Formation) checkIrreversible() []error {
	t := f.irreversible()
	if t == nil {
		return nil
	}
	var errs []error
	bad := func(key, format string, a ...any) {
		errs = append(errs, f.errAt(f.line("rules.irreversible."+key), format, a...))
	}
	for _, s := range t.Tags {
		switch tag, err := tags.Parse(s); {
		case err != nil:
			bad("tags", "rules.irreversible tags: %v", err)
		case tag.Kind != tags.Bash:
			bad("tags", "rules.irreversible tags %q: the gate holds only bash: tags", s)
		}
	}
	for _, p := range t.AllowPaths {
		if !relativeGlob(p) {
			bad("allow_paths", "rules.irreversible allow_paths %q is not a path pattern relative to the repo", p)
		}
	}
	return errs
}

func relativeGlob(p string) bool {
	_, err := path.Match(strings.ReplaceAll(p, "**", "*"), "x")
	return err == nil && !strings.HasPrefix(p, "/")
}

// checkGateAndRuns checks [gate] and [runs], and refuses [gate]'s moved keys.
func (f *Formation) checkGateAndRuns() []error {
	var errs []error
	bad := func(line int, format string, a ...any) { errs = append(errs, f.errAt(line, format, a...)) }
	if g := f.Gate; g != nil {
		at := f.line("gate")
		if g.Commands != nil {
			bad(f.line("gate.commands"), "[gate] commands is not read: write it as [rules.irreversible] tags")
		}
		if g.AllowPaths != nil {
			bad(f.line("gate.allow_paths"), "[gate] allow_paths is not read: write it as [rules.irreversible] allow_paths")
		}
		if g.LandRequires != "" && g.LandRequires != LandVerdict {
			bad(at, "gate land_requires %q is not %q, the only thing a landing can be held for", g.LandRequires, LandVerdict)
		}
	}
	return append(errs, f.checkRuns()...)
}

// checkRuns checks [runs] and each team's own runs.
func (f *Formation) checkRuns() []error {
	var errs []error
	bad := func(line int, format string, a ...any) { errs = append(errs, f.errAt(line, format, a...)) }
	runs := func(r Runs, label string, at int) {
		if !IsRepo(r.Repo) {
			bad(at, "%s repo %q is not owner/name", label, r.Repo)
		}
		if strings.Contains(r.Dir, "..") || strings.HasPrefix(r.Dir, "/") {
			bad(at, "%s dir %q is not a folder inside the repo", label, r.Dir)
		}
	}
	if r := f.Runs; r != nil {
		runs(*r, "[runs]", f.line("runs"))
		for _, why := range tierFaults(r.Tiers) {
			bad(f.line("runs.tiers"), "[runs] tiers: %s", why)
		}
	}
	for _, name := range sortedKeys(f.Teams) {
		r := f.Teams[name].Runs
		if r == nil {
			continue
		}
		// One form for a team's run logs, inside its own table: a
		// [teams.<team>.runs] header is refused, as it was when RemoveTeam
		// took a team's table only up to the next header.
		if t := f.table("teams", name, "runs"); t != nil && t.Header {
			bad(t.Line, "team %s: write its run logs in [teams.%s] as runs = { repo = %q, dir = %q }, so the team's table holds them", name, name, r.Repo, r.Folder())
			continue
		}
		at := f.line("teams." + name)
		runs(*r, "team "+name+": runs", at)
		if len(r.Tiers) > 0 {
			bad(at, "team %s: runs tiers is not read: a train proves the project's tree, so list its tiers in [runs]", name)
		}
	}
	return errs
}

// tierKey is a tier as [runs] tiers lists it: its key on a train's line, and
// the word that may stand for its seconds.
var tierKey = regexp.MustCompile(`^[a-z][a-z0-9-]*(=[a-z]+)?$`)

// lineFacts are the keys of a train's line that are no tier.
func lineFacts() []string { return []string{"on", "start", "end", "bin", "load"} }

// tierFaults is what is wrong with tiers, a line each: one that is no key or
// key=word, one that is a fact of the line and no tier, and one listed twice.
func tierFaults(tiers []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range tiers {
		key, _, _ := strings.Cut(t, "=")
		switch {
		case !tierKey.MatchString(t):
			out = append(out, fmt.Sprintf("%q is not a tier's key, such as race, or key=word, such as vuln=reused", t))
		case slices.Contains(lineFacts(), key):
			out = append(out, fmt.Sprintf("%s is a fact of the train's line and no tier", key))
		case seen[key]:
			out = append(out, key+" is listed twice")
		}
		seen[key] = true
	}
	return out
}

// hasRole is whether some agent has role, or a kind, a block or a file in
// kinds/, is called it.
func (f *Formation) hasRole(role string) bool {
	for _, a := range f.Agents {
		if a.Role == role {
			return true
		}
	}
	for _, k := range slices.Concat(f.Kinds, f.filed) {
		if k.Name == role {
			return true
		}
	}
	return false
}

// MatchPath is whether p, a path relative to the repo, matches pattern,
// where ** is any number of folders and * any part of one name: the
// gate's.
func MatchPath(pattern, p string) bool { return gaterule.MatchPath(pattern, p) }
