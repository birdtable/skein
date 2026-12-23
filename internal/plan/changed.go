package plan

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/app/startconfig"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// A KeyChange is one key of a running agent's config that differs from the
// config its start recorded: the roster changed under a
// session that keeps what it started with until it starts again. Applies
// is what it takes, config's word.
type KeyChange struct {
	Agent   string `json:"agent"`
	Field   string `json:"field"`
	Old     string `json:"old"`
	New     string `json:"new"`
	Applies string `json:"applies"`
}

// Line is c as plan prints it: "builder-2: model vendor-a -> vendor-b,
// applies at its next start".
func (c KeyChange) Line() string {
	return fmt.Sprintf("%s: %s %s -> %s, %s", c.Agent, c.Field, cmp.Or(c.Old, "unset"), cmp.Or(c.New, "unset"), appliesAt(c.Applies))
}

// appliesAt is when a change of what takes applies, in a plan line's words:
// every restart is the next start, since plan restarts nothing.
func appliesAt(takes string) string {
	switch takes {
	case roster.RestartFresh, roster.RestartResume, roster.RestartAccount, roster.NextStart:
		return "applies at its next start"
	case roster.NextRound:
		return "applies at the next round"
	case roster.NextCompaction:
		return "applies at its next compaction"
	case roster.NextPlan:
		return "applies at the next plan"
	}
	return "applies: " + takes
}

// ConfigChanges are the keys of each running agent of w whose config now,
// its Effective, differs from the config its start recorded under d, and a
// warning for each running agent whose recorded config could not be read:
// unread is never unchanged (R5). An agent no start recorded a config for,
// a session skein did not start, has nothing to compare and is left out.
func ConfigChanges(ctx context.Context, w World, d paths.Dirs) ([]KeyChange, []string) {
	var out []KeyChange
	var unread []string
	for _, a := range w.Agents {
		if o := w.Observed[a.Name]; !o.Held || o.Dead {
			continue
		}
		was, err := startconfig.Started(ctx, d, w.Project, a.Name)
		switch {
		case errors.Is(err, startconfig.ErrNotStarted):
			continue
		case err != nil:
			unread = append(unread, fmt.Sprintf("%s: the config its start recorded is unread, so a key that changed since is not shown: %v", a.Name, err))
			continue
		}
		for _, c := range roster.Diff(was, a.Effective) {
			out = append(out, KeyChange{Agent: a.Name, Field: c.Field, Old: c.Old, New: c.New, Applies: c.Applies})
		}
	}
	return out, unread
}
