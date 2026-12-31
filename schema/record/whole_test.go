package record

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// twelveTwo are 12.2's tables: twenty-seven fact tables and the reference
// prices; 12.2's rollup minutes is a view. Large content is content, listed apart.
// sources and checkpoints are among the twenty-seven, registered as
// reference: what the facts point at.
var twelveTwo = []string{
	"agent_versions", "anchors", "api_calls", "artifacts", "checkpoints", "claims", "compactions",
	"config_parts", "config_versions", "cost_lines", "decisions", "events", "failures", "incidents",
	"leases", "ledger", "links", "machines", "messages", "proofs", "runs", "sessions", "sources",
	"steps", "tombstones", "tool_calls", "work_items",
	"prices",
}

// auxiliary are the tables the store keeps for itself, apart from 12.2:
// ten of today's index, job_takes, source_precedence, the
// store's facts and its measure of its own databases' sizes.
var auxiliary = []string{
	"backgrounds", "meta", "job_takes", "now_lines", "now_work", "outcomes", "received", "session_totals",
	"starts", "tool_kinds", "work", "source_precedence", "facts", "database_sizes",
}

// live are the tables of what is so now, apart from 12.2: who orchestrates
// a fleet, its queue and timers, each agent's state, its sends, its waits on
// CI and its notices, the Host's timers and held starts, the machine's
// room, what a Host was last given, the sessions its starts launched and
// the instances its runs made, which session each agent is, and the link:
// the fleet's hosts, its deliveries and a Host's outbox and inbox.
//
//nolint:gochecknoglobals // the test's data, read only
var live = []string{"fleet_orchestrator", "queue", "timers", "agent_state", "agent_shown", "sends", "ci_waits", "probe_runs", "app_looks", "notices", "host_timers", "host_queue", "machine_room", "account_windows", "engine_fleets", "projects", "engine_runs", "job_runs", "upkeep_settings",
	"given_config", "given_leases", "given_limits", "given_approvals", "given_scopes", "launches", "instances", "holds", "bindings", "agent_configs", "config_starts",
	"fleet_hosts", "deliveries", "outbox", "inbox"}

// stored are the tables of large content, apart from 12.2, which kept it
// as files: a payload kept once by its hash.
//
//nolint:gochecknoglobals // the test's data, read only
var stored = []string{"content"}

// Principle 2's exceptions: a fact table carries source_id and at_offset,
// where it came from and where in it, but these do not, each for its
// reason. Neither: rows kept from the roster, a ledger of their own, or
// derived from other facts rather than read from a source line. source_id
// alone: a row read from a source as a whole, not from one line of it.
var (
	noSource = map[string]string{
		"agent_versions":  "its intervals come from the roster, not a source line",
		"anchors":         "the chain's own row, written by the store",
		"config_parts":    "a configuration version's parts, hashed from the files",
		"config_versions": "hashed from the configuration files, not read from a line",
		"cost_lines":      "derived from a step's calls by the cause rule",
		"incidents":       "raised by the store from decisions and events",
		"leases":          "the store's own grant of a slot",
		"machines":        "declared in machine.toml",
		"messages":        "joined from a tool call and its receipt, keyed by the action",
		"runs":            "decided from events by the run rule",
		"tombstones":      "the store's record of what it erased",
	}
	sourceNoOffset = map[string]string{
		"decisions":  "read from a source, its line the guard's own event",
		"links":      "read from the forge or the ledger as a whole",
		"proofs":     "a verdict read from a run log, its line kept in evidence_pointer",
		"sessions":   "a session read from its transcript as a whole",
		"work_items": "an item read from its pattern's source as a whole",
	}
)

// runtimeNeutral are the tables a second runtime fills as the first does:
// each keeps the runtime's own detail in native, never in a column of its
// own (ruling 53).
var runtimeNeutral = []string{"sessions", "steps", "api_calls", "tool_calls", "messages", "agent_versions", "artifacts", "events"}

// openKinds are the columns 12.5 leaves open: a word a template or a
// runtime names, which no CHECK list may close.
var openKinds = [][2]string{
	{"events", "kind"}, {"runs", "outcome_kind"}, {"artifacts", "kind"}, {"proofs", "claim"},
	{"proofs", "verdict"}, {"ledger", "action"}, {"sources", "kind"}, {"sessions", "end"},
	{"agent_state", "launcher"}, {"timers", "action"},
}

