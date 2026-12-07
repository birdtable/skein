package cmd

import (
	"fmt"

	"github.com/birdtable/skein/internal/app/forgecalls"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// forgeTop is how many of the forge's spenders status names.
const forgeTop = 3

// A ForgeSpender is one agent's calls of the forge's program in the last
// hour, through skein's shim (#3586): the REST and the GraphQL ones apart,
// which the forge meters each against a quota of its own.
type ForgeSpender struct {
	Agent         string
	REST, GraphQL int
}

// forgeEvents is where the forge's calls under d are counted from: the
// spool's forge.call lines, each day's other lines passed over before they
// are decoded, since the shim reads it on every counted call, with
// skein-engine's rows of the kind beside them for a fleet on its list.
func forgeEvents(d paths.Dirs) forgecalls.Source {
	return statusread.Events{State: d.State, Lines: spool.KindSource{Dirs: d, Kind: spool.ForgeCall}, List: Engine.List, Reads: EngineReads}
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
func printMachine(d paths.Dirs, project string) {
	printEach(con.Note, "disk ", diskLines(d, project))
	spent, unread := readForge(forgecalls.Deps{Dirs: d, Calls: forgeEvents(d)}, project)
	printEach(con.Note, "spends ", forgeLines(spent))
	if unread != "" {
		printEach(con.Note, "not read: ", []string{unread})
	}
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
