// Package waitfor records an agent's ask to be told once when a CI run ends
// (#3591): it checks the ask, reads a run named by its id once so its creation
// time bounds the watch's reads, and writes the wait (facts/waits). The watch
// reads the forge and tells the agent.
package waitfor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/waits"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrUsage marks an ask that is wrong as given, not one that failed.
var ErrUsage = errors.New("usage")

// refGrace is how far before the ask a run on a branch or tag still counts:
// the run a push made a moment ago is the one its pusher means.
const refGrace = 15 * time.Minute

// An Ask is Agent's wait on Repo's run On, a run's id (all digits) or a branch
// or tag, lasting For from Now.
type Ask struct {
	Agent, Repo, On string
	For             time.Duration
	Now             time.Time
}

// Record writes the wait for a on project's roster f under d, or with dry
// writes nothing, and says what it did or would. A run the forge cannot read
// refuses the wait, and an error that wraps ErrUsage is a wrong ask.
func Record(ctx context.Context, forge spec.Forge, d paths.Dirs, f *formation.Formation, a Ask, dry bool) (string, error) {
	if _, ok := f.Agent(a.Agent); !ok || a.Agent == formation.Operator {
		return "", fmt.Errorf("%w: only an agent of %s asks to be told of a run, and %q is none: its note goes to the asker's inbox", ErrUsage, f.Project, a.Agent)
	}
	if strings.Count(a.Repo, "/") != 1 || strings.ContainsAny(a.Repo, " \t") || a.On == "" || a.For <= 0 {
		return "", fmt.Errorf("%w: %s", ErrUsage, names.Expand("give a repo as owner/name, a run's id or a branch or tag, and a time above zero: {wait} owner/name <run-id|tag|branch> [--for 4h]"))
	}
	now := a.Now.UTC()
	w := waits.Wait{Agent: a.Agent, Repo: a.Repo, Since: now, Until: now.Add(a.For)}
	what := "the first run on " + a.On + " made since " + now.Add(-refGrace).Format("15:04Z")
	if isRunID(a.On) {
		if forge == nil {
			return "", fmt.Errorf("no forge is wired, so run %s of %s could not be read and nothing is recorded", a.On, a.Repo)
		}
		r, err := forge.Run(ctx, a.Repo, a.On)
		if err != nil {
			return "", fmt.Errorf("could not read run %s of %s, so nothing is recorded: %w", a.On, a.Repo, err)
		}
		w.Run, w.Created, what = a.On, r.Created.UTC(), "run "+a.On
	} else {
		w.Ref, w.Since = a.On, now.Add(-refGrace)
	}
	end := fmt.Sprintf("%s of %s ends, or that it was not seen to by %s", what, a.Repo, w.Until.Format("15:04Z"))
	if dry {
		return fmt.Sprintf("would tell %s once when %s", a.Agent, end), nil
	}
	if err := waits.Put(ctx, d, f.Project, w); err != nil {
		return "", fmt.Errorf("could not record the wait: %w", err)
	}
	return fmt.Sprintf("will tell %s once when %s; a running %s reads it", a.Agent, end, names.Expand(names.Tool+" {up} --apply --watch")), nil
}

func isRunID(s string) bool {
	if s == "" || len(s) > 18 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
