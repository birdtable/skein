package cmd

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/state"
	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
)

// sessionsHeldTwice is a warning for each session id that more than one live
// process holds, in any home: both append to one transcript. What
// could not be read is not a warning here; the homes' own lines say it.
func sessionsHeldTwice(ctx context.Context, homes []spec.Home) []string {
	reads := sessions(ctx, homes).Reads
	seen := map[string]bool{}
	var out []string
	for _, rd := range reads {
		id := rd.Record.SessionID
		if rd.Err != nil || id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if n := statecontract.Several(state.Holders(reads, id, proc.Alive)); n != "" {
			out = append(out, fmt.Sprintf("session %s: %s, one of them resumed by hand", id[:min(8, len(id))], strings.TrimPrefix(n, "session held by ")))
		}
	}
	return out
}

// untrustedIn is the untrusted repo root of dir in the home labelled label,
// "" when that home is not among homes. A seam for the tests.
var untrustedIn = spec.UntrustedIn

// unacceptedNote is what --apply does about a mode's acceptance a home has
// not made. A seam for the tests.
var unacceptedNote = spec.UnacceptedNote

// inboundHeld is plan.Inbound for the roster at file, read as plan reads it:
// a child whose parent's messages Claude will hold, and each
// stand-down that runs unread, in status's words. A roster that
// does not load says nothing here: placeRoster says it.
func inboundHeld(ctx context.Context, d paths.Dirs, file string) []string {
	if _, err := os.Stat(file); file == "" || err != nil {
		return nil
	}
	fl, _, err := openFleetQuiet(d, file) //nolint:contextcheck // the registry bounds its own wait on the Engine
	if err != nil {
		return nil
	}
	if fl.read(ctx); fl.World.Unread != "" {
		return nil
	}
	return append(fl.inbound(ctx), plan.UnreadAll(fl.Roster, fl.World, fleetNow())...)
}

// readContract is the latest contract.mismatch of each agent of the roster at
// file, in the spool's last week, oldest agent name first. Read only; what the
// spool could not read is added to unread (R5).
func readContract(d paths.Dirs, file string, now time.Time, unread []string) ([]DoctorContract, []string) {
	out := []DoctorContract{}
	if _, err := os.Stat(file); file == "" || err != nil {
		return out, unread
	}
	mp, err := machine.ConfigPath(d)
	if err != nil {
		return out, unread
	}
	t, err := config.Load(config.Paths{Roster: file, Machine: mp, Dirs: d})
	if err != nil || t.Formation == nil {
		return out, unread // placeRoster says it does not load
	}
	rd, err := statusread.Wired(d, t.Formation.Project, now.Add(-contractWindow), now)
	if err != nil {
		return out, append(unread, "the events: "+err.Error())
	}
	for _, u := range rd.Unread {
		unread = append(unread, u)
	}
	latest := map[string]event.Event{}
	for _, e := range rd.Events { // oldest first, so the last wins
		if e.Kind == event.ContractMismatch {
			latest[e.Agent] = e
		}
	}
	for agent, e := range latest {
		b, bin := e.Str("brief"), e.Str("binary")
		out = append(out, DoctorContract{Agent: agent, Brief: b, Binary: bin, At: e.TS, Fix: contractFix(agent, b, bin)})
	}
	slices.SortFunc(out, func(a, b DoctorContract) int { return strings.Compare(a.Agent, b.Agent) })
	return out, unread
}

// contractFix says what ends a mismatch: a brief older than its binary is
// written again by a fresh start; a binary older than its brief is replaced.
func contractFix(agent, brief, binary string) string {
	bn, err1 := strconv.Atoi(brief)
	hn, err2 := strconv.Atoi(binary)
	switch {
	case err1 != nil || err2 != nil:
		return "the versions could not be compared: restart " + agent + " --fresh, then make install on the host"
	case bn < hn:
		return "restart " + agent + " --fresh to brief it again"
	default:
		return "the binary is older: make install"
	}
}
