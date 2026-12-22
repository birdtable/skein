package dir

// What sends git to a repo that is not the folder's stands before a command, and go-shell gives
// it as the command's Prefixes: GIT_DIR and its like, and env's or sudo's change of folder. An
// export or set -a carries the same to later commands. Which command each reaches is not
// followed (a function's call passes its own on to the body): any of them on the line makes the
// repo of every git command unknown.

import (
	"path"
	"strings"

	"github.com/birdtable/go-shell/shell/bash"
)

// setAside is why the git commands of cmds, one line's, run on a repo apart from their
// directory, "" when nothing on the line says so.
func setAside(cmds []bash.Command) string {
	for _, c := range cmds {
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

// prefixSetsAside is setAside for one assignment or wrapper before a command. A value the shell
// expands is no matter: the name alone moves the repo.
func prefixSetsAside(p bash.Prefix) string {
	if p.Kind == bash.Assignment {
		return nameSetsAside(p.Words[0])
	}
	// the option that changes the folder, and the short options that take a value
	var short byte
	var valued string
	name := path.Base(p.Words[0])
	switch name {
	case "env":
		short, valued = 'C', "uCS"
	case "sudo":
		short, valued = 'D', "ughpCDRrtTU"
	default:
		return ""
	}
	moved := name + " runs the command in another folder"
	for _, w := range p.Words[1:] {
		switch {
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
	if name == "env" && !p.Literal {
		return "env is given words the shell expands"
	}
	return ""
}

// commandSetsAside is setAside for a command that changes what later ones are given: export and
// its like of a repo's variable, and set -a.
func commandSetsAside(words []string) string {
	if len(words) < 2 {
		return ""
	}
	switch words[0] {
	case "export", "declare", "typeset", "readonly", "local", "nameref":
		for _, w := range words[1:] {
			if why := nameSetsAside(w); why != "" {
				return why
			}
		}
	case "set":
		for i, w := range words[1:] {
			if len(w) < 2 || w[0] != '-' || w[1] == '-' {
				continue
			}
			long := strings.HasSuffix(w, "o") && i+2 < len(words) && words[i+2] == "allexport"
			if long || strings.Contains(w, "a") {
				return "set -a hands every variable set to later commands"
			}
		}
	}
	return ""
}

// nameSetsAside is why an assignment, or a name alone, moves git's repo. A name the shell
// expands may be any.
func nameSetsAside(word string) string {
	name, _, _ := strings.Cut(word, "=")
	name = strings.TrimSuffix(name, "+")
	switch {
	case name == "GIT_DIR" || name == "GIT_WORK_TREE" || name == "GIT_COMMON_DIR":
		return name + " names a repo apart from the directory"
	case strings.ContainsAny(name, "$`"):
		return "a variable's name is one the shell expands"
	}
	return ""
}
