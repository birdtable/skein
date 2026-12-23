package plan

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The rule for a start, on the plan alone: every reason
// for a fresh start, and the same agent without it resuming; a dead pane
// that exited 0 restarts by the same rule, by how it ended. The path
// through a real stop is cmd's TestAStartAfterAStopResumesOrStartsFreshByOneRule.
//
// What it costs when this fails: a parked agent boots cold, or a finished
// one resumes into its last ticket's context.
func TestTheRuleForAStartResumesUnlessAFreshReasonHolds(t *testing.T) {
	ctx := context.Background()
	base := Observed{Session: "s-1234567890", Conversation: spec.Yes}
	ctxOf := func(n int64) func(string) (int64, bool) { return func(string) (int64, bool) { return n, true } }
	for _, c := range []struct {
		name  string
		o     Observed
		fresh bool
		max   int
		used  func(string) (int64, bool)
		do    string
		why   string
	}{
		{"a conversation, nothing against it", base, false, 0, nil, Resume, "resume: its conversation, session s-123456"},
		{"asked to stand down", with(base, func(o *Observed) { o.Ended = EndedAsked }), false, 0, nil, Resume, "resume:"},
		{"stood itself down", with(base, func(o *Observed) { o.Ended = EndedOwn }), false, 0, nil, Start, "fresh: it ended without a stand-down skein asked"},
		{"a /clear", with(base, func(o *Observed) { o.Cleared = true }), false, 0, nil, Start, "fresh: a /clear changed its session"},
		{"--fresh", base, true, 0, nil, Start, "fresh: asked for with --fresh"},
		{"no session yet", Observed{}, false, 0, nil, Start, "fresh: it has no session yet"},
		{"no transcript", with(base, func(o *Observed) { o.Conversation = spec.No }), false, 0, nil, Start, "has no transcript to resume"},
		{"unread transcript still resumes", with(base, func(o *Observed) { o.Conversation = spec.Unread }), false, 0, nil, Resume, "resume:"},
		{"context past a set resume_max", base, false, 50_000, ctxOf(60_000), Start, "fresh: its last context, 60k tokens, is past resume_max, 50k"},
		{"context at a set resume_max", base, false, 50_000, ctxOf(50_000), Resume, "resume:"},
		{"context past 0.6 of the default window", base, false, 0, ctxOf(120_001), Start, "past resume_max, 120k"},
		{"context under 0.6 of the default window", base, false, 0, ctxOf(120_000), Resume, "resume:"},
		{"context unread resumes", base, false, 50_000, func(string) (int64, bool) { return 0, false }, Resume, "resume:"},
	} {
		a := agent("hub", "lead", "", "", 0, 0)
		a.Fresh, a.Effective.ResumeMax = c.fresh, c.max
		w := World{Project: "acme", Agents: []Agent{a}, Observed: map[string]Observed{"hub": c.o}, Context: c.used}
		got := Make(ctx, w, guards(9), t0).Actions[0]
		if got.Do != c.do || !strings.Contains(got.Reason, c.why) {
			t.Errorf("%s: %s %q, want %s with %q", c.name, got.Do, got.Reason, c.do, c.why)
		}
	}
	// the same rule through a dead pane that exited 0: a stand-down asked resumes, one on its own is finished
	zero := 0
	for _, c := range []struct{ ended, then string }{{EndedAsked, Resume}, {EndedOwn, Start}, {"", Resume}} {
		o := Observed{Dead: true, Exit: &zero, Session: "s-1", Conversation: spec.Yes, Ended: c.ended}
		w := World{Project: "acme", Agents: []Agent{agent("hub", "lead", "", "", 0, 0)}, Observed: map[string]Observed{"hub": o}}
		if got := Make(ctx, w, guards(9), t0).Actions[0]; got.Do != Restart || got.Then != c.then {
			t.Errorf("ended %q: %s then %q: %s", c.ended, got.Do, got.Then, got.Reason)
		}
	}
}

func with(o Observed, f func(*Observed)) Observed { f(&o); return o }

