// Package dir says which directory each simple command of a Bash line runs in: git's -C and the cd
// before a command move it off the hook's cwd, and go-shell's shell.StepPath places each step.
// The gate judges a command by the repo it runs in, which need not be the cwd's.
//
// The line is read as the gate reads it (gate.Read), and not through gate.Commands, which takes
// git's -C out with its other globals. gate.Read gives the simple commands in order and flat: it
// does not say whether a cd and the command after it are joined by && or ;, or whether the cd ran
// in a subshell. So each command says the directory it runs in when every cd before it took effect
// (Dir), and every other directory it may run in when one did not (Maybe): a cd after ;, one that
// failed, or one in a subshell. A caller that guards checks them all, and a directory it cannot
// read is said (Unknown, Unplaced), never taken as the cwd (R9).
package dir

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/birdtable/go-shell/shell"
	"github.com/birdtable/skein/internal/domain/gate"
)

// MaxCd is the most cd's before one command that are followed: each may or may not have taken
// effect, so Maybe holds up to 2^MaxCd directories. Past it the directory is Unknown.
const MaxCd = 6

// A Command is one simple command of a line and where it runs.
type Command struct {
	// Words are the command's words as bash.Commands gives them: wrappers and assignments taken
	// off, git's global options left in, the program named as gate.Named names it.
	Words []string
	// Place is where the command runs when every cd before it took effect, then its own git -C,
	// each relative to the one before it; the cwd as it was given where nothing moves it.
	Place
	// Maybe are the other places it may run in, had a cd before it not taken effect, the cwd among
	// them; nil when no cd came before it.
	Maybe []Place
	// Unknown is why the directory can't be read, "" when it can: a cd or -C to a word the shell
	// expands, cd with no directory or to -, popd, or a repo that is not the directory's: git's
	// --git-dir or --work-tree, GIT_DIR and its like, or env's -C (elsewhere.go).
	Unknown string
	// Folder is that Place and Maybe are the folder git starts in, though Unknown may say the repo
	// is not the one there.
	Folder bool
	// Told are the repos git may be told by name, from where the command runs: its own --git-dir,
	// else its own GIT_DIR, else every GIT_DIR the line sets. Own is that the command names one
	// itself, so git does not look for the folder's.
	Told []Place
	Own  bool
}

// A Place is one folder, as the system names it.
type Place struct {
	// Dir is the folder's whole path, a .. kept where only the disk says what it goes up from, so
	// two Dirs that differ may be one folder. "" where Unplaced says why.
	Dir string
	// Unplaced is the folder as the line names it and why the text does not place it, "" when it
	// does: one only Git Bash's mounts place (shell.ErrUnplaced), one above where a link leads, an
	// entry of the shell's stack as pushd +1 names it, or one with no cwd to start from.
	Unplaced string
}

// A step is one move of the directory: a path, or why it can't be read.
type step struct {
	to, unknown string
	// git is git's own -C, and physical cd -P: both go up from where a link leads. A plain cd goes
	// up the path as it is written.
	git, physical bool
}

// Of says where each simple command of line, given in cwd on sys, runs, in the order the line runs
// them. A line the gate's reader can't read is gate.ErrUnparsed, with no command.
func Of(sys shell.System, cwd, line string) ([]Command, error) {
	said, err := gate.Said(line)
	if err != nil {
		return nil, err
	}
	cmds := said.Commands
	var cds []step
	from := startAt(sys, cwd)
	aside := setAside(said)
	physical, named := cdAside(said)
	adrift := "" // why a cd before may not have gone where its text says
	lineDirs, wrapped := lineGitDirs(said), wrapperMoves(cmds)
	out := make([]Command, 0, len(cmds))
	for _, c := range cmds {
		w := gate.Named(c.Words)
		if len(w) == 0 {
			continue
		}
		cmd := Command{Words: w}
		var own []step
		unknown, next, repo, folder := "", step{}, "", true
		git := path.Base(w[0]) == "git" || gate.MayPush(w)
		switch base := path.Base(w[0]); {
		case base == "cd", base == "pushd":
			next = cdStep(w)
		case base == "popd":
			next = step{unknown: "popd goes back to a directory the line does not name"}
		case git:
			var apart string
			own, apart, repo, unknown = gitSteps(w)
			folder = unknown == ""
			switch {
			case apart != "":
				unknown = "git " + apart + " names a repo apart from the directory"
			case unknown == "":
				unknown = aside
			}
		}
		cmd.Place, cmd.Maybe, cmd.Unknown = where(from, cds, own)
		cmd.Folder = folder && !wrapped && cmd.Unknown == ""
		if cmd.Folder && git {
			cmd.Told, cmd.Own = told(from, cds, own, c, repo, lineDirs)
		}
		cmd.Unknown = cmp.Or(cmd.Unknown, unknown, adrift)
		if next != (step{}) {
			adrift = cmp.Or(adrift, physical)
			if shell.Relative(sys, next.to) { // CDPATH does not reach a path from a root
				adrift = cmp.Or(adrift, named)
			}
			cds = append(cds, next)
		}
		out = append(out, cmd)
	}
	return out, nil
}

