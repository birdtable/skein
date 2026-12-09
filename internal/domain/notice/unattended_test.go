package notice

import (
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stall is an info finding: builder-2 has made no progress, told to its
// lead as a message.
func stall() Ask {
	return Ask{Key: "builder-2|stalled|12:00", Agent: "builder-2", Lead: "shop-lead", Kind: formation.NoticeInfo,
		Text: "builder-2 is stalled", Agents: []string{"shop-lead"}}
}

// dialog is an ask: builder-2 has a dialog open, told to its lead as a
// message, and climbing to the operator after 20 minutes.
func dialog() Ask {
	a := waiting()
	a.Agents = []string{"shop-lead"}
	return a
}

// unattendedRoutes are the lead's inbox first, then the operator, for both
// kinds.
func unattendedRoutes() *formation.Notify {
	return &formation.Notify{Routes: []formation.NotifyRoute{
		{Kinds: []string{formation.NoticeAsk}, To: formation.ToLead, Channels: []string{formation.ChannelInbox}, Escalate: "20m"},
		toOperator("", formation.NoticeAsk, formation.NoticeInfo),
	}}
}

// In an unattended phase a dialog and a stall each reach the lead and no
// person: the operator's step is kept as a row held with the reason
// unattended, counted as its step, and closed with its ask.
//
// What it costs when this fails: a person nobody is watching for is pushed
// all night, or the lead never hears of an agent that is stuck.
func TestUnattendedADialogAndAStallReachTheLeadAndNoPerson(t *testing.T) {
	t.Parallel()
	f := newFleet()
	f.unattended = true
	n := unattendedRoutes()
	for _, at := range []time.Duration{0, 20 * time.Minute, time.Hour} {
		f.round(t, n, noon().Add(at), dialog(), stall())
	}
	for _, s := range f.sends {
		if s.to != "shop-lead" {
			t.Errorf("a send to %s while unattended: %+v", s.to, s)
		}
	}
	if len(f.sends) != 3 { // the dialog and the stall as messages, and the dialog's first step
		t.Errorf("sends: %+v", f.sends)
	}
	decide := dialog().Text + " " + DecideLine("builder-2", dialog().Key)
	if !slices.ContainsFunc(f.sends, func(s sent) bool { return s.text == decide }) {
		t.Errorf("the lead's message of the dialog does not say how to decide it, %q: %+v", decide, f.sends)
	}
	cut := 0
	for _, r := range f.store.All() {
		if r.To != formation.ToOperator {
			continue
		}
		cut++
		if r.State != spec.NoticeCut {
			t.Errorf("the operator's row is not cut: %+v", r)
		}
	}
	if cut != 2 {
		t.Errorf("the operator's rows: %d, want the dialog's step 2 and the stall's step 1", cut)
	}
	res := f.round(t, n, noon().Add(2*time.Hour)) // both answered
	if res.Closed != len(f.store.All()) {
		t.Errorf("closed %d of %d rows once the asks were gone", res.Closed, len(f.store.All()))
	}
}

// A kind the state's tell lists reaches the person while unattended, and a
// held row goes once the phase is attended again, while its ask is open.
//
// What it costs when this fails: tell does nothing, or an ask held through
// the night is lost when someone is watching again.
func TestUnattendedTellSendsItsKindsAndAnAttendedPhaseSendsWhatWasHeld(t *testing.T) {
	t.Parallel()
	f := newFleet()
	f.unattended, f.tell = true, []string{formation.NoticeAsk}
	n := unattendedRoutes()
	f.round(t, n, noon(), dialog(), stall())
	f.round(t, n, noon().Add(20*time.Minute), dialog(), stall())
	var asked, informed int
	for _, s := range f.sends {
		if s.to == formation.ToOperator && s.text == dialog().Text {
			asked++
		}
		if s.to == formation.ToOperator && s.text != dialog().Text {
			informed++
		}
	}
	if asked != 1 || informed != 0 {
		t.Fatalf("tell = [ask]: the operator got %d asks and %d infos, want 1 and 0: %+v", asked, informed, f.sends)
	}
	f.unattended = false
	before := len(f.sends)
	f.round(t, n, noon().Add(30*time.Minute), dialog(), stall())
	if len(f.sends) != before+1 || f.sends[before].to != formation.ToOperator {
		t.Errorf("attended again: the held stall was not sent: %+v", f.sends[before:])
	}
}