// Rows 3 to 6 of the account rule: a session whose home changed
// is fresh unless a person made the move (--account, or an account pinned in the
// roster) or account_resume is on, and then it resumes by id where the new
// home holds the transcript and by the binding's path where it does not.
//
// What it costs when this fails: the plan says "resumes" and claude cannot
// find the id in the new home, or a conversation crosses accounts unasked.
func TestTheRuleForAStartOnAnotherAccount(t *testing.T) {
	ctx := context.Background()
	const path = "/homes/old/projects/-w/s-1234567890.jsonl"
	in := func(r spec.Tri) func(string) spec.Tri { return func(string) spec.Tri { return r } }
	base := Observed{Session: "s-1234567890", Conversation: spec.Yes, Home: "old", BoundTranscript: path}
	for _, c := range []struct {
		name  string
		o     Observed
		on    bool
		fresh bool
		to    string
		do    string
		why   string
		tx    string
		// pin is the roster's account, cmd the command's --account.
		pin, cmd string
	}{
		{"row 1: --fresh", base, true, true, "new", Start, "fresh: asked for with --fresh", "", "", ""},
		{"row 2: no conversation", with(base, func(o *Observed) { o.Conversation = spec.No }), true, false, "new", Start, "has no transcript to resume", "", "", ""},
		{"row 3: the same home", with(base, func(o *Observed) { o.Home = "new" }), false, false, "new", Resume, "resume: its conversation, session s-123456", "", "", ""},
		{"row 4: moved on its own, not turned on", base, false, false, "new", Start,
			"fresh: moves from old to new on its own, and a conversation follows only a move a person pins (account_resume to carry it)", "", "", ""},
		{"row 5: moved, on, transcript in the new home", with(base, func(o *Observed) { o.InHome = in(spec.Yes) }), true, false, "new", Resume,
			"resume: moves from old to new; the first turn on new is not cached", "", "", ""},
		{"row 5: moved, on, transcript only at the binding's path", with(base, func(o *Observed) { o.InHome = in(spec.No) }), true, false, "new", Resume,
			"resume: moves from old to new; the first turn on new is not cached", path, "", ""},
		{"row 5: moved, on, with the transcript's size", with(base, func(o *Observed) { o.BoundSize = func() int64 { return 12<<20 + 400<<10 } }), true, false, "new", Resume,
			"resume: moves from old to new; its transcript is 12 MiB and the first turn on new is not cached", "", "", ""},
		{"row 5: moved, on, new home unread", with(base, func(o *Observed) { o.InHome = in(spec.Unread) }), true, false, "new", Resume,
			"resume: moves from old to new", "", "", ""},
		{"row 6: the binding's home is unread", with(base, func(o *Observed) { o.Home = "" }), false, false, "new", Resume,
			"resume: its conversation, session s-123456", "", "", ""},
		{"row 4: pinned to auto is cswap's move", base, false, false, "new", Start,
			"on its own, and a conversation follows only a move a person pins", "", "auto", ""},
		{"row 4: --account auto is cswap's move", base, false, false, "new", Start,
			"on its own, and a conversation follows only a move a person pins", "", "", "auto"},
		{"row 5: a person's move by --account", base, false, false, "new", Resume,
			"resume: moves from old to new; the first turn on new is not cached", "", "", "work"},
		{"row 5: a person's move by an account pinned in the roster", with(base, func(o *Observed) { o.InHome = in(spec.No) }), false, false, "new", Resume,
			"resume: moves from old to new; the first turn on new is not cached", path, "work", ""},
		{"row 5: an auto move with account_resume", base, true, false, "new", Resume,
			"resume: moves from old to new; the first turn on new is not cached", "", "auto", ""},
		{"row 1: a person's move with --fresh", base, false, true, "new", Start, "fresh: asked for with --fresh", "", "work", "work"},
	} {
		a := agent("hub", "lead", "", "", 0, 0)
		a.Fresh, a.Effective.AccountResume, a.Effective.Account = c.fresh, c.on, c.pin
		a = a.OnAccount(c.cmd)
		w := World{Project: "acme", Agents: []Agent{a}, Observed: map[string]Observed{"hub": c.o},
			Pick: func(string) (spec.Account, error) { return spec.Account{Home: c.to}, nil }}
		got := Make(ctx, w, guards(9), t0).Actions[0]
		if got.Do != c.do || !strings.Contains(got.Reason, c.why) {
			t.Errorf("%s: %s %q, want %s with %q", c.name, got.Do, got.Reason, c.do, c.why)
		}
		if got.Do == Resume {
			if tx := transcriptFor(a, c.o, c.to); tx != c.tx {
				t.Errorf("%s: resumes by %q, want %q", c.name, tx, c.tx)
			}
		}
	}
}

