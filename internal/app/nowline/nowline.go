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
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Line is one NOW line and the run log it goes to.
type Line struct {
	Repo, File, Text string
}

// Runs is where a team's run logs are, as the roster names them, and what
// a write to them may take: Retries more tries, all within Budget.
type Runs struct {
	Repo, Folder string
	Retries      int
	Budget       time.Duration
}

// Plan is a's line on the day's log in r's own folder: what a dry run says
// before the worker looks for the team's.
func Plan(r Runs, a Ask) Line {
	return Line{Repo: r.Repo, File: dayLog(r.Folder, a.At), Text: lineText(a.Who, a.Text, a.At)}
}

// Ask is one line asked for: who asks it, of which team, and its text at At.
type Ask struct {
	Team, Who, Text string
	At              time.Time
}

// Write puts a's line on the day's log of a's team's folder under r where
// the team's log for the day is there already, r's own otherwise, as one
// commit on the default branch, and is the line and that commit.
func Write(ctx context.Context, forge spec.Forge, r Runs, a Ask) (Line, string, error) {
	ctx, cancel := context.WithTimeout(ctx, r.Budget)
	defer cancel()
	l := Line{Repo: r.Repo, File: teamLog(ctx, forge, r, a.Team, a.At), Text: lineText(a.Who, a.Text, a.At)}
	commit, err := runlog.Append(ctx, forge, runlog.Entry{Repo: r.Repo, Runs: r.Folder, File: l.File, Text: l.Text,
		Message: "Run log: " + a.Who + "'s NOW line"}, r.Retries)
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
func teamLog(ctx context.Context, forge spec.Forge, r Runs, team string, at time.Time) string {
	if team != "" {
		file := dayLog(r.Folder+"/"+team, at)
		if got, err := forge.RunLog(ctx, r.Repo, file, ""); err == nil && got.Version != "" {
			return file
		}
	}
	return dayLog(r.Folder, at)
}
