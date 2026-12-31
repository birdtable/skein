//go:build cgo

package store

// The keeping rule: how long each table of the record keeps a row, and why,
// one line a table, "table: rule". TestEveryTableHasAKeepingRule holds every
// table the record names to a line here, so a new table is a decision,
// never kept by default unsaid.

import "strings"

// keepingRules is the rule of every table, a line each.
const keepingRules = `
account_windows: written over as it changes: as large as what is so now, never swept
agent_configs: written over as it changes: as large as what is so now, never swept
agent_shown: written over as it changes: as large as what is so now, never swept
agent_state: written over as it changes: as large as what is so now, never swept
agent_versions: kept: what happened, written once; it grows with the work, not with time
anchors: kept for good: the ledger's chain, which a deleted row would break
api_calls: a session's detail, aged out at keep_days once its sums are in session_totals (Sweep)
artifacts: kept: what happened, written once; it grows with the work, not with time
backgrounds: kept: the store's own cursors, sums and versions, a row a thing they count
bindings: written over as it changes: as large as what is so now, never swept
checkpoints: a file gone or not read in edge_ok_days loses its checkpoint, and is read from its start if it grows again (sweepCheckpoints)
ci_waits: written over as it changes: as large as what is so now, never swept
app_looks: written over as it changes: as large as what is so now, never swept
probe_runs: written over as it changes: as large as what is so now, never swept
claims: kept: what happened, written once; it grows with the work, not with time
compactions: kept: what happened, written once; it grows with the work, not with time
config_parts: kept: what happened, written once; it grows with the work, not with time
config_starts: written over as it changes: as large as what is so now, never swept
config_versions: kept: what happened, written once; it grows with the work, not with time
content: kept while an event names it: an event's payload, aged out with the event
cost_lines: a session's detail, aged out at keep_days once its sums are in session_totals (Sweep)
database_sizes: kept: the store's own cursors, sums and versions, a row a thing they count
decisions: kept: what happened, written once; it grows with the work, not with time
deliveries: written over as it changes: as large as what is so now, never swept
engine_fleets: written over as it changes: as large as what is so now, never swept
engine_runs: written over as it changes: as large as what is so now, never swept
events: a session's events aged out at keep_days; skein's outside calls rolled up a day at a time, a successful call's rows deleted at edge_ok_days and a failed one's at edge_failed_days, the day's rollup kept for good (SweepEdges)
facts: kept: the store's own cursors, sums and versions, a row a thing they count
failures: kept: what happened, written once; it grows with the work, not with time
fleet_hosts: written over as it changes: as large as what is so now, never swept
fleet_orchestrator: written over as it changes: as large as what is so now, never swept
given_approvals: written over as it changes: as large as what is so now, never swept
given_config: written over as it changes: as large as what is so now, never swept
given_leases: written over as it changes: as large as what is so now, never swept
given_limits: written over as it changes: as large as what is so now, never swept
given_scopes: written over as it changes: as large as what is so now, never swept
holds: written over as it changes: as large as what is so now, never swept
host_queue: written over as it changes: as large as what is so now, never swept
host_timers: written over as it changes: as large as what is so now, never swept
inbox: a note kept until taken; a long note's file removed note_keep_days after (sweepNotes)
incidents: kept: what happened, written once; it grows with the work, not with time
instances: written over as it changes: as large as what is so now, never swept
job_runs: a heavy job's run trimmed to the machine's job history window
job_takes: kept: the store's own cursors, sums and versions, a row a thing they count
launches: written over as it changes: as large as what is so now, never swept
leases: kept: what happened, written once; it grows with the work, not with time
ledger: kept for good: the ledger's chain, which a deleted row would break
links: kept: what happened, written once; it grows with the work, not with time
machine_room: written over as it changes: as large as what is so now, never swept
machines: kept: what happened, written once; it grows with the work, not with time
messages: kept: what happened, written once; it grows with the work, not with time
meta: kept: the store's own cursors, sums and versions, a row a thing they count
notices: written over as it changes: as large as what is so now, never swept
now_lines: kept: the store's own cursors, sums and versions, a row a thing they count
now_work: kept: the store's own cursors, sums and versions, a row a thing they count
outbox: written over as it changes: as large as what is so now, never swept
outcomes: kept: the store's own cursors, sums and versions, a row a thing they count
prices: kept: the names and values the facts point at
projects: written over as it changes: as large as what is so now, never swept
proofs: kept: what happened, written once; it grows with the work, not with time
queue: written over as it changes: as large as what is so now, never swept
received: kept: the store's own cursors, sums and versions, a row a thing they count
runs: kept: what happened, written once; it grows with the work, not with time
sends: trimmed to the send window an agent is counted over
session_totals: kept: the store's own cursors, sums and versions, a row a thing they count
sessions: kept: what happened, written once; it grows with the work, not with time
source_precedence: kept: the store's own cursors, sums and versions, a row a thing they count
sources: kept: the names and values the facts point at
starts: kept: the store's own cursors, sums and versions, a row a thing they count
steps: a session's detail, aged out at keep_days once its sums are in session_totals (Sweep)
timers: written over as it changes: as large as what is so now, never swept
tombstones: kept for good: the ledger's chain, which a deleted row would break
tool_calls: a session's detail, aged out at keep_days once its sums are in session_totals (Sweep)
tool_kinds: kept: the store's own cursors, sums and versions, a row a thing they count
upkeep_settings: written over as it changes: as large as what is so now, never swept
work: kept: the store's own cursors, sums and versions, a row a thing they count
work_items: kept: what happened, written once; it grows with the work, not with time
`

// keeping is keepingRules by table.
func keeping() map[string]string {
	out := map[string]string{}
	for line := range strings.SplitSeq(strings.TrimSpace(keepingRules), "\n") {
		name, rule, _ := strings.Cut(line, ": ")
		out[name] = rule
	}
	return out
}