// The account rule inside one home: where the switcher moved the home's
// login, so the account a start runs on is not the one that wrote the
// session, the start is fresh with its brief by default (account_dialog's
// one default, roster.DefaultAccountDialog), resumes past Claude's dialog
// with account_dialog = resume, and into it only with account_dialog = report. An unread side is no change:
// it resumes, and on a home the switcher rewrites says which side was unread.
//
// What it costs when this fails: a start resumes into "This session belongs
// to another account", and the agent sits at the dialog between its session
// and its brief until a person answers it.
func TestTheRuleForAStartWhoseAccountTheSwitcherChanged(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	base := Observed{Session: "s-1234567890", Conversation: spec.Yes, Home: "main", Account: "work"}
	for _, c := range []struct {
		name   string
		o      Observed
		to     spec.Account
		dialog string
		do     string
		why    string
	}{
		{"switched, the default", base, spec.Account{Home: "main", Label: "play", Switched: true}, "", Start,
			"fresh: its session ran on account work and this start runs on play, where the runtime would ask whether to resume another account's session"},
		{"switched, fresh set", base, spec.Account{Home: "main", Label: "play", Switched: true}, roster.AccountDialogFresh, Start,
			"fresh: its session ran on account work and this start runs on play"},
		{"switched, resume", base, spec.Account{Home: "main", Label: "play", Switched: true}, roster.AccountDialogResume, Resume,
			"resume: its session ran on account work and this start runs on play, past the runtime's dialog on another account's session, which its own switch keeps shut (account_dialog = resume)"},
		{"switched, report", base, spec.Account{Home: "main", Label: "play", Switched: true}, roster.AccountDialogReport, Resume,
			"resume: its session ran on account work and this start runs on play, so the runtime asks whether to resume another account's session, and its lead is told (account_dialog = report)"},
		{"a binding with no home read", with(base, func(o *Observed) { o.Home = "" }), spec.Account{Home: "main", Label: "play", Switched: true}, "", Start,
			"fresh: its session ran on account work and this start runs on play"},
		{"the same account", base, spec.Account{Home: "main", Label: "work", Switched: true}, "", Resume,
			"resume: its conversation, session s-123456"},
		{"the account it ran on unread", with(base, func(o *Observed) { o.Account = "" }), spec.Account{Home: "main", Label: "play", Switched: true}, "", Resume,
			"resume: its conversation, session s-123456; the account it ran on is unread"},
		{"the account it would run on unread", base, spec.Account{Home: "main", Switched: true}, "", Resume,
			"resume: its conversation, session s-123456; the account it would run on is unread"},
		{"a home no switcher rewrites, unread", with(base, func(o *Observed) { o.Account = "" }), spec.Account{Home: "main", Label: "play"}, "", Resume,
			"resume: its conversation, session s-123456"},
	} {
		a := agent("hub", "lead", "", "", 0, 0)
		a.Effective.AccountDialog = c.dialog
		w := World{Project: "acme", Agents: []Agent{a}, Observed: map[string]Observed{"hub": c.o},
			Pick: func(string) (spec.Account, error) { return c.to, nil }}
		got := Make(ctx, w, guards(9), t0).Actions[0]
		if got.Do != c.do || !strings.Contains(got.Reason, c.why) {
			t.Errorf("%s: %s %q, want %s with %q", c.name, got.Do, got.Reason, c.do, c.why)
		}
		if c.do == Resume && c.why == "resume: its conversation, session s-123456" && strings.Contains(got.Reason, "unread") {
			t.Errorf("%s: %q says unread", c.name, got.Reason)
		}
	}
	if roster.DefaultAccountDialog != roster.AccountDialogFresh {
		t.Errorf("account_dialog's default is %q, want %q: the row's default avoids the dialog", roster.DefaultAccountDialog, roster.AccountDialogFresh)
	}
}
