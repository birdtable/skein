package cmd

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// A watch round's gather reads no run log: the watch tells findings alone,
// and the run logs are the morning report's, which still reads them. Here
// the roster names no [runs], so a read of them says so, and the watch's
// gather says nothing of them.
//
// What it costs when this fails: every round of every fleet fetches its run
// logs' clone, lists it and shows each day's file again, seconds of a round
// that grew with the history, for lines nothing in the round reads.
func TestAWatchRoundReadsNoRunLog(t *testing.T) { //nolint:paralleltest // serial: the fleet's state folders are the process's environment
	p := newProject(t, fmt.Sprintf(twoTops, 10))
	dryRun(t, false)
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	ctx, now := context.Background(), time.Now()
	st := StatusReport{dirs: envDirs(t)}
	if g := reportGather(ctx, fl.Roster, st, true, now.Add(-24*time.Hour), now); len(g.logsErr) == 0 {
		t.Fatalf("the report's gather read no run log: logs %v, unread %v", g.logs, g.logsErr)
	}
	if g := watchGather(ctx, fl.Roster, st, true, time.Time{}, now); g.logs != nil || g.logsErr != nil {
		t.Errorf("the watch's gather read the run logs: %v, %v", g.logs, g.logsErr)
	}
}
