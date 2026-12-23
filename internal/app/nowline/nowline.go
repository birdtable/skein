// Package nowline is a NOW line on its team's run log: the file it goes to,
// the line as the log keeps it, and its write through the forge's one write
// to a run log, retried within the roster's [runlog] push_retries.
// The fleet's worker under the Engine runs it, in the door's order; the
// command a seat types only hands the line up. The worker holds each line
// and its writer (Writing) writes the lines of Every together, one commit
// a file, where each line was a commit of its own, 6 to 9 of the forge's
// calls, on a budget every fleet of the login shares (calls.go).
package nowline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/names"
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
	// Every is how often a writer (Writing) writes the lines held: 0 is
	// Every's own.
	Every time.Duration
	// Stuck, where set, is told once a spell that the writer's lines, of
	// who, have not been written for LeadAfter (0 is LeadAfter's own), and
	// why; an error has it told again after the next write.
	Stuck     func(ctx context.Context, who []string, since time.Time, why string) error
	LeadAfter time.Duration
	// Say, where set, is told what a line written at once (Write) met that
	// does not undo it: calls of the forge that could not be counted.
	Say func(format string, a ...any)
}

// Every is how often a worker's writer writes the lines its Commands held,
// where Runs sets none: 12 writes an hour, about what CallsMost holds.
const Every = 5 * time.Minute

// Keeping is r with the folder under state where project's lines the forge
// would not take are kept; a state folder not read keeps none.
func Keeping(r Runs, state, project string) Runs {
	r.Kept = runlog.Kept{}
	if state != "" && paths.IsName(project) {
		r.Kept.Dir = filepath.Join(state, project, keptFolder)
	}
	return r
}

// keptFolder is the folder of a project's state its held lines wait in.
const keptFolder = "runlog-kept"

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

// Digest is what a worker holds a line handed to it to: who and the text.
func Digest(who, text string) string {
	h := sha256.Sum256([]byte(names.VerbLog + " now\x00" + who + "\x00" + text))
	return hex.EncodeToString(h[:8])
}

// Said is l as its command says it: the file and the commit that holds it,
// or, commit "", held for the fleet's writer.
func (l Line) Said(commit string) string {
	if commit == "" {
		return "held for " + l.Repo + "'s run log, written with the fleet's other lines within " + strconv.Itoa(int(Every/time.Minute)) + " minutes: " + l.Text
	}
	return fmt.Sprintf("%s in %s at %s: %s", l.File, l.Repo, commit[:min(len(commit), 12)], l.Text)
}

// Write puts a's line on the day's log of a's team's folder under r where
// the team's log for the day is there already, r's own otherwise, as one
// commit on the default branch, and is the line and that commit.
func Write(ctx context.Context, forge spec.Forge, r Runs, a Ask) (Line, string, error) {
	ctx, cancel := context.WithTimeout(ctx, r.Budget)
	defer cancel()
	ctx, t := r.turn(ctx)
	defer func() {
		if t.err != nil && r.Say != nil {
			r.Say("%v", t.err)
		}
	}()
	r.catchUp(ctx, forge, t)
	if full := t.room(lineCalls(a.Team)); full != nil {
		l, err := Hold(r, a, full.Error())
		if err != nil {
			return l, "", fmt.Errorf("%w; and it could not be kept, so it is lost: %w", full, err)
		}
		return l, "", fmt.Errorf("%w: %w", ErrKept, full)
	}
	l := Line{Repo: r.Repo, File: teamLog(ctx, forge, r, a.Team, a.At), Text: lineText(a.Who, a.Text, a.At)}
	e := runlog.Entry{Repo: r.Repo, Runs: r.Folder, File: l.File, Text: l.Text,
		Message: message(a.Who), Pause: r.Pause}
	e.Wrote = func(file string) { l.File = file }
	commit, err := runlog.Append(ctx, forge, e, t.retries(r.Retries))
	if err != nil && (errors.Is(err, spec.ErrRunLogTransient) || errors.Is(err, context.DeadlineExceeded)) {
		e.Who, e.Why = a.Who, err.Error()
		if kerr := r.Kept.Keep(e); kerr != nil {
			return l, "", fmt.Errorf("%w; and it could not be kept, so it is lost: %w", err, kerr)
		}
		return l, "", fmt.Errorf("%w: %w", ErrKept, err)
	}
	return l, commit, err
}

// catchUp writes the lines kept by earlier calls, each once and with no
// pause, before the line asked for: one the forge still fails on stays
// kept, and ends the round, since the next would meet the same, as does an
// hour with no room for it.
func (r Runs) catchUp(ctx context.Context, forge spec.Forge, t *turn) {
	lines, _ := r.Kept.Waiting() //nolint:errcheck // a file that does not read stays where it is; what is read is written
	for _, held := range lines {
		if t.room(lineCalls(held.Team)) != nil {
			return
		}
		k := held // its file may be its team's, and what is let go is the line as kept
		k.Once, k.Pause = true, r.Pause
		if k.Team != "" {
			k.File = teamFile(ctx, forge, k.Repo, k.File, k.Team, "")
		}
		if _, err := runlog.Append(ctx, forge, k, t.retries(r.Retries)); err != nil {
			return
		}
		_ = r.Kept.Done(held) //nolint:errcheck // a line written and not let go is found already written next time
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
	return teamFile(ctx, forge, r.Repo, dayLog(r.Folder, at), team, "")
}

// teamFile is own, a day's log in repo's runs folder, in team's folder
// under it where the team's log for that day is there already at commit, ""
// being the head; own otherwise.
func teamFile(ctx context.Context, forge spec.Forge, repo, own, team, commit string) string {
	if team != "" {
		file := path.Join(path.Dir(own), team, path.Base(own))
		// a full log is there too: the line goes on in the team's further file
		got, err := forge.RunLog(ctx, repo, file, commit)
		if err == nil && got.Version != "" || errors.Is(err, spec.ErrRunLogFull) {
			return file
		}
	}
	return own
}
