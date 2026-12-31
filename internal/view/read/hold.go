package read

// What holds an agent's next start back: a start skein-engine holds for this
// machine, or the ledger's queue line, the fleet's own limits.

import (
	"strings"
	"sync"
	"time"

	guardcontract "github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A hold is why a start waits, and since when.
type hold struct {
	reason string
	since  time.Time
}

// heldStarts is what skein-engine holds of the fleet's starts, by agent, or
// why it was not read.
type heldStarts struct {
	once sync.Once
	by   map[string]hold
	err  error
}

// heldNow is p's starts skein-engine holds, asked for once a request.
func (p *project) heldNow() (map[string]hold, error) {
	p.heldStarts.once.Do(func() {
		if p.w.r.cfg.HeldStarts == nil {
			return
		}
		rows, err := p.w.r.cfg.HeldStarts(p.w.ctx, p.f.Project)
		if err != nil {
			p.heldStarts.err = err
			return
		}
		p.heldStarts.by = make(map[string]hold, len(rows))
		for _, r := range rows {
			p.heldStarts.by[r.Agent] = hold{reason: r.Reason, since: r.Since}
		}
	})
	return p.heldStarts.by, p.heldStarts.err
}

// holdOn is the hold on the named agent's start that still stands:
// skein-engine's first, as status marks them, then the ledger's
// (spec.LedgerHoldingAt), as the last plan logged it. What could not be read
// holds nothing: common says it is unread.
func (p *project) holdOn(name string) (hold, bool) {
	by, _ := p.heldNow() //nolint:errcheck // common says it
	if h, ok := by[name]; ok {
		return h, true
	}
	if p.ledgerErr != nil {
		return hold{}, false
	}
	i, ok := spec.LedgerHoldingAt(p.ledger, name)
	if !ok {
		return hold{}, false
	}
	h := hold{reason: p.ledger[i].Reason}
	if since, ok := spec.LedgerHeldSince(p.ledger, name); ok {
		h.since = since
	}
	return h, true
}

// byLimit is whether an account's limit is what holds the start back.
func (h hold) byLimit() bool { return strings.HasPrefix(h.reason, guardcontract.LimitMark) }

// heldBy is the name of the guard whose refusal holds the named agent's
// start, read from the hold's reason, "" when none holds it or the words are
// no guard's.
func (p *project) heldBy(name string) string {
	h, ok := p.holdOn(name)
	if !ok || p.byName[name] == nil {
		return ""
	}
	return guardcontract.HoldGuard(h.reason)
}
