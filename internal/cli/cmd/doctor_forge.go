package cmd

import (
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/app/forgecalls"
	"github.com/birdtable/skein/internal/app/projectscope"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// DoctorForge is what the agents of every fleet on the machine called of the forge in the
// last hour, by skein's count: its REST and its GraphQL calls, which it meters apart, and
// how many of them made something, which it limits apart from both. Unread names each
// fleet whose calls were not all read.
type DoctorForge struct {
	REST    int      `json:"rest"`
	GraphQL int      `json:"graphql"`
	Creates int      `json:"creates"`
	Unread  []string `json:"unread,omitempty"`
}

// readForgeHour is the machine's DoctorForge at now, nil in a build that reads no events,
// as a test's, and where skein knows no fleet.
func readForgeHour(d paths.Dirs, now time.Time) *DoctorForge {
	if _, err := spec.WiredEvents(d.State); err != nil {
		return nil
	}
	known, err := projectscope.Registered(d)
	if err != nil || len(known) == 0 { // the list unread is deadProjects' to say
		return nil
	}
	fleets := make([]string, 0, len(known))
	for _, p := range known {
		fleets = append(fleets, p.Name)
	}
	all, unread := forgecalls.Fleets(forgecalls.Wired(d), fleets, now)
	return &DoctorForge{REST: all.REST, GraphQL: all.GraphQL, Creates: all.Create, Unread: unread}
}

// forgeHourLine is f as doctor prints it: what is counted, and what is not.
func forgeHourLine(f DoctorForge) string {
	line := fmt.Sprintf("agents' gh calls in the last hour: %d REST, %d GraphQL; %d of them made something (a comment, an issue, a pull request), which GitHub limits apart. A person's calls and skein's own are not counted",
		f.REST, f.GraphQL, f.Creates)
	if len(f.Unread) > 0 {
		line += "; not read: " + strings.Join(f.Unread, "; ")
	}
	return line
}
