package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/plan"
)

// again is loop.ReadAgain for fl: a's session as the runtime's records say
// it now, listed again and not taken from the round's reads, and whether
// its process lives, read from the process table. Nothing is
// started to read it.
func (fl *crew) again(ctx context.Context, a plan.Agent, o plan.Observed) loop.Fresh {
	l := sessions(ctx, fl.Homes)
	if len(fl.Homes) == 0 || (len(l.Reads) == 0 && allUnread(l.Unread, fl.Homes)) {
		return loop.Fresh{Unread: "no config home could be read: " + strings.Join(l.Unread, "; ")}
	}
	live, n, _ := reader(fl.Dirs, fl.Roster.Project).LiveOf(ctx, l.Reads, a.Name, "", recordedSession(fl, a.Name, o))
	if n > 1 {
		return loop.Fresh{Unread: fmt.Sprintf("%d sessions tied to %s run, so which one is its own is not known", n, a.Name)}
	}
	return loop.Fresh{Live: n == 1, State: live.State}
}

// remoteLink is the Remote Control link of a's session, o, as the runtime's
// records hold it now, with no child process: "" for none or one not read.
func (fl *crew) remoteLink(ctx context.Context, _ string, o plan.Observed) string {
	for _, rd := range sessions(ctx, fl.Homes).Reads {
		if rd.Err == nil && o.Session != "" && rd.Record.SessionID == o.Session {
			return rd.Record.RemoteLink
		}
	}
	return ""
}
