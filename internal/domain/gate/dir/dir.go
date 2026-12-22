// Package dir says which directory each simple command of a Bash line runs in, relative to the
// hook's cwd: git's -C and the cd before a command move it. The gate checks the repo of
// the hook's cwd, so `git -C../other push` was held against the wrong repo.
//
// The line is read by go-shell's shell/bash, as the gate reads it, and not through
// gate.Commands, which takes git's -C out with its other globals. gate.Read gives the simple
// commands in order and flat: it does not say whether a cd and the command after it are joined
// by && or ;, or whether the cd ran in a subshell. So each command says the directory it runs in
// when every cd before it took effect (Dir), and every other directory it may run in when one
// did not (Maybe): a cd after ;, one that failed, or one in a subshell. A caller that guards
// checks them all, and a directory it cannot read is said (Unknown), never taken as the cwd (R9).
package dir

import (
	"fmt"
	"path"
	"slices"
	"strings"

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
	// Dir is the directory the command runs in when every cd before it took effect, then its own
	// git -C, each relative to the one before it; "" is the hook's cwd. A path git or cd is
	// given whole (/srv/x) is kept whole.
	Dir string
	// Maybe are the other directories it may run in, had a cd before it not taken effect, ""
	// among them for the cwd; nil when no cd came before it.
	Maybe []string
	// Unknown is why the directory can't be read, "" when it can: a cd or -C to a word the shell
	// expands, cd with no directory or to -, popd, or a repo that is not the directory's: git's
	// --git-dir or --work-tree, GIT_DIR and its like, or env's -C (elsewhere.go).
	Unknown string
}

// A step is one move of the directory: a path, or why it can't be read.
type step struct {
	to, unknown string
}

// Of says where each simple command of line runs, in the order the line runs them. A line the
// gate's reader can't read is gate.ErrUnparsed, with no command.
func Of(line string) ([]Command, error) {
	cmds, err := gate.Read(line)
	if err != nil {
		return nil, err
	}
	var cds []step
	aside := setAside(cmds)
	out := make([]Command, 0, len(cmds))
	for _, c := range cmds {
		w := gate.Named(c.Words)
		if len(w) == 0 {
			continue
		}
		cmd := Command{Words: w}
		switch path.Base(w[0]) {
		case "cd", "pushd":
			cmd.Dir, cmd.Maybe, cmd.Unknown = where(cds, nil)
			cds = append(cds, cdStep(w))
		case "popd":
			cmd.Dir, cmd.Maybe, cmd.Unknown = where(cds, nil)
			cds = append(cds, step{unknown: "popd goes back to a directory the line does not name"})
		case "git":
			own, unknown := gitSteps(w)
			cmd.Dir, cmd.Maybe, cmd.Unknown = where(cds, own)
			if cmd.Unknown == "" {
				cmd.Unknown = unknown
			}
			if cmd.Unknown == "" {
				cmd.Unknown = aside
			}
		default:
			cmd.Dir, cmd.Maybe, cmd.Unknown = where(cds, nil)
		}
		out = append(out, cmd)
	}
	return out, nil
}

// where is the directory after cds, every one taken, then own, which always is, and the others
// had any subset of cds not been taken.
func where(cds, own []step) (dir string, maybe []string, unknown string) {
	if len(cds) > MaxCd {
		return "", nil, fmt.Sprintf("more than %d cd's come before it", MaxCd)
	}
	for _, s := range slices.Concat(cds, own) {
		if s.unknown != "" {
			return "", nil, s.unknown
		}
	}
	all := 1<<len(cds) - 1
	dir = walk(cds, own, all)
	for taken := range all {
		if d := walk(cds, own, taken); d != dir && !slices.Contains(maybe, d) {
			maybe = append(maybe, d)
		}
	}
	slices.Sort(maybe)
	return dir, maybe, ""
}

