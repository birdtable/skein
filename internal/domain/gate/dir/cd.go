package dir

// A cd's folder is read from its text, which holds only while the shell reads
// it as text: physical mode takes a link and a .. another way, and CDPATH
// sends a name to another folder. Which command each reaches is not followed:
// either on the line makes the folder of every cd unknown.

import (
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/go-shell/shell/bash"
)

// physicalShell is a shell started in physical mode.
var physicalShell = regexp.MustCompile(`(?:^|[\s;&|/\\(])(?:ba|da|z|k)?sh(?:\.exe)?(?:\s+[-+]\S+)*\s+-(?:[A-Za-z]*P|[A-Za-z]*o\s+physical)`)

// cdAside is why a cd of line may not go where its text says, "" when nothing
// on the line says so. CDPATH is looked for in the text, since an assignment
// that is a command of its own is not among cmds.
func cdAside(line string, cmds []bash.Command) string {
	if strings.Contains(line, "CDPATH") {
		return "CDPATH changes where cd goes"
	}
	if physicalShell.MatchString(line) || slices.ContainsFunc(cmds, func(c bash.Command) bool { return turnsPhysical(c.Words) }) {
		return "the shell's physical mode changes where cd goes"
	}
	return ""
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