// wholeFaults are what is wrong with tables as the whole schema: the count
// and the names, principle 2, and native on every runtime-neutral table.
func wholeFaults(tables []Table) []string {
	var out []string
	by := map[string]Table{}
	var main, aux, now, kept []string
	for _, t := range tables {
		by[t.Name] = t
		switch {
		case slices.Contains(stored, t.Name):
			kept = append(kept, t.Name)
		case t.Kind == Auxiliary:
			aux = append(aux, t.Name)
		case t.Kind == Live:
			now = append(now, t.Name)
		default:
			main = append(main, t.Name)
		}
	}
	out = append(out, sameNames("12.2's tables", main, twelveTwo)...)
	out = append(out, sameNames("the auxiliary tables", aux, auxiliary)...)
	out = append(out, sameNames("the live tables", now, live)...)
	out = append(out, sameNames("the tables of large content", kept, stored)...)
	if _, ok := by["minutes"]; ok {
		out = append(out, "minutes is a table; it is a view, summed when read")
	}
	if t, ok := by["prices"]; ok && t.Kind != Reference {
		out = append(out, "prices is "+string(t.Kind)+", not reference")
	}
	for _, t := range tables {
		if t.Kind != Fact {
			continue
		}
		src, off := has(t, "source_id"), has(t, "at_offset")
		_, neither := noSource[t.Name]
		_, srcOnly := sourceNoOffset[t.Name]
		switch {
		case neither && (src || off):
			out = append(out, fmt.Sprintf("%s is listed as carrying neither source_id nor at_offset, and carries source_id %v, at_offset %v", t.Name, src, off))
		case srcOnly && (!src || off):
			out = append(out, fmt.Sprintf("%s is listed as carrying source_id alone, and carries source_id %v, at_offset %v", t.Name, src, off))
		case !neither && !srcOnly && (!src || !off):
			out = append(out, fmt.Sprintf("fact table %s carries source_id %v and at_offset %v, and principle 2 wants both or a stated exception", t.Name, src, off))
		}
	}
	for _, name := range runtimeNeutral {
		if t, ok := by[name]; !ok || !has(t, "native") {
			out = append(out, fmt.Sprintf("runtime-neutral table %s has no native column (ruling 53)", name))
		}
	}
	return out
}

// openKindFaults are the open columns that are missing or carry a CHECK.
func openKindFaults(tables []Table) []string {
	by := map[string]Table{}
	for _, t := range tables {
		by[t.Name] = t
	}
	var out []string
	for _, oc := range openKinds {
		t, ok := by[oc[0]]
		i := slices.IndexFunc(t.Columns, func(c Column) bool { return c.Name == oc[1] })
		switch {
		case !ok || i < 0:
			out = append(out, fmt.Sprintf("%s.%s, an open kind, is not in the registry", oc[0], oc[1]))
		case t.Columns[i].Check != "":
			out = append(out, fmt.Sprintf("%s.%s is an open kind (12.5), and carries CHECK (%s)", oc[0], oc[1], t.Columns[i].Check))
		}
	}
	return out
}

func has(t Table, column string) bool {
	return slices.ContainsFunc(t.Columns, func(c Column) bool { return c.Name == column })
}

// sameNames is what differs between got and want, as names.
func sameNames(what string, got, want []string) []string {
	var out []string
	for _, n := range want {
		if !slices.Contains(got, n) {
			out = append(out, what+" lack "+n)
		}
	}
	for _, n := range got {
		if !slices.Contains(want, n) {
			out = append(out, what+" hold "+n+", which the list does not")
		}
	}
	if len(got) != len(want) {
		out = append(out, fmt.Sprintf("%s are %d, want %d", what, len(got), len(want)))
	}
	return out
}

// The registry is the whole schema once every table is in: 12.2's 29
// tables, twenty-seven of fact with minutes and prices, and the auxiliary,
// live and large content ones listed apart; every fact table carries source_id and
// at_offset or is a stated exception (principle 2); every runtime-neutral
// table has native (ruling 53). Planted faults show each check bites.
//
// What it costs when this fails: a table lands without its source, so a
// row can't be traced to the line it came from, or a second runtime's
// detail gets a column of its own and the schema becomes one runtime's.
func TestTheWholeSchema(t *testing.T) {
	tables := Tables()
	for _, f := range wholeFaults(tables) {
		t.Error(f)
	}
	if n := len(tables); n != len(twelveTwo)+len(auxiliary)+len(live)+len(stored) {
		t.Errorf("the registry holds %d tables, want %d", n, len(twelveTwo)+len(auxiliary)+len(live)+len(stored))
	}
	planted := slices.Clone(tables)
	for i, tb := range planted {
		switch tb.Name {
		case "tool_calls":
			tb.Columns = slices.DeleteFunc(slices.Clone(tb.Columns), func(c Column) bool { return c.Name == "native" })
		case "steps":
			tb.Columns = slices.DeleteFunc(slices.Clone(tb.Columns), func(c Column) bool { return c.Name == "at_offset" })
		}
		planted[i] = tb
	}
	planted = append(planted, Table{Name: "zz_extra", Kind: Fact, Columns: []Column{{Name: "id", Type: Text}}})
	got := strings.Join(wholeFaults(planted), "\n")
	for _, want := range []string{"runtime-neutral table tool_calls has no native column", "fact table steps carries source_id true and at_offset false",
		"12.2's tables hold zz_extra", "fact table zz_extra carries source_id false"} {
		if !strings.Contains(got, want) {
			t.Errorf("a planted fault is not found, %q, in:\n%s", want, got)
		}
	}
}

// The columns 12.5 leaves open carry no CHECK list: a CHECK on
// events.kind is refused, naming the column.
//
// What it costs when this fails: a team's own event kind, or a template's
// outcome word, is refused by the store it should land in.
func TestOpenKindsHaveNoCheck(t *testing.T) {
	tables := Tables()
	for _, f := range openKindFaults(tables) {
		t.Error(f)
	}
	planted := slices.Clone(tables)
	for i, tb := range planted {
		if tb.Name != "events" {
			continue
		}
		tb.Columns = slices.Clone(tb.Columns)
		for j := range tb.Columns {
			if tb.Columns[j].Name == "kind" {
				tb.Columns[j].Check = "kind IN ('a')"
			}
		}
		planted[i] = tb
	}
	if got := strings.Join(openKindFaults(planted), "\n"); !strings.Contains(got, "events.kind is an open kind (12.5), and carries CHECK (kind IN ('a'))") {
		t.Errorf("a CHECK on events.kind is not refused: %q", got)
	}
}
