//go:build cgo

package perf

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// toolKey is the field naming a tool call's tool.
const toolKey = "tool"

// hookSrc is what an event a hook told says it came from.
const hookSrc = "hook"

// recentKind is one kind of a live fleet's day of events: its share of
// them, in thousandths, and the fields it carries, drawn from r.
type recentKind struct {
	kind  string
	share int
	data  func(r *rand.Rand, a, i int) map[string]any
}

// recentKinds are a live fleet's day as its kinds share it, and each
// kind's fields at their sizes: about 105 bytes of field JSON an event,
// tool.before, tool.after and forge.call three in four of them, as a
// 42-agent fleet's last 24 h held them.
func recentKinds() []recentKind {
	tool := func(r *rand.Rand) string { return pick(r, tools()) }
	use := func(a, i int) string { return fmt.Sprintf("toolu_%03d%020d", a, i) }
	return []recentKind{
		{spec.SpoolToolBefore, 300, func(r *rand.Rand, a, i int) map[string]any {
			return map[string]any{toolKey: tool(r), "target": string(text(r, 40+r.IntN(160))), "use_id": use(a, i)}
		}},
		{spec.SpoolToolAfter, 293, func(r *rand.Rand, a, i int) map[string]any {
			return map[string]any{toolKey: tool(r), "use_id": use(a, i), "ok": true, "result_bytes": float64(r.IntN(40000))}
		}},
		{spec.SpoolForgeCall, 175, func(r *rand.Rand, _, _ int) map[string]any {
			return map[string]any{"api": pick(r, []string{"pr view", "issue view", "run list", "pr list"}), "write": false}
		}},
		{spec.SpoolSample, 70, func(r *rand.Rand, _, _ int) map[string]any {
			return map[string]any{"footprint": float64(200<<20 + r.IntN(300<<20))}
		}},
		{spec.SpoolTurnStart, 60, func(r *rand.Rand, _, _ int) map[string]any {
			return map[string]any{"head": string(text(r, 120+r.IntN(100))), "prompt_sha": fmt.Sprintf("%016x", r.Uint64())}
		}},
		{spec.SpoolTurnEnd, 40, func(r *rand.Rand, _, _ int) map[string]any {
			return map[string]any{"usage": map[string]any{"input": float64(r.IntN(9000)), "output": float64(r.IntN(4000)), "cache_read": float64(r.IntN(200000))}}
		}},
		{spec.SpoolNative, 33, func(r *rand.Rand, _, _ int) map[string]any {
			return map[string]any{"file": "/work/" + string(text(r, 60))}
		}},
		{spec.SpoolAttention, 23, func(_ *rand.Rand, _, _ int) map[string]any {
			return map[string]any{"why": "idle", "type": "idle_prompt"}
		}},
		{spec.SpoolSubagentEnd, 6, func(_ *rand.Rand, _, _ int) map[string]any { return map[string]any{"agent_type": "Explore"} }},
	}
}

// AppendRecentEvents appends s.Recent events of each of s's agents to the
// fleet's database at path, dated over the 24 h before now, each in its
// agent's bound session: the day a round's window holds, which the
// history's days, dated from Epoch, never reach. It is written at the
// run's own time, after the cache, as AppendFleetLedger is, and answers
// how many it appended.
func AppendRecentEvents(ctx context.Context, path string, s FleetDB, now time.Time) (int, error) {
	if s.Recent < 1 {
		return 0, nil
	}
	w, err := store.OpenWriter(ctx, path)
	if err != nil {
		return 0, err
	}
	r := rand.New(rand.NewPCG(s.Seed, 4984)) //nolint:gosec // a made-up fleet: one seed, one day
	n := 0
	for a := range s.Agents {
		day := recentDay(r, s, a, now)
		puts := make([]store.EventPut, 0, len(day))
		for _, e := range day {
			puts = append(puts, store.EventPut{Event: e})
		}
		if err := w.PutEvents(ctx, puts); err != nil {
			return n, errors.Join(fmt.Errorf("perf: %s's recent events: %w", agentName(a), err), w.Close())
		}
		n += len(puts)
	}
	return n, w.Close()
}

// recentDay is agent a's s.Recent events over the 24 h before now, oldest
// first, each in its bound session, drawn from r.
func recentDay(r *rand.Rand, s FleetDB, a int, now time.Time) []spec.SpoolEvent {
	kinds := recentKinds()
	from := now.Add(-24 * time.Hour)
	out := make([]spec.SpoolEvent, 0, s.Recent)
	for i := range s.Recent {
		k := drawKind(r, kinds)
		out = append(out, spec.SpoolEvent{V: 1, ID: fmt.Sprintf("rc-%03d-%06d", a, i), Project: s.fleet(), Machine: Machine,
			Agent: s.name(a), Session: fmt.Sprintf("00000000-0000-4000-8000-%012d", a), Kind: k.kind, Src: hookSrc,
			TS:   from.Add(time.Duration(i)*24*time.Hour/time.Duration(s.Recent) + time.Duration(r.IntN(1000))*time.Millisecond),
			Data: k.data(r, a, i)})
	}
	return out
}

// drawKind is one of kinds, drawn by their shares.
func drawKind(r *rand.Rand, kinds []recentKind) recentKind {
	total := 0
	for _, k := range kinds {
		total += k.share
	}
	x := r.IntN(total)
	for _, k := range kinds {
		if x < k.share {
			return k
		}
		x -= k.share
	}
	return kinds[len(kinds)-1]
}
