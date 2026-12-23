package forgecalls

// The turn an agent's create takes: GitHub limits what a login makes apart from its hour's
// calls, whichever fleet asks, so the creates of every fleet on the machine go one after
// another. It fails open (R9): a turn that can't be kept is said, and the create runs.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/domain/hourshare"
	"github.com/birdtable/skein/internal/kernel/forgelimit"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

const (
	// CreateGap is the least time between two creates, GitHub's own advice, which
	// keeps them under its 80 a minute too.
	CreateGap = time.Second
	// CreatesAnHour is how many GitHub takes of a login in an hour, in general; a
	// person's and another machine's count there and are not seen here.
	CreatesAnHour = 500
	// CreateWait is the longest a create waits in all: an agent's shell call ends at
	// two minutes, and the create itself is to fit in them.
	CreateWait = 90 * time.Second
	// RefusedWait is how long GitHub asks a login to wait after a refusal that names no
	// time, as gh's words never do.
	RefusedWait = time.Minute
	// firstLimit ends a create that never answers: a pull request's may push first, and
	// a push may run a repo's checks. againLimit is one sent again, which with CreateWait
	// keeps the whole inside an agent's two minutes.
	firstLimit = 30 * time.Minute
	againLimit = 25 * time.Second
	// createLockWait is how long the turn's lock is waited for: it is held for one
	// read and one write of a small file.
	createLockWait = 5 * time.Second
	// createsFile holds the hour's creates, a time a line, those given a turn that
	// is still to come among them.
	createsFile = "forge-creates"
)

// nextCreate is when a create asked for at now may be made, after made, the creates of
// the hour before it, oldest first.
func nextCreate(made []time.Time, now time.Time) time.Time {
	at := now
	if n := len(made); n > 0 {
		if t := made[n-1].Add(CreateGap); t.After(at) {
			at = t
		}
		if n >= CreatesAnHour {
			if t := made[n-CreatesAnHour].Add(Window); t.After(at) {
				at = t
			}
		}
	}
	return at
}

// createTurn waits for the turn of a create asked for now, until by at the latest. A
// Verdict with a Code is a create with no turn by then, which is not made.
func (d Deps) createTurn(ctx context.Context, by time.Time) hourshare.Verdict {
	now := d.now()
	at, err := d.takeTurn(now, by)
	switch {
	case err != nil:
		d.warnf("skein: this create is not spaced from the other fleets': %v\n", err)
		return hourshare.Verdict{}
	case at.After(by):
		return hourshare.Verdict{Code: hourshare.Creates, Why: fmt.Sprintf("GitHub takes about %d creates (comments, issues, pull requests) an hour from one login, a second apart, and the fleets on this machine have every turn until %s: nothing was made, so make it then",
			CreatesAnHour, at.Truncate(time.Minute).Add(time.Minute).Local().Format("15:04"))}
	case at.Sub(now) > 2*CreateGap:
		d.warnf("skein: this create waits %s for its turn among the fleets' creates\n", at.Sub(now).Round(time.Second))
	}
	if err := d.wait(ctx, at.Sub(now)); err != nil {
		return hourshare.Verdict{Code: hourshare.Creates, Why: "it was ended as it waited for its turn, and nothing was made: " + err.Error()}
	}
	return hourshare.Verdict{}
}

// takeTurn is the time of the next free turn, kept as taken where it is not past by.
func (d Deps) takeTurn(now, by time.Time) (time.Time, error) {
	if d.Locker == nil || d.Dirs.State == "" {
		return now, errors.New("no lock or state folder to keep the turns with")
	}
	file := filepath.Join(d.Dirs.State, paths.MachineScope, createsFile)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return now, err
	}
	held, err := d.Locker.Lock(file+".lock", createLockWait)
	if err != nil {
		return now, err
	}
	defer held.Release() //nolint:errcheck // the kernel lets it go with the process
	made, err := createsSince(file, now.Add(-Window))
	if err != nil {
		return now, err
	}
	at := nextCreate(made, now)
	if until, ok := forgelimit.Until(d.Dirs.State, forgelimit.Creates, now); ok && until.After(at) {
		at = until // GitHub refused one: every fleet waits
	}
	if at.After(by) {
		return at, nil
	}
	var b strings.Builder
	for _, t := range append(made, at) {
		b.WriteString(t.UTC().Format(time.RFC3339Nano) + "\n")
	}
	return at, write.File(file, []byte(b.String()), write.Mode(0o600))
}

// createsSince is the times file holds past since, oldest first, none for no file. A line
// that is no time is passed over: the file is a count that may be short, never a stop.
func createsSince(file string, since time.Time) ([]time.Time, error) {
	b, err := os.ReadFile(file) //nolint:gosec // skein's own state file
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []time.Time
	for line := range strings.Lines(string(b)) {
		if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(line)); err == nil && t.After(since) {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, time.Time.Compare)
	return out, nil
}

// tryCreate runs args, a create that is Once, and sends it again after GitHub refused it for
// its limit, where its wait ends by by: the agent is told so once, and what the program wrote
// is its last run's. A refusal with no time left is the call's, and names the time.
func (d Deps) tryCreate(ctx context.Context, args []string, stdin bool, by time.Time) (int, error) {
	var in []byte
	if stdin && d.In != nil {
		b, err := io.ReadAll(d.In)
		if err != nil {
			return 1, fmt.Errorf("the text on stdin could not be read, and nothing was made: %w", err)
		}
		in = b
	}
	for limit := firstLimit; ; limit = againLimit {
		t, err := d.CLI.Try(ctx, args, in, limit)
		if err != nil || !t.Refused {
			d.show(t)
			return t.Code, err
		}
		now := d.now()
		until := now.Add(RefusedWait)
		if err := forgelimit.Hold(d.Dirs.State, forgelimit.Creates, now, until); err != nil {
			d.warnf("skein: the other fleets are not told of this refusal: %v\n", err)
		}
		at := until
		if !until.After(by) {
			turn, err := d.takeTurn(now, by)
			if err != nil {
				d.warnf("skein: this create is not spaced from the other fleets': %v\n", err)
			}
			at = later(turn, until)
		}
		if at.After(by) {
			d.show(t)
			d.warnf("skein: GitHub refused this create for a limit of the login's, and nothing was made: send it again after %s\n", at.Local().Format("15:04:05"))
			return t.Code, nil
		}
		d.warnf("skein: GitHub refused this create for a limit of the login's, and nothing was made: skein sends it again in %s\n", at.Sub(now).Round(time.Second))
		if err := d.wait(ctx, at.Sub(now)); err != nil {
			d.show(t)
			return t.Code, fmt.Errorf("it was ended before it was sent again, and nothing was made: %w", err)
		}
	}
}

// later is the later of a and b.
func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// show writes what t wrote where the program would have.
func (d Deps) show(t spec.ForgeTry) {
	if d.Out != nil {
		_, _ = d.Out.Write(t.Out) //nolint:errcheck // a stdout that fails has no one to tell
	}
	if d.Warn != nil {
		_, _ = d.Warn.Write(t.Err) //nolint:errcheck // nor a stderr
	}
}

// wait is Wait's, or the clock's, for long, cut short by ctx's end.
func (d Deps) wait(ctx context.Context, long time.Duration) error {
	if d.Wait != nil {
		return d.Wait(ctx, long)
	}
	if long <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(long)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
