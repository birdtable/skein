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

// verbOrder is the order help names a noun's verbs in: looking, then acting,
// then changing the roster. A verb it lacks goes last.
const verbOrder = "list show brief diff init check status start stop restart enable disable logs " +
	"pause attach send run add update remove rename import report history usage"

// verbsBlock is each noun of root beside the verbs a person can type under it,
// read off the tree, so it lists what is built and nothing else.
func verbsBlock(root *cobra.Command) string {
	var b strings.Builder
	b.WriteString("What each takes:")
	for _, noun := range []string{names.Fleet, names.Team, names.Agent, names.Kind, names.Engine} {
		c, _, err := root.Find([]string{noun})
		if err != nil {
			continue
		}
		var verbs []string
		for _, sub := range c.Commands() {
			if !sub.Hidden {
				verbs = append(verbs, sub.Name())
			}
		}
		slices.SortStableFunc(verbs, func(a, z string) int { return cmp.Compare(verbRank(a), verbRank(z)) })
		line := "  " + noun + strings.Repeat(" ", 8-len(noun))
		for i, v := range verbs {
			if i > 0 {
				if len([]rune(line+" · "+v)) > renamedWidth {
					b.WriteString("\n" + line + " ·")
					line = "          " + v
					continue
				}
				line += " · "
			}
			line += v
		}
		b.WriteString("\n" + line)
	}
	return b.String()
}

// verbRank is v's place in verbOrder, after all of it where it is not there.
func verbRank(v string) int {
	order := strings.Fields(verbOrder)
	if i := slices.Index(order, v); i >= 0 {
		return i
	}
	return len(order)
}
