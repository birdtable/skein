package guard

// The landing rule: a push that lands a tree on the default branch
// that no E2E proof names is recorded, and with [gate] land_requires =
// "verdict" it is held, naming the nearest commit that has one. A verdict
// that is present and not green (a skipped tier) is none, and what could
// not be read is no verdict, said. A push carrying only [gate]
// allow_paths needs none. It reads nothing: the hook reads
// the push, the default branch, the commits and the run logs, and hands
// them in as values.

import (
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/domain/gate"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// LandWalk is how many commits back from a push's tip the nearest proven
// tree is looked for.
const LandWalk = 50

// A LandInput is what the landing rule decides on, for a gated push.
type LandInput struct {
	// Strict is [gate] land_requires = "verdict": a landing with no verdict
	// is held, not only recorded.
	Strict bool
	// Unparsed is a push that names what it sends in a way the gate does
	// not read (--all, --mirror or a pattern).
	Unparsed bool
	// Default is the repo's default branch, and DefaultErr why it could not
	// be read.
	Default    string
	DefaultErr error
	// Pushes are what the push updates, in its order.
	Pushes []LandPush
	// ProofsErr are why the run logs could not be read, and Proven the
	// trees among the pushes' commits that a green E2E proof names.
	ProofsErr []string
	Proven    map[string]bool
	// AllowPaths are [rules.irreversible] allow_paths: a push carrying only these lands
	// without a verdict. Each push to the default branch carries its own
	// paths (LandPush.Carries), read only when allow_paths is set.
	AllowPaths []string
}

// A LandPush is one source and destination of a push and, for one that
// lands on the default branch, its commits back from the tip, tip first,
// or why they could not be read.
type LandPush struct {
	gate.Push
	Commits []spec.Commit
	Err     error
	// Carries are the paths this push lands past the default branch, and
	// CarriesErr why they could not be read.
	Carries    []string
	CarriesErr error
}

// Land is the landing rule's decision on in: nothing for a push that lands
// nothing on the default branch or lands a proven tree, else held (denied
// when Strict) with the words that say why. What could not be read holds
// the same way.
func Land(in LandInput) Decision {
	unread := func(why string) Decision {
		return Decision{Deny: in.Strict, Held: true, Reason: "skein gate: could not tell whether this push lands a tree with a verdict, so it " + holdWord(in.Strict) + ": " + why}
	}
	switch {
	case in.Unparsed:
		return unread("the push names what it sends in a way the gate does not read (--all, --mirror or a pattern). Push the branch by name")
	case in.DefaultErr != nil:
		return unread(in.DefaultErr.Error())
	}
	for _, p := range in.Pushes {
		if p.Dst == "" {
			return unread("the branch this push updates could not be read")
		}
		if p.Dst != in.Default || p.Src == "" {
			continue
		}
		switch {
		case p.Err != nil:
			return unread(p.Err.Error())
		case len(p.Commits) == 0:
			return unread("no commit of " + p.Src + " could be read")
		case len(in.ProofsErr) > 0:
			return unread("the run logs could not be read: " + strings.Join(in.ProofsErr, "; "))
		case in.Proven[p.Commits[0].Tree]:
			continue
		}
		if len(in.AllowPaths) > 0 {
			switch docs, why := in.docsOnly(p); {
			case docs:
				continue
			case why != "":
				return unread(why)
			}
		}
		near := ""
		for _, c := range p.Commits[1:] {
			if in.Proven[c.Tree] {
				near = c.SHA
				break
			}
		}
		return Decision{Deny: in.Strict, Held: true, Reason: noVerdict(p.Push, in.Default, p.Commits[0], near, in.Strict)}
	}
	return Decision{}
}

// docsOnly is whether the push p carries only the gate's allow_paths, as the
// phase gate reads them, and, when it cannot tell, why. A push that
// carries nothing readable is not docs only: it is held like any other.
func (in LandInput) docsOnly(p LandPush) (bool, string) {
	if p.CarriesErr != nil {
		return false, "could not read what this push carries: " + p.CarriesErr.Error()
	}
	if len(p.Carries) == 0 {
		return false, ""
	}
	for _, c := range p.Carries {
		if !anyMatch(in.AllowPaths, c) {
			return false, ""
		}
	}
	return true, ""
}

func holdWord(strict bool) string {
	if strict {
		return "is held"
	}
	return "goes through, recorded"
}

// noVerdict is the words for a landing with no verdict: the tree, what it was
// looked for in, and the commit to land instead.
func noVerdict(p gate.Push, def string, c spec.Commit, near string, strict bool) string {
	hint := "No earlier commit of " + p.Src + " in the last " + fmt.Sprint(LandWalk) + " has one."
	if near != "" {
		hint = "The nearest commit with a verdict is " + shortSHA(near) + ": land that instead (git push origin " + shortSHA(near) + ":" + def + ")."
	}
	act := "It goes through, and the landing is recorded."
	if strict {
		act = "It is held: don't retry it. " + hint + " Or ask the E2E role to prove this tree."
	} else {
		act += " " + hint
	}
	return fmt.Sprintf("skein gate: this push lands tree %s (commit %s) on %s, and no E2E proof of it is in the run logs: neither a train line (tree <hash>: train on= start= end= go= ... bin=) nor a proven line (proven <ticket> at <sha> — tree <hash>: ...), the lines skein proven reads (a skipped or failed run is none). %s",
		shortSHA(c.Tree), shortSHA(c.SHA), def, act)
}

// shortSHA is a sha or a tree as the words name it: twelve characters.
func shortSHA(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}
