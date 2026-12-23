package watch

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A turn that ended on a refused call is one finding to the lead, dated by
// the refusal and naming the tool and rule. A tool run since, or a turn end
// with no refusal, is none, and the finding's rows stay open for a day.
//
// What it costs when this fails: nobody is told a seat stopped on work it
// could not do, or its lead is told the same refusal every round.
func TestARefusedLastCallIsToldOnceToItsLead(t *testing.T) {
	t.Parallel()
	at := t0.Format(time.RFC3339Nano)
	end := spec.SpoolEvent{TS: t0.Add(time.Second), Agent: "shop-lead", Kind: spec.SpoolTurnEnd,
		Data: map[string]any{"refused": map[string]any{"tool": "Bash", "rule": "", "at": at}}}
	a := Agent{Name: "shop-lead", Parent: "hub", State: contract.Idle}
	got := refusedFindings(a, []spec.SpoolEvent{end})
	if len(got) != 1 || got[0].Lead != "hub" || got[0].Operator || !got[0].Since.Equal(t0) ||
		got[0].Detail != "02:00Z (Bash; rule not known)" {
		t.Fatalf("the finding: %+v", got)
	}
	for name, events := range map[string][]spec.SpoolEvent{
		"a tool since":   {end, {TS: t0.Add(time.Minute), Agent: "shop-lead", Kind: spec.SpoolToolBefore}},
		"a plain ending": {end, {TS: t0.Add(time.Minute), Agent: "shop-lead", Kind: spec.SpoolTurnEnd}},
	} {
		if f := refusedFindings(a, events); len(f) != 0 {
			t.Errorf("%s: %+v", name, f)
		}
	}
	key := "shop-lead|" + Refused + "|" + t0.Format(time.RFC3339)
	if !refusedKept(key, t0.Add(time.Hour)) || refusedKept(key, t0.Add(26*time.Hour)) {
		t.Errorf("the rows of %q are not kept for a day", key)
	}
}
