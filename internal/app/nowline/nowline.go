// Package nowline is a NOW line on its team's run log: the file it goes to,
// the line as the log keeps it, and its write through the forge's one write
// to a run log, retried within the roster's [runlog] push_retries.
// The fleet's worker under the Engine runs it, in the door's order; the
// command a seat types only hands the line up.
package nowline

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"time"

	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/paths"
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
	// Kept is where a line the forge would not take waits, and where
	// the next write looks for them first: "" keeps nothing.
	Kept runlog.Kept
	// Pause is the wait between tries of a write that failed in a way
	// that passes: nil is a timer.
	Pause func(context.Context, time.Duration) error
}

// Keeping is r with the folder under state where project's lines the forge
// would not take are kept; a state folder not read keeps none.
func Keeping(r Runs, state, project string) Runs {
	r.Kept = runlog.Kept{}
	if state != "" && paths.IsName(project) {
		r.Kept.Dir = filepath.Join(state, project, "runlog-kept")
	}
	return r
}

// ErrKept is a line the forge did not take, which is kept on the machine
// and written by the next one: the error says why it was not written.
var ErrKept = errors.New("kept, not lost")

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
	r.catchUp(ctx, forge)
	l := Line{Repo: r.Repo, File: teamLog(ctx, forge, r, a.Team, a.At), Text: lineText(a.Who, a.Text, a.At)}
	e := runlog.Entry{Repo: r.Repo, Runs: r.Folder, File: l.File, Text: l.Text,
		Message: "Run log: " + a.Who + "'s NOW line", Pause: r.Pause}
	commit, err := runlog.Append(ctx, forge, e, r.Retries)
	if err != nil && (errors.Is(err, spec.ErrRunLogTransient) || errors.Is(err, context.DeadlineExceeded)) {
		if kerr := r.Kept.Keep(e); kerr != nil {
			return l, "", fmt.Errorf("%w; and it could not be kept, so it is lost: %w", err, kerr)
		}
		return l, "", fmt.Errorf("%w: %w", ErrKept, err)
	}
	return l, commit, err
}

// catchUp writes the lines kept by earlier calls, each once and with no
// pause, before the line asked for: one the forge still fails on stays
// kept, and ends the round, since the next would meet the same.
func (r Runs) catchUp(ctx context.Context, forge spec.Forge) {
	lines, _ := r.Kept.Waiting() //nolint:errcheck // a file that does not read stays where it is; what is read is written
	for _, k := range lines {
		k.Once, k.Pause = true, r.Pause
		if _, err := runlog.Append(ctx, forge, k, r.Retries); err != nil {
			return
		}
		_ = r.Kept.Done(k) //nolint:errcheck // a line written and not let go is found already written next time
	}
}

// ownTime is a text that opens with its own HH:MMZ time and a space.
var ownTime = regexp.MustCompile(`^\d\d:\d\dZ(\s|$)`)

// lineText is the line as the run log keeps it.
func lineText(who, text string, at time.Time) string {
	if ownTime.MatchString(text) {
		return fmt.Sprintf("NOW (%s): %s", who, text)
	}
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
