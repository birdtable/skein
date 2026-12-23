package plan

import (
	"context"
	"errors"
	"strings"
	"testing"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A start whose session another account wrote, in the same home, never sits
// at the runtime's dialog unseen: account_dialog = fresh starts it fresh,
// resume resumes it past the dialog by the runtime's own switch, and report
// resumes into it, and Apply tells the agent's lead as the session opens,
// naming the agent, its kind and the dialog, through its inbox and never a
// person. An agent with no lead is said on the ledger, and a start that did
// not launch tells no one.
//
// What it costs when this fails: an agent sits at "This session belongs to
// another account" between its session and its brief, and nobody hears of it
// until a person reads its screen.
func TestAStartIntoTheAccountDialogIsAvoidedOrToldToItsLead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const s1 = "918a89bc-1111-4111-8111-111111111111"
	obs := Observed{Session: s1, Conversation: spec.Yes, Home: "main", Account: "work"}
	plan := func(dialog, parent string) (Action, Agent) {
		a := agent("builder-2", "builder", "", parent, 0, 0)
		a.Effective.AccountDialog = dialog
		w := World{Project: "acme", Agents: []Agent{a}, Observed: map[string]Observed{a.Name: obs},
			Pick: func(string) (spec.Account, error) {
				return spec.Account{Home: "main", Label: "play", Switched: true}, nil
			}}
		return Make(ctx, w, guards(9), t0).Actions[0], a
	}
	for _, c := range []struct {
		dialog, do, why string
		told            bool
	}{
		{roster.AccountDialogFresh, Start, "fresh: its session ran on account work and this start runs on play", false},
		{roster.AccountDialogResume, Resume, "past the runtime's dialog on another account's session, which its own switch keeps shut (account_dialog = resume)", false},
		{roster.AccountDialogReport, Resume, "its lead is told (account_dialog = report)", true},
	} {
		act, _ := plan(c.dialog, "lead-1")
		if act.Do != c.do || !strings.Contains(act.Reason, c.why) || (act.Dialog != "") != c.told {
			t.Errorf("account_dialog = %s: %s %q, dialog %q", c.dialog, act.Do, act.Reason, act.Dialog)
		}
	}

	type told struct{ to, about, text string }
	apply := func(act Action, a Agent, launches bool) ([]told, *applied) {
		x := &applied{l: fakelauncher.New()}
		if !launches {
			x.l.Fail["start"] = errors.New("the launcher is down")
		}
		var got []told
		d := x.deps()
		d.Tell = func(_ context.Context, parent, agent, text string) error {
			got = append(got, told{parent, agent, text})
			return nil
		}
		Apply(ctx, Plan{Project: "acme", Actions: []Action{act}}, []Agent{a}, map[string]Observed{a.Name: obs}, d)
		return got, x
	}
	act, a := plan(roster.AccountDialogReport, "lead-1")
	got, _ := apply(act, a, true)
	if len(got) != 1 || got[0].to != "lead-1" || got[0].about != "builder-2" ||
		!strings.Contains(got[0].text, "builder-2 (kind builder) was resumed into the runtime's dialog asking whether to resume account work's session on account play") {
		t.Fatalf("the lead was told %+v, want lead-1 told once of builder-2, its kind and the dialog", got)
	}
	if got, _ := apply(act, a, false); len(got) != 0 {
		t.Errorf("a start that did not launch told %+v", got)
	}
	act, a = plan(roster.AccountDialogResume, "lead-1")
	if got, _ := apply(act, a, true); len(got) != 0 {
		t.Errorf("a resume past the dialog told %+v", got)
	}
	act, a = plan(roster.AccountDialogReport, "")
	got, x := apply(act, a, true)
	logged := false
	for _, l := range x.lines {
		logged = logged || l.Action == ledger.FailedAction && strings.Contains(l.Reason, "its dialog is told to no one, as it has no lead: builder-2 (kind builder)")
	}
	if len(got) != 0 || !logged {
		t.Errorf("an agent with no lead: told %+v, ledger %+v", got, x.lines)
	}
}