// where is the place after cds, every one taken, then own, which always is, and the others had any
// subset of cds not been taken.
func where(from spot, cds, own []step) (place Place, maybe []Place, unknown string) {
	if len(cds) > MaxCd {
		return Place{}, nil, fmt.Sprintf("more than %d cd's come before it", MaxCd)
	}
	for _, s := range slices.Concat(cds, own) {
		if s.unknown != "" {
			return Place{}, nil, s.unknown
		}
	}
	all := 1<<len(cds) - 1
	place = from.walk(cds, own, all)
	for taken := range all {
		if p := from.walk(cds, own, taken); p != place && !slices.Contains(maybe, p) {
			maybe = append(maybe, p)
		}
	}
	return place, maybe, ""
}

// A spot is a place as the steps of a line move it.
type spot struct {
	Place
	sys shell.System
	// from is what a relative step starts from, "" where nothing is placed.
	from string
	// linked is that cd -P came here, so the folder above is the one above where a link leads.
	linked bool
}

// startAt is where a line given in cwd starts: cwd as it was given, and what a step goes on from.
func startAt(sys shell.System, cwd string) spot {
	at := spot{Dir: cwd, sys: sys}
	if way, err := shell.ShellPath(sys, cwd); err == nil && path.IsAbs(way) {
		at.from = way
	}
	return at
}

// walk is the place after the cds whose bit is set in taken, then own.
func (at spot) walk(cds, own []step, taken int) Place {
	for i, s := range cds {
		if taken&(1<<i) != 0 {
			at = at.move(s)
		}
	}
	for _, s := range own {
		at = at.move(s)
	}
	return at.Place
}

// move is the spot after s. The text places it (shell.StepPath), and where it does not, no
// relative step after it is placed either.
func (at spot) move(s step) spot {
	if s.to == "" {
		return at
	}
	relative := shell.Relative(at.sys, s.to)
	at.linked = s.physical || relative && at.linked
	kind, from := shell.StepCD, at.from
	switch {
	case at.linked: // what stands before a .. may be a link the line has gone through
		kind = shell.StepCDPhysical
	case s.git:
		kind = shell.StepGitC
	}
	if !relative { // it starts from no folder, so one not placed before it is no matter
		from = s.to
	}
	switch dir, err := shell.StepPath(at.sys, kind, from, s.to); {
	case relative && at.Unplaced != "":
		name, why, _ := strings.Cut(at.Unplaced, ", ")
		return at.unplaced(name+"/"+s.to, why)
	case relative && at.from == "":
		return at.unplaced(s.to, "which has no folder to start from")
	case err != nil:
		return at.unplaced(s.to, at.why(s.to))
	default:
		at.Place, at.from = Place{Dir: dir}, dir
	}
	return at
}

// why is why the text does not place to, a step's word from at.
func (at spot) why(to string) string {
	if _, err := shell.SystemPath(at.sys, at.from, to); err != nil {
		return "a folder only Git Bash knows"
	}
	if at.linked && slices.Contains(strings.FieldsFunc(to, slash), "..") {
		return "a folder above where a link leads"
	}
	return "a folder its text alone does not give"
}

func (at spot) unplaced(name, why string) spot {
	at.Place, at.from = Place{Unplaced: name + ", " + why}, ""
	return at
}

func slash(r rune) bool { return r == '/' || r == '\\' }

// cdStep is the move cd or pushd makes: its one directory, its -L, -P, -e and -@ options passed
// over.
func cdStep(w []string) step {
	var args []string
	physical := false
	for i, a := range w[1:] {
		if a == "--" {
			args = append(args, w[i+2:]...)
			break
		}
		if len(a) > 1 && strings.HasPrefix(a, "-") {
			physical = physical || strings.Contains(a, "P")
			continue
		}
		args = append(args, a)
	}
	switch {
	case len(args) == 0:
		return step{unknown: w[0] + " with no directory goes to the home folder"}
	case args[0] == "-":
		return step{unknown: w[0] + " - goes back to a directory the line does not name"}
	case !plain(args[0]):
		return step{unknown: fmt.Sprintf("%s %s is a word the shell expands", w[0], args[0])}
	}
	return step{to: args[0], physical: physical}
}

// gitSteps are git's -C options, in order, before its subcommand: git takes each relative to the
// one before it. --git-dir and --work-tree name the repo apart from the directory: apart is the
// first of the two the command gives, and repo the last --git-dir's value.
func gitSteps(w []string) (own []step, apart, repo, unknown string) {
	for i := 1; i < len(w) && strings.HasPrefix(w[i], "-"); i++ {
		a := w[i]
		name, value, joined := strings.Cut(a, "=")
		switch {
		case a == "-C" && i+1 < len(w):
			i++
			if !plain(w[i]) {
				return nil, "", "", fmt.Sprintf("git -C %s is a word the shell expands", w[i])
			}
			own = append(own, step{to: w[i], git: true})
		case name == "--git-dir" || name == "--work-tree":
			if !joined && i+1 < len(w) {
				i++
				value = w[i]
			}
			apart = cmp.Or(apart, name)
			if name == "--git-dir" {
				repo = value
			}
		case a == "-c" || a == "--namespace" || a == "--config-env":
			i++
		}
	}
	return own, apart, repo, ""
}

// plain is whether w is a path as written: nothing in it the shell expands.
func plain(w string) bool {
	return !strings.ContainsAny(w, "$`*?[{") && !strings.HasPrefix(w, "~")
}
