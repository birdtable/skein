package loop

// What a read took from the ledger, kept with its world: a command that
// plans from a kept world reads these answers and asks the ledger only
// whether it moved past them, never for its every line.

import (
	"maps"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/plan"
)

// KeptLog is the ledger as a read's Log answered it, for each of its agents.
type KeptLog struct {
	Agents map[string]KeptAsks  `json:"agents"`
	Queued map[string]time.Time `json:"queued,omitempty"`
}

// KeptAsks is what the ledger answered of one agent.
type KeptAsks struct {
	Closed   bool        `json:"closed,omitempty"`
	Fresh    bool        `json:"fresh,omitempty"`
	Account  string      `json:"account,omitempty"`
	Asked    bool        `json:"asked,omitempty"`
	Finished bool        `json:"finished,omitempty"`
	Last     time.Time   `json:"last,omitzero"`
	Unended  []time.Time `json:"unended,omitempty"`
	Relinked string      `json:"relinked,omitempty"`
}

// keepLog is what log answers of each of agents.
func keepLog(log Log, agents []plan.Agent) *KeptLog {
	k := &KeptLog{Agents: make(map[string]KeptAsks, len(agents)), Queued: maps.Clone(log.QueuedSince())}
	for _, a := range agents {
		asked, finished := log.Ending(a.Name)
		r := log.Runs(a.Name)
		k.Agents[a.Name] = KeptAsks{Closed: log.Closed(a.Name), Fresh: log.Fresh(a.Name), Account: log.Account(a.Name),
			Asked: asked, Finished: finished, Last: r.Last, Unended: slices.Clone(r.Unended), Relinked: r.Relinked}
	}
	return k
}

// answers is whether k holds an answer for each of agents: a roster that
// gained one since k was kept has none, and is read live.
func (k *KeptLog) answers(agents []plan.Agent) bool {
	for _, a := range agents {
		if _, ok := k.Agents[a.Name]; !ok {
			return false
		}
	}
	return true
}

// Closed is what the ledger answered of agent's last line: false for an
// agent it kept nothing of, as the walk answers one with no line.
func (k *KeptLog) Closed(agent string) bool { return k.Agents[agent].Closed }

// Fresh is Closed's, of a queued start's fresh ask.
func (k *KeptLog) Fresh(agent string) bool { return k.Agents[agent].Fresh }

// Account is Closed's, of a queued start's account.
func (k *KeptLog) Account(agent string) string { return k.Agents[agent].Account }

// QueuedSince is a copy, as a reader may write into what it is handed.
func (k *KeptLog) QueuedSince() map[string]time.Time {
	out := maps.Clone(k.Queued)
	if out == nil {
		out = map[string]time.Time{}
	}
	return out
}

// Ending is Log's, as the ledger answered it.
func (k *KeptLog) Ending(agent string) (asked, finished bool) {
	a := k.Agents[agent]
	return a.Asked, a.Finished
}

// Runs is Log's, as the ledger answered it, a copy of its times.
func (k *KeptLog) Runs(agent string) plan.Runs {
	a := k.Agents[agent]
	return plan.Runs{Last: a.Last, Unended: slices.Clone(a.Unended), Relinked: a.Relinked}
}

// keptHost is h with its ledger read from what a kept world took of it.
type keptHost struct {
	Host
	log *KeptLog
}

// Log is the kept answers, asking the ledger nothing.
func (k keptHost) Log() (Log, error) { return k.log, nil }
