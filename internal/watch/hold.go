package watch

// A push hold lifted: the gate refused an agent's push inside a hold of the
// phase file, recording the hold's id on its decision, and the hold has
// since left the file. The agent is told once, and nobody else: it waited
// on the hold without asking, and its push may go now.

import (
	"maps"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// HoldLifted is a lifted hold's finding.
const HoldLifted = "hold lifted"

// HoldsLifted are the findings of the agents whose last push a hold refused
// among events, where live, the ids of the holds in force, no longer holds
// it: one an agent, dated by that refusal, told to the agent alone. An
// agent a hold in force refused last is still held, whatever lifted before.
func HoldsLifted(events []spec.SpoolEvent, live []string) []Finding {
	last := map[string]spec.SpoolEvent{}
	for _, e := range events {
		if e.Agent == "" || e.Kind != spec.SpoolGuardDecision || e.Str(spec.KeyHold) == "" {
			continue
		}
		if p, ok := last[e.Agent]; !ok || !e.TS.Before(p.TS) {
			last[e.Agent] = e
		}
	}
	var out []Finding
	for _, agent := range slices.Sorted(maps.Keys(last)) {
		e := last[agent]
		id := e.Str(spec.KeyHold)
		if slices.Contains(live, id) {
			continue
		}
		out = append(out, Finding{Agent: agent, Kind: HoldLifted, Since: e.TS, Senders: []string{agent},
			Detail: "hold " + id + ", which refused your push, is out of the phase file"})
	}
	return out
}

// AnyHoldRefused is whether events hold a refusal under a hold, so a round
// reads the holds in force only when one may have lifted.
func AnyHoldRefused(events []spec.SpoolEvent) bool {
	return slices.ContainsFunc(events, func(e spec.SpoolEvent) bool {
		return e.Kind == spec.SpoolGuardDecision && e.Str(spec.KeyHold) != ""
	})
}
