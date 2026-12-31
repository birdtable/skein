package dir

// What sends git to a repo that is not the folder's stands before a command, and go-shell gives
// it as the command's Prefixes: GIT_DIR and its like, and env's or sudo's change of folder. An
// export or set -a carries the same to later commands. Which command each reaches is not
// followed (a function's call passes its own on to the body): any of them on the line makes the
// repo of every git command unknown.

import (
	"cmp"
	"slices"
	"strings"

	"github.com/birdtable/go-shell/shell/bash"
	"github.com/birdtable/skein/internal/domain/gate"
)

// setAside is why the git commands of the line said run on a repo apart from their
// directory, "" when nothing on the line says so.
func setAside(said bash.Line) string {
	if exportsAll(said) {
		return "set -a hands every variable set to later commands"
	}
	for _, c := range said.Commands {
		for _, p := range c.Prefixes {
			if why := prefixSetsAside(p); why != "" {
				return why
			}
		}
		if why := commandSetsAside(c.Words); why != "" {
			return why
		}
	}
	return ""
}

// exportsAll is whether the line said hands every variable it sets to later commands.
func exportsAll(said bash.Line) bool { return turnsOn(said, "a", "allexport") }

// wrapperMoves is whether a wrapper before a command of cmds, or a find, may run it in another
// folder.
func wrapperMoves(cmds []bash.Command) bool {
	return slices.ContainsFunc(cmds, func(c bash.Command) bool {
		return gate.MovesGit(c.Words) || slices.ContainsFunc(c.Prefixes, func(p bash.Prefix) bool {
			return p.Kind != bash.Assignment && prefixSetsAside(p) != ""
		})
	})
}

// prefixSetsAside is setAside for one assignment or wrapper before a command. An assignment's value
// the shell expands is no matter: the name alone moves the repo. A wrapper's word may split into
// more, a wrapper that moves the folder among them.
func prefixSetsAside(p bash.Prefix) string {
	if p.Kind == bash.Assignment {
		return nameSetsAside(p.Words[0])
	}
	// the option that changes the folder, and the short options that take a value
	var short byte
	var valued string
	name := gate.Program(p.Words[0])
	switch name {
	case "env":
		short, valued = 'C', "uCS"
	case "sudo":
		short, valued = 'D', "ughpCDRrtTU"
	}
	moved := name + " runs the command in another folder"
	for _, w := range p.Words[1:] {
		switch {
		case valued == "":
		case w == "--chdir" || strings.HasPrefix(w, "--chdir="):
			return moved
		case strings.HasPrefix(w, "--") || !strings.HasPrefix(w, "-"):
		default:
			// joined to its folder or after flags, as -iC: the first option that takes a value
			// takes the rest of the word as it.
			if at := strings.IndexAny(w[1:], valued); at >= 0 && w[1+at] == short {
				return moved
			}
		}
	}
	if !p.Literal {
		return name + " is given words the shell expands"
	}
	return ""
}

// commandSetsAside is setAside for a command that changes what later ones are given: export and
// its like of a repo's variable; and for a find that runs git where it finds.
func commandSetsAside(words []string) string {
	if len(words) == 0 {
		return ""
	}
	if why := readerSetsAside(words); why != "" {
		return why
	}
	switch words[0] {
	case "export", "declare", "typeset", "readonly", "local", "nameref":
		for _, w := range words[1:] {
			if why := nameSetsAside(w); why != "" {
				return why
			}
		}
	}
	if gate.MovesGit(words) {
		return "find runs the command in the folder of what it finds"
	}
	return ""
}

// readerSetsAside is commandSetsAside for what reads a script. A shell the line names by a word the
// shell expands ($x/bash -c, which go-shell gives beside its script's commands) may be another
// program too, or one behind a wrapper that moves the folder.
func readerSetsAside(words []string) string {
	reads, _ := gate.Shell(words)
	if own := gate.Program(words[0]); own == "eval" || own == "trap" {
		reads = words[0]
	}
	if reads != "" && !plain(reads) {
		return reads + ", which reads a script, is named by a word the shell expands"
	}
	return ""
}

// nameSetsAside is why an assignment, or a name alone, moves git's repo. Windows knows a variable
// by its name in any case. A name the shell expands may be any.
func nameSetsAside(word string) string {
	name, _, _ := strings.Cut(word, "=")
	name = strings.TrimSuffix(name, "+")
	switch strings.ToUpper(name) {
	case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR":
		return name + " names a repo apart from the directory"
	}
	if strings.ContainsAny(name, "$`") {
		return "a variable's name is one the shell expands"
	}
	return ""
}

// gitDir is the repo word, an assignment or a name, gives GIT_DIR, "" when it gives none. Windows
// knows a variable by its name in any case.
func gitDir(word string) string {
	name, value, _ := strings.Cut(word, "=")
	if !strings.EqualFold(name, "GIT_DIR") {
		return ""
	}
	return value
}

// prefixGitDir is the GIT_DIR a command's prefixes give it, the last one, "" when none does.
func prefixGitDir(prefixes []bash.Prefix) string {
	last := ""
	for _, p := range prefixes {
		if p.Kind == bash.Assignment {
			last = cmp.Or(gitDir(p.Words[0]), last)
		}
	}
	return last
}

// declares are the builtins that may hand a variable to later commands.
var declares = []string{"export", "declare", "typeset", "readonly", "local"} //nolint:gochecknoglobals // read only

// lineGitDirs are every GIT_DIR the line said sets for a command: before it, by export and its
// like, or by itself where the line exports it apart from that.
func lineGitDirs(said bash.Line) []string {
	var out []string
	exported := exportsAll(said)
	for _, c := range said.Commands {
		exported = exported || len(c.Words) > 0 && slices.Contains(declares, c.Words[0]) &&
			slices.ContainsFunc(c.Words[1:], func(w string) bool { return strings.EqualFold(w, "GIT_DIR") })
	}
	add := func(values ...string) {
		for _, v := range values {
			if v != "" && !slices.Contains(out, v) {
				out = append(out, v)
			}
		}
	}
	for _, a := range said.Assignments {
		if exported && strings.EqualFold(assigned(a), "GIT_DIR") {
			value, _ := a.Value.Value()
			add(cmp.Or(value, a.Value.Written))
		}
	}
	for _, c := range said.Commands {
		add(prefixGitDir(c.Prefixes))
		if len(c.Words) > 0 && slices.Contains(declares, c.Words[0]) {
			for _, w := range c.Words[1:] {
				add(gitDir(w))
			}
		}
	}
	return out
}

// told is Command.Told and Command.Own for the git command c, run where cds and own leave it.
func told(from spot, cds, own []step, c bash.Command, repo string, line []string) (repos []Place, names bool) {
	named := line
	if v := prefixGitDir(c.Prefixes); v != "" {
		named, names = []string{v}, true
	}
	if repo != "" {
		named, names = []string{repo}, true
	}
	at := from
	for _, s := range slices.Concat(cds, own) {
		at = at.move(s)
	}
	for _, v := range named {
		if plain(v) {
			repos = append(repos, at.move(step{to: v, git: true}).Place)
		}
	}
	return repos, names
}
