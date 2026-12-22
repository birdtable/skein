package hooks

// Where each push of a gated line runs, and the gate's answer for each
// there: a line's cd and git -C move a push off the session's folder
// (domain/gate/dir), and the repo, what the push carries, its default
// branch and its proofs are all that folder's.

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

// A heldPush is one gated command and a folder it may run in.
type heldPush struct {
	rule  string
	words []string
	dir   string
	// named is that dir is a folder the line names, not the session's.
	named bool
	// unread is why the line's folder can't be read, "" when it can.
	unread string
}

// heldPushes are what the gate judges of in's line, whose first gated command
// is words, held by rule: every push in each folder it may run in, and the
// gated command in the session's folder where it is no push, or no push was
// read.
func heldPushes(in spec.Event, patterns []string, rule string, words []string) []heldPush {
	own := heldPush{rule: rule, words: words, dir: in.Cwd}
	cmds, err := dir.Of(in.Command)
	if err != nil {
		return []heldPush{own}
	}
	certain := chained(in.Command, cmds)
	var out []heldPush
	for _, c := range cmds {
		push := pushWords(c.Words)
		if push == nil {
			continue
		}
		i := slices.IndexFunc(patterns, func(p string) bool { return gate.Match(p, push) })
		if i < 0 {
			continue
		}
		t := heldPush{rule: patterns[i], words: push, dir: in.Cwd, unread: c.Unknown}
		if c.Unknown != "" {
			out = append(out, t)
			continue
		}
		dirs := []string{c.Dir}
		if !certain {
			dirs = append(dirs, c.Maybe...)
		}
		for _, to := range dirs {
			t.dir, t.named = in.Cwd, to != ""
			switch {
			case path.IsAbs(to) || filepath.IsAbs(to):
				t.dir = to
			case to != "":
				t.dir = filepath.Join(in.Cwd, to)
			}
			out = append(out, t)
		}
	}
	if len(out) == 0 || pushWords(words) == nil {
		out = append([]heldPush{own}, out...)
	}
	return out
}

// pushWords is `git push` and what follows it, git's global options taken
// off, and nil for any other command.
func pushWords(words []string) []string {
	if len(words) < 2 || path.Base(words[0]) != "git" {
		return nil
	}
	i := 1
	for i < len(words) && strings.HasPrefix(words[i], "-") {
		switch words[i] {
		case "-C", "-c", "--git-dir", "--work-tree", "--namespace", "--config-env":
			i++
		}
		i++
	}
	if i >= len(words) || words[i] != "push" {
		return nil
	}
	return append([]string{"git"}, words[i:]...)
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

// judge is the gate's answer to one target: the phase's, then the landing
// rule's, each read in the target's folder. A folder that can't be read
// refuses wherever the answer hangs on which repo it is (R9).
func judge(t heldPush, g guard.GateInput, in spec.Event, f *formation.Formation, allow []string, d Deps) verdict {
	g.Rule, g.Words = t.rule, t.words
	// Whether the phase lets a repo skein can't name through: only where it
	// lets every repo through does the folder not decide.
	matters := g.Phase.Configured && !g.Phase.RepoAllowed("")
	strict := f.Gate != nil && f.Gate.LandRequires == formation.LandVerdict
	if t.unread != "" && (matters || strict) {
		return verdict{deny: true, held: true, reason: fmt.Sprintf("skein gate: the folder this push runs in can't be read (%s), so it is held: push from a path the line writes out", t.unread)}
	}
	in.Cwd = t.dir
	if g.Phase.Configured && g.Phase.Err == nil {
		if err := readPush(&g, in, f, allow, d); err != nil && t.named && matters {
			return verdict{deny: true, held: true, reason: fmt.Sprintf("skein gate: the repo of %s, the folder this push runs in, can't be read, so it is held: %v", t.dir, err)}
		}
	}
	v := verdictOf(guard.Gate(g))
	if v.deny {
		return v
	}
	l := landVerdict(in, g.Words, f, allow, d)
	if l.reason == "" {
		return v
	}
	if v.reason != "" {
		l.reason = v.reason + "; " + l.reason
	}
	l.held = true
	return l
}
