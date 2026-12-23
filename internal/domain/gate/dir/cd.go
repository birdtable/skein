package dir

// A cd's folder is read from its text, which holds only while the shell reads
// it as text: physical mode takes a link and a .. another way, and CDPATH
// sends a name to another folder. Which command each reaches is not followed:
// after such a cd the folder stays the one the text names, and is said unknown.

import (
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/go-shell/shell"
	"github.com/birdtable/go-shell/shell/bash"
)

// physicalShell is a shell started in physical mode.
var physicalShell = regexp.MustCompile(`(?:^|[\s;&|/\\(])(?:ba|da|z|k)?sh(?:\.exe)?(?:\s+[-+]\S+)*\s+-(?:[A-Za-z]*P|[A-Za-z]*o\s+physical)`)

// setsCDPATH is CDPATH given a value. It is looked for in the text, since an
// assignment that is a command of its own is not among the line's commands.
var setsCDPATH = regexp.MustCompile(`(?:^|\W)CDPATH\+?=(?:[^\s;&|()<>'"]|"[^"]|'[^'])`)

// cdAside is why a cd of line may not go where its text says, "" when nothing
// on the line says so: physical is for every cd, named only for one to a name
// that is not a whole path.
func cdAside(line string, cmds []bash.Command) (physical, named string) {
	code := unquoted(line, cmds)
	if setsCDPATH.MatchString(code) {
		named = "CDPATH changes where cd goes"
	}
	if physicalShell.MatchString(code) || slices.ContainsFunc(cmds, func(c bash.Command) bool { return turnsPhysical(c.Words) }) {
		physical = "the shell's physical mode changes where cd goes"
	}
	return physical, named
}

// unquoted is line without the words of cmds that hold a space: a message or
// other prose, which sets nothing. The script a shell is given is read as
// commands of its own, so it is no word and stays.
func unquoted(line string, cmds []bash.Command) string {
	for _, c := range cmds {
		for i, w := range c.Words {
			if i > 0 && strings.ContainsAny(w, " \t\n") {
				line = strings.ReplaceAll(line, w, "")
			}
		}
	}
	return line
}

// whole is whether to is a path from a root, which CDPATH does not reach.
func whole(sys shell.System, to string) bool {
	if strings.HasPrefix(to, "/") {
		return true
	}
	return sys == shell.SystemWindows && (strings.HasPrefix(to, `\`) || len(to) > 1 && to[1] == ':')
}

// turnsPhysical is whether words, a command's, turn the shell's physical mode on.
func turnsPhysical(words []string) bool {
	if len(words) == 0 {
		return false
	}
	switch words[0] {
	case "set":
		for i, w := range words[1:] {
			if len(w) < 2 || w[0] != '-' || w[1] == '-' {
				continue
			}
			if strings.Contains(w, "P") || strings.HasSuffix(w, "o") && i+2 < len(words) && words[i+2] == "physical" {
				return true
			}
		}
	case "shopt":
		return slices.Contains(words, "physical")
	}
	return false
}