// walk is the directory after the cds whose bit is set in taken, then own.
func walk(cds, own []step, taken int) string {
	d := ""
	for i, s := range cds {
		if taken&(1<<i) != 0 {
			d = Join(d, s.to)
		}
	}
	for _, s := range own {
		d = gitJoin(d, s.to)
	}
	return d
}

// Join is to taken from d, as cd and git -C take it: a whole path replaces d.
// A path on a drive keeps it, C:/../b is C:/b. One that climbs from there
// above the drive is Above it, /../b: Git Bash's cd goes on in its own root,
// and git's -C stays on the drive, so it is read as neither.
func Join(d, to string) string {
	switch {
	case to == "":
		return d
	case OnDrive(to):
		return to[:2] + path.Clean("/"+slashed(to[3:]))
	case path.IsAbs(to):
		return path.Clean(to)
	case Above(d):
		return d + "/" + to
	case OnDrive(d):
		j := path.Join(slashed(d[3:]), slashed(to))
		if Above("/" + j) {
			return "/" + j
		}
		return d[:2] + path.Join("/", j)
	}
	if j := path.Join(d, to); j != "." {
		return j
	}
	return ""
}

// gitJoin is Join for git's -C, whose .. from Git Bash's /c/a stays on the
// drive where cd's leaves it: one that climbs above /c is Above it. Where /c
// is a folder as any, that is the same folder by another name.
func gitJoin(d, to string) string {
	j := Join(d, to)
	if len(d) > 1 && d[0] == '/' && letter(d[1]) && (len(d) == 2 || d[2] == '/') && !path.IsAbs(to) && !OnDrive(to) &&
		j != d[:2] && !strings.HasPrefix(j, d[:2]+"/") {
		return "/.." + j
	}
	return j
}

// Above is whether p climbed above its drive (Join): never cleaned, so a
// later step can't bring it back to a folder that is another.
func Above(p string) bool { return p == "/.." || strings.HasPrefix(p, "/../") }

// slashed is p with each \ of Windows written /.
func slashed(p string) string { return strings.ReplaceAll(p, `\`, "/") }

func letter(b byte) bool { return b|0x20 >= 'a' && b|0x20 <= 'z' }

// OnDrive is whether p is whole by its drive, C:/repo or C:\repo, as git and Git Bash's cd take
// it on Windows.
func OnDrive(p string) bool {
	return len(p) > 2 && p[1] == ':' && (p[2] == '/' || p[2] == '\\') && letter(p[0])
}

// cdStep is the move cd or pushd makes: its one directory, its -L, -P, -e and -@ options passed
// over.
func cdStep(w []string) step {
	var args []string
	for i, a := range w[1:] {
		if a == "--" {
			args = append(args, w[i+2:]...)
			break
		}
		if len(a) > 1 && strings.HasPrefix(a, "-") {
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
	return step{to: args[0]}
}

// gitSteps are git's -C options, in order, before its subcommand: git takes each relative to the
// one before it. --git-dir and --work-tree name the repo apart from the directory, so with
// either the repo is unknown here.
func gitSteps(w []string) (own []step, unknown string) {
	for i := 1; i < len(w) && strings.HasPrefix(w[i], "-"); i++ {
		a := w[i]
		switch {
		case a == "-C" && i+1 < len(w):
			i++
			if !plain(w[i]) {
				return nil, fmt.Sprintf("git -C %s is a word the shell expands", w[i])
			}
			own = append(own, step{to: w[i]})
		case a == "--git-dir" || a == "--work-tree" || strings.HasPrefix(a, "--git-dir=") || strings.HasPrefix(a, "--work-tree="):
			name, _, _ := strings.Cut(a, "=")
			return nil, "git " + name + " names a repo apart from the directory"
		case a == "-c" || a == "--namespace" || a == "--config-env":
			i++
		}
	}
	return own, ""
}

// plain is whether w is a path as written: nothing in it the shell expands.
func plain(w string) bool {
	return !strings.ContainsAny(w, "$`*?[{") && !strings.HasPrefix(w, "~")
}
