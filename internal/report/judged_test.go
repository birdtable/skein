package report

import (
	"slices"
	"testing"
)

// The night's verdict is an exit code a script reads. What it costs when this
// fails: a night with a dialog nobody answered ends 0, or one whose records
// could not be read is called clean, and the first unattended night is signed
// off on what nobody saw.
func TestTheNightsVerdictCodes(t *testing.T) {
	t.Parallel()
	zero := 0
	read := func() Report {
		r := Report{Since: since, Until: now, PastLimitStarts: &zero, Dialogs: Dialogs{Agents: []DialogCount{}}}
		r.Numbers.Fleet.LimitsHit = &zero
		return r
	}
	for name, tc := range map[string]struct {
		mutate func(*Report)
		code   int
		reason string
	}{
		"everything read and nothing open": {func(*Report) {}, CheckClean, ""},
		"a dialog nobody answered": {func(r *Report) {
			r.Dialogs.Agents = []DialogCount{{Agent: "builder-2", Opened: 1, Open: 1}}
		}, CheckOpen, "1 dialogs stand unanswered"},
		"events that could not be read": {func(r *Report) {
			r.Dialogs.Unread = "the events were not read whole"
		}, CheckUnread, "dialogs: the events were not read whole"},
		"unread beside an open dialog": {func(r *Report) {
			r.PastLimitStarts = nil
			r.Dialogs.Agents = []DialogCount{{Agent: "builder-2", Opened: 1, Open: 1}}
		}, CheckUnread, "1 dialogs stand unanswered"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := read()
			tc.mutate(&r)
			v := r.Check(0)
			if v.Code != tc.code || v.Clean != (tc.code == CheckClean) {
				t.Fatalf("code %d clean %v, want %d: %v", v.Code, v.Clean, tc.code, v.Reasons)
			}
			if tc.reason != "" && !slices.Contains(v.Reasons, tc.reason) {
				t.Errorf("reasons lack %q: %v", tc.reason, v.Reasons)
			}
		})
	}
}

// A night left open by stuck agents names them: "9 agents still stuck" sent a
// person to read the whole report to find out which nine.
func TestTheStuckReasonNamesEachStuckAgent(t *testing.T) {
	t.Parallel()
	zero := 0
	r := Report{Since: since, Until: now, PastLimitStarts: &zero, Dialogs: Dialogs{Agents: []DialogCount{}}}
	r.Numbers.Fleet.LimitsHit = &zero
	r.Stalls = []Item{
		{Agent: "hub", What: "still silent for 30m"},
		{Agent: "builder-2", What: "still waiting on permission for 40m"},
		{Agent: "builder-3", What: "waiting on permission for 5m"},
		{Agent: "hub", What: "still silent for 31m"},
	}
	want := "2 agents still stuck: builder-2, hub"
	if v := r.Check(0); !slices.Contains(v.Reasons, want) {
		t.Errorf("reasons lack %q: %v", want, v.Reasons)
	}
}
