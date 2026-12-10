package engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// DownLine is what skein engine prints, alone, where the Engine does not run.
const DownLine = "The Engine isn't running. Start it: skein engine start --apply"

// FleetLook is one fleet in `skein engine --json`: LastRoundS is how many
// seconds ago its last round finished, nil where none is read.
type FleetLook struct {
	Name       string `json:"name"`
	Kept       bool   `json:"kept"`
	LastRoundS *int   `json:"last_round_s"`
	BusyS      *int   `json:"busy_s"`
	BusyWith   string `json:"busy_with,omitempty"`
	Since      string `json:"since,omitempty"`
	Ends       int    `json:"ends,omitempty"`
}

// Looked is `skein engine --json`: AnswerMS is how long the Engine took to
// answer, and a field it holds no reading of is null (R5), with why in Unread.
type Looked struct {
	Since    string      `json:"since"`
	AnswerMS int         `json:"answer_ms"`
	Fleets   []FleetLook `json:"fleets"`
	Jobs     []any       `json:"jobs"`
	HookP99  *int        `json:"hook_p99_ms"`
	Waiting  []any       `json:"waiting"`
	Unread   []string    `json:"unread,omitempty"`

	run  spec.EngineOwnRun
	keep []spec.Keeping
	kerr error
	now  time.Time
}

// Look reads the Engine's own run and its fleets' keeping state. A socket
// that does not answer is spec.ErrEngineDown; a fleets' read that fails is
// said in Unread and leaves the rest.
func Look(ctx context.Context, l spec.EngineLook, clock func() time.Time) (Looked, error) {
	t0 := clock()
	run, err := l.OwnRun(ctx)
	answered := clock().Sub(t0)
	if err != nil {
		return Looked{}, err
	}
	out := Looked{Since: run.StartedAt.UTC().Format(time.RFC3339), AnswerMS: int(answered.Milliseconds()), Fleets: []FleetLook{}, run: run}
	out.keep, out.kerr = l.Keeping(ctx)
	if out.kerr != nil {
		out.Unread = append(out.Unread, "fleets: "+out.kerr.Error())
	}
	out.now = clock()
	for _, k := range out.keep {
		f := FleetLook{Name: k.Fleet, Kept: k.State == spec.KeepingKept, Since: k.Since.UTC().Format(time.RFC3339), Ends: k.Ends}
		if k.LastRound != nil {
			s := int(out.now.Sub(*k.LastRound).Seconds())
			f.LastRoundS = &s
		}
		out.Fleets = append(out.Fleets, f)
	}
	return out, nil
}

// IsDown is whether err says the Engine does not run.
func IsDown(err error) bool { return errors.Is(err, spec.ErrEngineDown) }

// Lines is the plain-words block.
func (o Looked) Lines() []string {
	ls := []string{fmt.Sprintf("The Engine is running, since %s · answered in %d ms", o.run.StartedAt.Local().Format("15:04"), o.AnswerMS), "Fleets it keeps"}
	switch {
	case o.kerr != nil:
		ls = append(ls, fmt.Sprintf("  unread: %v", o.kerr))
	case len(o.keep) == 0:
		ls = append(ls, "  none handed to it")
	}
	for _, k := range o.keep {
		ls = append(ls, fmt.Sprintf("  %-8s %s", k.Fleet, o.fleetWords(k)))
	}
	return append(ls, "Background", "  unread: this skein reads none of the Engine's jobs", "Waiting", "  unread: this skein reads none of the Engine's queues")
}

// fleetWords says k in the block's words.
func (o Looked) fleetWords(k spec.Keeping) string {
	switch {
	case k.State == spec.KeepingHeld:
		return fmt.Sprintf("stopped keeping at %s, after it ended %d times (see engine.log)", k.Since.Local().Format("15:04"), k.Ends)
	case k.LastRound == nil:
		return "last round unread"
	}
	return "last round " + age(o.now.Sub(*k.LastRound)) + " ago"
}

// age is d in whole seconds under two minutes, else in whole minutes.
func age(d time.Duration) string {
	if d < 2*time.Minute {
		return fmt.Sprintf("%d s", int(d.Seconds()))
	}
	return fmt.Sprintf("%d min", int(d.Minutes()))
}
