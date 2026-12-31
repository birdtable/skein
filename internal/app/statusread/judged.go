package statusread

// What the night's verdict reads beyond the events: the notes each agent's
// inbox holds undelivered, the events not yet taken in, and the starts a
// person lifted the account's limit for. It only reads, and says what it could not.

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A HeldInbox is one agent's notes waiting undelivered: how many and since
// when, or why they could not be read, and then neither.
type HeldInbox struct {
	Agent  string
	Count  int
	Since  time.Time
	Unread string
}

// Judged is what Judged read.
type Judged struct {
	Held []HeldInbox
	// Unsent is each agent's latest event not yet taken in, UnsentErr why
	// they were not read.
	Unsent    map[string]time.Time
	UnsentErr string
	// PastLimit are the starts --past-limit let past a full account in the
	// span, by agent, where LedgerRead; LedgerErr says why not.
	PastLimit  map[string]int
	LedgerRead bool
	LedgerErr  string
}

// Judged reads the night's holds for agents, the span since..now.
func (r Reader) Judged(agents []string, since, now time.Time) Judged {
	var j Judged
	for _, a := range agents {
		w, err := inbox.WaitingFor(r.Dirs, r.Project, a)
		if err != nil {
			j.Held = append(j.Held, HeldInbox{Agent: a, Unread: err.Error()})
			continue
		}
		j.Held = append(j.Held, HeldInbox{Agent: a, Count: w.N, Since: w.Since})
	}
	u, err := unsent.Agents(r.Dirs.State, r.Project, now)
	j.Unsent = u
	if err != nil {
		j.UnsentErr = err.Error()
	}
	lines, bad, err := ledger.ReadPick(r.Dirs, r.Project, spec.LedgerPick{Since: since, Actions: []string{ledger.Started}})
	switch {
	case err != nil:
		j.LedgerErr = err.Error()
	case bad > 0:
		j.LedgerErr = fmt.Sprintf("%d lines of the history could not be read", bad)
	default:
		j.LedgerRead, j.PastLimit = true, map[string]int{}
		for _, l := range lines {
			if l.PastLimit && l.Action == ledger.Started && !l.At.Before(since) && !l.At.After(now) {
				j.PastLimit[l.Agent]++
			}
		}
	}
	return j
}
