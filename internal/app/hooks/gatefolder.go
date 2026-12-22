package hooks

// Where each gated command of a line runs, and the gate's answer for each
// there: a line's cd and git -C move a command off the session's folder
// (domain/gate/dir), and the repo, what a push carries, its default branch
// and its proofs are all that folder's.

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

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
	cmds, err := dir.Of(in.Command)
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
		h := heldCommand{rule: patterns[i], words: words, dir: folderAt(in.Cwd, c.Dir), unread: c.Unknown}
		if h.unread == "" && c.Dir != "" && !rooted(c.Dir) && !rooted(in.Cwd) {
			h.unread = "the call names no folder for " + c.Dir + " to start from"
		}
		if h.unread == "" {
			h.unread = unplaced(in.Cwd, c.Dir, filepath.Separator)
		}
		out = append(out, h)
		if certain || h.unread != "" {
			continue
		}
		for _, to := range c.Maybe {
			h.dir, h.maybe, h.unread = folderAt(in.Cwd, to), true, unplaced(in.Cwd, to, filepath.Separator)
			out = append(out, h)
		}
	}
	return out
}

// folderAt is the folder to, as a line names it, from cwd: "" is cwd itself,
// and Git Bash's /c/repo is the system's C:/repo.
func folderAt(cwd, to string) string { return folderFrom(cwd, to, filepath.Separator) }

// folderFrom is folderAt on a system whose separator is sep.
func folderFrom(cwd, to string, sep rune) string {
	to = systemDir(to, sep)
	switch {
	case to == "":
		return cwd
	case dir.Above(to) && sep == '/': // no drive to climb above: a folder as any
		return path.Clean(to)
	case rooted(to) || dir.OnDrive(to):
		return to
	case dir.OnDrive(cwd):
		return dir.Join(cwd, to)
	}
	return filepath.Join(cwd, to)
}

// rooted is whether p starts at a root, as this system writes one or as
// Bash does on every system.
func rooted(p string) bool { return path.IsAbs(p) || filepath.IsAbs(p) }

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

// judge is the gate's answer to one command: the phase's, then the landing
// rule's, each read in the command's folder. A folder that can't be read
// refuses wherever the answer hangs on which repo it is (R9): where the
// phase lets every repo through and no landing needs a verdict, it does not.
func judge(c heldCommand, g guard.GateInput, in spec.Event, f *formation.Formation, allow []string, d Deps) verdict {
	g.Rule, g.Words = c.rule, c.words
	limits := g.Phase.Configured && g.Phase.Err == nil && !g.Phase.RepoAllowed("")
	strict := f.Gate != nil && f.Gate.LandRequires == formation.LandVerdict
	switch {
	case c.unread != "" && (limits || strict):
		return unreadFolder("the folder this command runs in can't be read: " + c.unread)
	case c.maybe && !limits && !strict:
		return verdict{} // nothing refuses here, and the folder it runs in was judged
	}
	own := filepath.Clean(c.dir) == filepath.Clean(in.Cwd)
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
