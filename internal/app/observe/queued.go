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
// and a pane the launcher read are left as they are, and so is every row
// while the ledger is unread. row is a row's name, and its state, why and
// note to write in place.
func MarkQueued[T any](d paths.Dirs, project string, rows []T, row func(*T) (name string, state, why, note *string)) {
	lines, _, err := ledger.Read(d, project)
	if err != nil {
		return
	}
	for i := range rows {
		name, st, why, note := row(&rows[i])
		switch contract.State(*st) {
		case contract.StoppedUnexpectedly, contract.Exited, contract.NotStarted:
		default:
			continue
		}
		if hold, ok := ledger.Holding(lines, name); ok {
			*st, *why, *note = string(contract.Queued), StatusWhy(hold.Reason), ""
		}
	}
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
func StatusWhy(reason string) string {
	why := strings.Replace(QueuedWhy(reason), "queued: cap ", "queued: skein.toml's cap ", 1)
	return strings.Replace(why, " of cap ", " of skein.toml's cap ", 1)
}
