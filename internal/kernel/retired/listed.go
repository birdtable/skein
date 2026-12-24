package retired

import (
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/names"
)

// valued are the flags of a noun's list that take the next word.
var valued = []string{fleetFlag, projectFlag, "--file", "--format", "--team"} //nolint:gochecknoglobals // read only

// Listed is words, one command, under each old name of the list it asks for:
// "skein status --json" for "skein agent --json". It is empty for any other
// command, a noun's verbs among them. A pattern can't tell a noun with flags
// from a verb behind them, so a deny of the old name reads the line this way.
func Listed(words []string) [][]string {
	if len(words) < 2 {
		return nil
	}
	program := strings.ToLower(words[0][strings.LastIndexAny(words[0], `/\`)+1:])
	if strings.TrimSuffix(program, ProgramEnd) != names.Tool {
		return nil
	}
	noun := pastFlags(words, 1)
	if noun >= len(words) || !isNoun(words[noun]) {
		return nil
	}
	flags := words[noun+1:]
	if verb := pastFlags(flags, 0); verb < len(flags) && flags[verb] == names.List {
		flags = slices.Concat(flags[:verb], flags[verb+1:])
	}
	if pastFlags(flags, 0) < len(flags) {
		return nil
	}
	var out [][]string
	for _, row := range rows {
		if row.Kind == Command && (row.New == words[noun] || row.Also == words[noun]) {
			out = append(out, slices.Concat(words[:noun], strings.Fields(row.Old), flags))
		}
	}
	return out
}

// pastFlags is where the first word from at on that is no flag, and no
// flag's value, stands.
func pastFlags(words []string, at int) int {
	for at < len(words) && strings.HasPrefix(words[at], "-") {
		if slices.Contains(valued, words[at]) {
			at++
		}
		at++
	}
	return at
}
