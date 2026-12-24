package root

import (
	"cmp"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/birdtable/skein/internal/kernel/names"
)

// verbsMark is where the root's help takes its block of verbs, which only the
// built tree can give.
const verbsMark = "{verbs}"

// verbOrder is the order help names a row's words in: looking, then acting,
// then changing the roster, then the computer's and the agents' own. A word it
// lacks goes last.
const verbOrder = "list show brief diff init check status start stop restart enable disable logs profile " +
	"pause attach send run add update remove rename import report history usage " +
	"doctor prune data version completion log job"

// helpWidth is the longest line of the help's own text, and rowName the room a
// row's name takes in it.
const (
	helpWidth = 76
	rowName   = 15
)

// verbsBlock is each noun of root beside the verbs a person can type under it,
// then the commands that stand alone, read off the tree, so it lists what is
// built and nothing else.
func verbsBlock(root *cobra.Command) string {
	var rows []string
	for _, noun := range []string{names.Fleet, names.Team, names.Agent, names.Kind, names.Engine} {
		if c, _, err := root.Find([]string{noun}); err == nil {
			rows = append(rows, wordsRow(noun, c.Commands()))
		}
	}
	for _, g := range root.Groups() {
		if g.ID == groupMain {
			continue // the nouns above
		}
		rows = append(rows, wordsRow(strings.ToUpper(g.Title[:1])+g.Title[1:], slices.DeleteFunc(slices.Clone(root.Commands()), func(c *cobra.Command) bool { return c.GroupID != g.ID })))
	}
	return strings.Join(rows, "\n")
}

// saysOf is what help says of a verb beside its name, and opensLine the verbs
// that begin a line of their noun's: what reads, what acts, then what edits.
func saysOf(noun, verb string) string {
	switch noun + " " + verb {
	case names.Agent + " " + names.List:
		return verb + " (the tree)"
	case names.Team + " update":
		return verb + " --lead"
	}
	return verb
}

func opensLine(noun, verb string) bool {
	return noun == names.Agent && (verb == "start" || verb == "add") || noun == names.Fleet && verb == "report"
}

// wordsRow is name and the names of those of cs that are not hidden, in
// verbOrder, on as many lines as they take.
func wordsRow(name string, cs []*cobra.Command) string {
	var words []string
	for _, c := range cs {
		if !c.Hidden {
			words = append(words, c.Name())
		}
	}
	slices.SortStableFunc(words, func(a, z string) int { return cmp.Compare(verbRank(a), verbRank(z)) })
	var done strings.Builder
	line := name + strings.Repeat(" ", max(1, rowName-len(name)))
	for i, verb := range words {
		w := saysOf(name, verb)
		switch {
		case i == 0:
		case opensLine(name, verb), len([]rune(line+" · "+w)) > helpWidth:
			done.WriteString(line + "\n")
			line = strings.Repeat(" ", rowName)
		default:
			line += " · "
		}
		line += w
	}
	return done.String() + line
}

// actsBlock is what holds for every command: a preview, the answer
// a program reads and a run with nobody to ask.
func actsBlock() string {
	return `An action acts; -n/--dry-run previews. --json on every command.
Without a terminal, a command that would ask fails (exit 2) naming --yes.`
}

// verbRank is v's place in verbOrder, after all of it where it is not there.
func verbRank(v string) int {
	order := strings.Fields(verbOrder)
	if i := slices.Index(order, v); i >= 0 {
		return i
	}
	return len(order)
}
