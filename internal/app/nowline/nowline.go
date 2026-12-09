// Package nowline is a NOW line on its team's run log: the file it goes to,
// the line as the log keeps it, and its write through the forge's one write
// to a run log, retried within the roster's [runlog] push_retries (#4694).
// The fleet's worker under the Engine runs it, in the door's order; the
// command a seat types only hands the line up.
package nowline

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Line is one NOW line and the run log it goes to.
type Line struct {
	Repo, File, Text string
}

// Plan is who's line, text at at, on the day's log in r's own folder: what
// a dry run says before the worker looks for the team's.
func Plan(r formation.Runs, who, text string, at time.Time) Line {
	return Line{Repo: r.Repo, File: dayLog(r.Folder(), at), Text: lineText(who, text, at)}
}

// Ask is one line asked for: who asks it, of which team, and its text at At.
type Ask struct {
	Team, Who, Text string
	At              time.Time
}

// Write puts a's line on the day's log of team's folder under the run
// logs f names for team where the team's log for the day is there already,
// the folder's own otherwise, as one commit on the default branch, and is
// the line and that commit. Its tries together fit the Engine's bound on a
// command.
func Write(ctx context.Context, forge spec.Forge, f *formation.Formation, a Ask) (Line, string, error) {
	team, who, at := a.Team, a.Who, a.At
	r, _, ok := f.RunsFor(team)
	if !ok {
		return Line{}, "", fmt.Errorf("the roster sets no [runs], so %s has no run log to write to", who)
	}
	retries := f.PushRetries()
	ctx, cancel := context.WithTimeout(ctx, time.Duration(retries+1)*formation.RunLogTry)
	defer cancel()
	l := Line{Repo: r.Repo, File: teamLog(ctx, forge, r, team, at), Text: lineText(who, a.Text, at)}
	commit, err := runlog.Append(ctx, forge, runlog.Entry{Repo: r.Repo, Runs: r.Folder(), File: l.File, Text: l.Text,
		Message: "Run log: " + who + "'s NOW line"}, retries)
	return l, commit, err
}

// lineText is the line as the run log keeps it.
func lineText(who, text string, at time.Time) string {
	return fmt.Sprintf("NOW (%s): %s %s", who, at.UTC().Format("15:04Z"), text)
}

// dayLog is the day's log in folder.
func dayLog(folder string, at time.Time) string {
	return folder + "/" + at.UTC().Format(time.DateOnly) + ".md"
}

// teamLog is the day's log in team's folder under r, where the team's log
// for the day is there already; the folder's own otherwise.
func teamLog(ctx context.Context, forge spec.Forge, r formation.Runs, team string, at time.Time) string {
	if team != "" {
		file := dayLog(r.Folder()+"/"+team, at)
		if got, err := forge.RunLog(ctx, r.Repo, file, ""); err == nil && got.Version != "" {
			return file
		}
	}
	return dayLog(r.Folder(), at)
}
