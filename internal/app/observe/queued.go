package observe

import (
	"strings"

	guardcontract "github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// MarkQueued says queued, with the plan's reason, of each row of project's
// whose hold the ledger under d says still stands: plan queued it, and
// nothing has started it since. It read as how its last run ended, stopped
// unexpectedly or exited, while plan said "queued 1st: cap 4 reached"
// (G-353). Status's own read alone: the plan's report keeps the run's end,
// which its restart reads. A person's stop, a live session, an unread state
// of one that may run and a pane the launcher read are left as they are, and
// so is every row while the ledger is unread. row is a row's name, whether its process is
// gone though its state is unknown (observed.Answer.Gone), and its state,
// why and note to write in place. The ledger is read as Holds reads it.
func MarkQueued[T any](d paths.Dirs, project string, rows []T, row func(*T) (name string, gone bool, state, why, note *string)) {
	holding, err := Holds(d, project)
	if err != nil {
		return
	}
	for i := range rows {
		name, gone, st, why, note := row(&rows[i])
		MarkHold(gone, st, why, note, func() (string, bool) { return holding(name) })
	}
}

// ByHold is d, an agent's state once its pane was read (ByPane), as the hold
// on its next start leaves it: queued, with the hold's reason, where it runs
// nothing, and d itself anywhere else. held is that hold's reason, false for
// none, asked only of an agent that is down. gone is whether its process is
// gone though its state is unknown (observed.Answer.Gone). Status and the
// app both take queued from here.
func ByHold(d contract.Derived, gone bool, held func() (reason string, ok bool)) contract.Derived {
	if !down(d.State, gone) {
		return d
	}
	reason, ok := held()
	if !ok {
		return d
	}
	return contract.Derived{State: contract.Queued, Why: QueuedWhy(reason)}
}

// MarkHold is ByHold written over a status row's state, why and note, in
// status's words (StatusWhy).
func MarkHold(gone bool, st, why, note *string, held func() (reason string, ok bool)) {
	was := contract.State(*st)
	if d := ByHold(contract.Derived{State: was}, gone, held); d.State != was {
		*st, *why, *note = string(d.State), capNamed(d.Why), ""
	}
}

// down is whether a row at st runs nothing, so a held start of it reads
// queued: an unknown one only where its process is gone.
func down(st contract.State, gone bool) bool {
	return st == contract.StoppedUnexpectedly || st == contract.Exited || st == contract.NotStarted || gone && st == contract.Unknown
}

// Holds is the reason of the hold on an agent of project's that the ledger
// under d says stands, false for none. The ledger is taken through this
// process's index (ledger.TakeNow), which asks only for the lines past its
// last read, or past the state it was seeded with; only where it answers for
// none are the lines walked.
func Holds(d paths.Dirs, project string) (func(agent string) (string, bool), error) {
	t := ledger.TakeNow(d, project)
	if t.Err != nil {
		return nil, t.Err
	}
	if x, ok := t.Folds(); ok {
		return x.Holding, nil
	}
	return func(agent string) (string, bool) {
		hold, ok := ledger.Holding(t.Lines, agent)
		return hold.Reason, ok
	}, nil
}

// QueuedWhy is a queued agent's why, from the reason of the hold the ledger
// says stands: "queued until <when>" for an account's limit, else "queued:
// <the plan's reason>", the words plan printed when it queued it. "" for no
// reason. Status and the view say it alike.
func QueuedWhy(reason string) string {
	if rest, limit := strings.CutPrefix(reason, guardcontract.LimitMark); limit {
		rest, _, _ = strings.Cut(rest, ", and ")
		return "queued until " + rest
	}
	if reason != "" {
		return "queued: " + reason
	}
	return ""
}

// StatusWhy is QueuedWhy as status says it, naming the cap: the guard's
// "cap" is skein.toml's, which a team's share is of too, so a person reads
// it apart from the machine cap. The view keeps QueuedWhy's words, which
// the page reads.
func StatusWhy(reason string) string { return capNamed(QueuedWhy(reason)) }

func capNamed(why string) string {
	why = strings.Replace(why, "queued: cap ", "queued: skein.toml's cap ", 1)
	return strings.Replace(why, " of cap ", " of skein.toml's cap ", 1)
}
