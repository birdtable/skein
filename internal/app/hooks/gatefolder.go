package hooks

// Where each gated command of a line runs, and the gate's answer for each
// there: a line's cd and git -C move a command off the session's folder
// (domain/gate/dir), and the repo, what a push carries, its default branch
// and its proofs are all that folder's.

import (
	"cmp"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/go-shell/shell"
	"github.com/birdtable/skein/internal/domain/gate"
	"github.com/birdtable/skein/internal/domain/gate/dir"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A heldCommand is one gated command of a line and a folder it may run in.
type heldCommand struct {
	rule  string
	words []string
	dir   string
	// maybe is that it runs in dir only where a cd before it did not take
	// effect.
	maybe bool
	// unread is why its folder can't be read, "" when it can.
	unread string
}

// heldCommands are what the gate judges of in's line, which g says it holds:
// each command a pattern gates, in each folder it may run in. A line that
// can't be read as a shell reads it is one command, in a folder not known.
func heldCommands(in spec.Event, patterns []string, g guard.GateInput) []heldCommand {
	cmds, err := dir.Of(shell.LocalSystem(), in.Cwd, in.Command)
	if err != nil {
		return []heldCommand{{rule: g.Rule, words: g.Words, dir: in.Cwd, unread: err.Error()}}
	}
	certain := chained(in.Command, cmds)
	var out []heldCommand
	for _, c := range cmds {
		words := gate.Words(c.Words)
		i := slices.IndexFunc(patterns, func(p string) bool { return gate.Match(p, words) })
		if i < 0 {
			continue
		}
		h := heldCommand{rule: patterns[i], words: words, dir: cmp.Or(c.Dir, in.Cwd), unread: cmp.Or(c.Unknown, c.Unplaced)}
		out = append(out, h)
		if certain || h.unread != "" {
			continue
		}
		for _, to := range c.Maybe {
			h.dir, h.maybe, h.unread = cmp.Or(to.Dir, in.Cwd), true, to.Unplaced
			out = append(out, h)
		}
	}
	return out
}

// sameFolder is whether a and b are one folder, by the disk: the text can't
// say it past a link, a .., another letter case or a short name. Not known
// is no.
func (d Deps) sameFolder(a, b string) bool {
	return a == b || d.SameFolder != nil && d.SameFolder(a, b) == spec.Yes
}

// there is whether dir can be read. With no reader of the disk it is the
// next read's to say.
func (d Deps) there(dir string) bool {
	return d.SameFolder == nil || d.SameFolder(dir, dir) == spec.Yes
}

var (
	leadingCds = regexp.MustCompile("^\\s*(?:(?:cd|pushd)\\s+(?:[^\\s;&|()<>'\"`$\\\\]+|\"[^\"`$\\\\]*\"|'[^']*')\\s*&&\\s*)*")
	redirects  = regexp.MustCompile(`\d*>&\d*|&>`)
)

// chained is whether every cd of line took effect wherever a later command
// of it runs: the line opens with them, each joined by &&, and nothing
// after them runs on a failure or whatever happened before. Any other line
// is held in every folder it may run in.
func chained(line string, cmds []dir.Command) bool {
	cds := 0
	for _, c := range cmds {
		if b := path.Base(c.Words[0]); b == "cd" || b == "pushd" {
			cds++
		}
	}
	lead := leadingCds.FindString(line)
	if strings.Count(lead, "&&") != cds {
		return false
	}
	rest := strings.ReplaceAll(redirects.ReplaceAllString(line[len(lead):], ""), "&&", "")
	return !strings.ContainsAny(rest, ";&\n") && !strings.Contains(rest, "||")
}

// limits is whether p holds any repo, one not read among them.
func limits(p guard.HookPhase) bool { return p.Configured && !p.RepoAllowed("") }

// strict is whether a landing with no verdict is refused.
func strict(f *formation.Formation) bool {
	return f.Gate != nil && f.Gate.LandRequires == formation.LandVerdict
}

// unreadLine refuses a line that can't be read. The reader's own reason is left out: it may quote
// the line, and the reason is recorded.
func unreadLine() verdict {
	return verdict{deny: true, held: true, reason: "skein gate: this line can't be read, so the gate can't tell what it runs. So it is held: close every quote and bracket, put a long text or a script in a file and pass or run the file, and write a push alone, as git -C <path> push <remote> <branch>"}
}

// unreadProgram refuses a push whose program, or a word a shell is given, is one the shell expands.
func unreadProgram(word string) verdict {
	return verdict{deny: true, held: true, reason: fmt.Sprintf("skein gate: this line may push, and the gate can't read %q, which the shell expands. So it is held: write the push out, as git -C <path> push <remote> <branch>", word)}
}

// commandInValue refuses a command rule gates that stands in the text of the variable name, or that
// text where it can't be read.
func commandInValue(rule, name string) verdict {
	if rule == gate.UnreadText {
		return verdict{deny: true, held: true, reason: fmt.Sprintf("skein gate: this line runs the text of $%s as a command, and the gate can't read that text. So it is held: write the command itself on the line, a push as git -C <path> push <remote> <branch>", name)}
	}
	return verdict{deny: true, held: true, reason: fmt.Sprintf("skein gate: this line runs the text of $%s as a command, and %q gates it. So it is held: write the command itself on the line, a push as git -C <path> push <remote> <branch>", name, rule)}
}

// judge is the gate's answer to one command: the phase's, then the landing
// rule's, each read in the command's folder. A folder that can't be read
// refuses wherever the answer hangs on which repo it is (R9): where the
// phase lets every repo through and no landing needs a verdict, it does not.
func judge(c heldCommand, g guard.GateInput, in spec.Event, f *formation.Formation, allow []string, d Deps) verdict {
	g.Rule, g.Words = c.rule, c.words
	limits, strict := g.Phase.Err == nil && limits(g.Phase), strict(f)
	switch {
	case c.unread != "" && (limits || strict):
		return unreadFolder("the folder this command runs in can't be read: " + c.unread)
	case c.maybe && !limits && !strict:
		return verdict{} // nothing refuses here, and the folder it runs in was judged
	}
	own := d.sameFolder(c.dir, in.Cwd)
	if !own && (limits || strict) && !d.there(c.dir) {
		return unreadFolder(c.dir + ", a folder this command may run in, can't be read")
	}
	in.Cwd = c.dir
	if g.Phase.Configured && g.Phase.Err == nil {
		if err := readPush(&g, in, f, allow, d); err != nil && !own && limits {
			return unreadFolder(fmt.Sprintf("the repo of %s, a folder this command may run in, can't be read: %v", c.dir, err))
		}
	}
	v := verdictOf(guard.Gate(g))
	if !v.deny {
		v = landed(v, landVerdict(in, g.Words, f, allow, d))
	}
	if v.deny && c.maybe {
		v.reason += fmt.Sprintf(" It was judged in %s too, where it runs if a cd before it did not take effect: name the folder with git -C <path> push", c.dir)
	}
	return v
}

// unreadFolder refuses a command whose folder, or its repo, was not read.
func unreadFolder(why string) verdict {
	return verdict{deny: true, held: true, reason: "skein gate: " + why + ". So it is held: write the folder's whole path in the line, as git -C <path> push"}
}

// landed is v, the phase's answer, with l, the landing rule's, where that
// one has words.
func landed(v, l verdict) verdict {
	if l.reason == "" {
		return v
	}
	if v.reason != "" {
		l.reason = v.reason + "; " + l.reason
	}
	l.held = true
	return l
}
