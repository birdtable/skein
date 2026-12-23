package cmd

import (
	"fmt"
	"maps"
	"slices"

	"github.com/birdtable/skein/internal/app/forgecalls"
	"github.com/birdtable/skein/internal/app/prune"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// forgeTop is how many of the forge's spenders status names.
const forgeTop = 3

// A ForgeSpender is one agent's calls of the forge's program in the last
// hour, through skein's shim: the REST and the GraphQL ones apart,
// which the forge meters each against a quota of its own.
type ForgeSpender struct {
	Agent         string
	REST, GraphQL int
}

// readForge is the project's top spenders of the forge's quota in the last
// hour, counted from the events deps reads, and what could not be read of
// them, "" where all of it was.
func readForge(deps forgecalls.Deps, project string) ([]ForgeSpender, string) {
	all, err := deps.Top(project, forgeTop)
	if err != nil {
		return nil, "the forge's calls: " + err.Error()
	}
	out := make([]ForgeSpender, 0, len(all))
	for _, s := range all {
		out = append(out, ForgeSpender{Agent: s.Agent, REST: s.REST, GraphQL: s.GraphQL})
	}
	return out, ""
}

// printMachine is status's lines of what the project's agents use of the
// machine and beyond it: the disk, and the agents that spent the forge's
// shared quota most in the last hour, or what could not be read of them.
// While the Engine rests, that it has weighed no folder yet is left out.
func printMachine(d paths.Dirs, project string, resting bool) {
	disk := diskLines(d, project, true)
	if resting {
		disk = slices.DeleteFunc(disk, func(line string) bool { return line == prune.NotWeighed })
	}
	printEach(con.Note, "disk ", disk)
	printStalled(d, project, fleetNow())
	spent, unread := readForge(forgecalls.Deps{Dirs: d, Calls: forgecalls.Wired(d)}, project)
	printEach(con.Note, "spends ", forgeLines(spent))
	held, heldUnread := pastShareLines(forgecalls.Deps{Dirs: d, Calls: forgecalls.Wired(d)}, project, forgecalls.RuleOf(thisMachineConfig(d)))
	printEach(con.Note, "refused ", held)
	if heldUnread == unread {
		heldUnread = ""
	}
	printEach(con.Note, "not read: ", slices.DeleteFunc([]string{unread, heldUnread}, func(s string) bool { return s == "" }))
}

// pastShareLines are status's lines for the agents at or past their share of
// the hour, whose next gh call is refused, by name, and what could not be
// read of them.
func pastShareLines(deps forgecalls.Deps, project string, rule *forgecalls.Rule) ([]string, string) {
	if rule.Unread != nil {
		return nil, "the agents' share of GitHub calls: " + rule.Unread.Error()
	}
	next, err := deps.PastShare(project, rule.Share)
	if err != nil {
		return nil, "the forge's calls: " + err.Error()
	}
	out := make([]string, 0, len(next))
	for _, agent := range slices.Sorted(maps.Keys(next)) {
		out = append(out, fmt.Sprintf("%s: past its share of GitHub calls, %d an hour; next one at %s",
			agent, rule.Share, next[agent].Local().Format("15:04")))
	}
	return out, ""
}

// forgeLines are status's lines for the spenders: who called the forge's
// program most in the last hour.
func forgeLines(spent []ForgeSpender) []string {
	out := make([]string, 0, len(spent))
	for _, s := range spent {
		out = append(out, fmt.Sprintf("%s: %s in the last hour, %d REST and %d GraphQL", s.Agent,
			plural(s.REST+s.GraphQL, "forge call", "forge calls"), s.REST, s.GraphQL))
	}
	return out
}
