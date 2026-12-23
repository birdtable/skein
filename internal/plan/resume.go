package plan

import (
	"fmt"

	"github.com/dustin/go-humanize"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// How the last run of an agent ended, for the one rule that decides whether
// a start resumes or starts fresh.
const (
	// EndedOwn is a run that ended with no stand-down skein asked: the agent
	// stood itself down, or its person ended it, and its work is done.
	EndedOwn = "own"
	// EndedAsked is a run skein asked to stand down: a person's stop, an
	// idle stand-down or a make-room one. It is parked, not finished.
	EndedAsked = "asked"
)

// defaultWindow is the context a session has when the agent's config sets
// none, in tokens, and defaultResumeShare the part of it a resume may carry
// when resume_max is not set: past it a resume would only compact.
const (
	defaultWindow      = 200_000
	defaultResumeShare = 0.6
)

// resumeMax is the most context a resume of a carries, in tokens: its
// resume_max, else 0.6 of its window.
func resumeMax(a Agent) int64 {
	if a.Effective.ResumeMax > 0 {
		return int64(a.Effective.ResumeMax)
	}
	window := int64(defaultWindow)
	if a.Effective.Context > 0 {
		window = int64(a.Effective.Context)
	}
	return int64(float64(window) * defaultResumeShare)
}

// how is the one rule for a start: Resume where the agent has a session in
// its home and no reason for a fresh start holds, Start with that reason
// where one does. The reason is the end of every start's line in the plan:
// "resume: ..." or "fresh: ...". It is the same for a crash, a sleep, a
// make-room stand-down, a person's stop, a note that wakes it and a config
// change; those say how it came to be down, and this says how it comes up.
//
// Fresh when: it has no conversation to resume; `skein start
// --fresh`; a /clear changed its session; it ended without a stand-down
// skein asked, which is it finished; or its last context is past
// resume_max, since it would only compact. A context that can't be read
// resumes: unread is not past.
// An agent whose home changed takes crossing's rule, and one whose account
// changed inside its home switched's.
func how(w World, a Agent, o Observed) (do, why string) {
	switch {
	case o.Session == "":
		return Start, "fresh: it has no session yet"
	case o.Conversation == spec.No:
		return Start, "fresh: its session " + short(o.Session) + " has no transcript to resume"
	case a.Fresh:
		return Start, "fresh: asked for with --fresh"
	case o.Cleared:
		return Start, "fresh: a /clear changed its session"
	case o.Ended == EndedOwn:
		return Start, "fresh: it ended without a stand-down skein asked, so its ticket is done"
	}
	if w.Context != nil {
		if used, ok := w.Context(a.Name); ok {
			if limit := resumeMax(a); used > limit {
				return Start, fmt.Sprintf("fresh: its last context, %dk tokens, is past resume_max, %dk", used/1000, limit/1000)
			}
		}
	}
	if d, ok := crossing(w, a, o); ok {
		return d.do, d.why
	}
	d, ok, unread := switched(w, a, o)
	if ok {
		return d.do, d.why
	}
	return Resume, "resume: its conversation, session " + short(o.Session) + unread
}

// switched is the rule for a session whose home is the same but whose
// account is not: the switcher moved the home's login between the session's
// start and this one, and the runtime asks before it resumes a session another
// account wrote. Both sides are the switcher's account labels: the binding's
// is SKEIN_ACCOUNT, the pick's Label at that start. account_dialog decides:
// fresh with its brief (the default), a resume past the dialog with the
// runtime's own switch, or a resume into it, which Apply tells the agent's
// lead as it launches (move.dialog). An unread side is no change: false, and
// on a home the switcher rewrites, unread names the side that was not read.
func switched(w World, a Agent, o Observed) (d move, ok bool, unread string) {
	if w.Pick == nil {
		return move{}, false, ""
	}
	acct, err := w.Pick(a.Pin())
	if err != nil || (o.Home != "" && acct.Home != "" && o.Home != acct.Home) {
		return move{}, false, ""
	}
	switch {
	case o.Account == "" && acct.Switched:
		return move{}, false, "; the account it ran on is unread"
	case acct.Label == "" && acct.Switched:
		return move{}, false, "; the account it would run on is unread"
	case o.Account == "" || acct.Label == "" || o.Account == acct.Label:
		return move{}, false, ""
	}
	if a.Relinking && w.MovesApproved {
		return move{do: Resume, why: fmt.Sprintf("resume: its session ran on account %s and this start runs on %s, a move a person approved ([accounts] approve_moves)", o.Account, acct.Label)}, true, ""
	}
	switch a.Effective.AccountDialogOr() {
	case roster.AccountDialogReport:
		return move{do: Resume, why: fmt.Sprintf("resume: its session ran on account %s and this start runs on %s, so the runtime asks whether to resume another account's session, and its lead is told (account_dialog = report)", o.Account, acct.Label),
			dialog: fmt.Sprintf("the runtime's dialog asking whether to resume account %s's session on account %s", o.Account, acct.Label)}, true, ""
	case roster.AccountDialogResume:
		return move{do: Resume, why: fmt.Sprintf("resume: its session ran on account %s and this start runs on %s, past the runtime's dialog on another account's session, which its own switch keeps shut (account_dialog = resume)", o.Account, acct.Label)}, true, ""
	}
	return move{do: Start, why: fmt.Sprintf("fresh: its session ran on account %s and this start runs on %s, where the runtime would ask whether to resume another account's session (account_dialog = report resumes into it)", o.Account, acct.Label)}, true, ""
}

// A move is the rule's answer for a session whose home or account changed.
type move struct {
	do, why string
	// transcript is the file a resume names instead of the id, "" for the id.
	transcript string
	// dialog is the runtime dialog the resume launches into, which Apply
	// tells the agent's lead of as it launches: "" for none.
	dialog string
}

// dialogAhead is the runtime dialog act, a's start, launches into and skein
// knows of before it does: account_dialog = report's resume into the dialog
// on another account's session. "" where act resumes nothing or meets none.
func dialogAhead(w World, a Agent, act Action) string {
	if act.Do != Resume && act.Then != Resume {
		return ""
	}
	o := w.Observed[a.Name]
	if _, crossed := crossing(w, a, o); crossed {
		return ""
	}
	d, ok, _ := switched(w, a, o)
	if !ok || d.do != Resume {
		return ""
	}
	return d.dialog
}

// crossing is the rule for an agent whose home is not the one its binding
// was started in, read from the world: false where the home is the same or
// cannot be compared (rows 3 and 6), and the move where it changed.
func crossing(w World, a Agent, o Observed) (move, bool) {
	if w.Pick == nil || o.Home == "" {
		return move{}, false
	}
	acct, err := w.Pick(a.Pin())
	if err != nil || acct.Home == "" {
		return move{}, false
	}
	return crossHome(carries(a), o, acct.Home)
}

// autoAccount is the account value that names no account: the active one.
const autoAccount = "auto"

// carries is whether a move to another home takes the conversation with it:
// a person chose the account, by --account or by an account pinned in the
// roster, or account_resume is set. An
// account of auto or none leaves the choice to the machine's active login, so
// a home that changed under it is skein's own move, and that one starts fresh
// unless account_resume is on.
func carries(a Agent) bool {
	return a.Effective.AccountResume || personsMove(a)
}

// personsMove is a start whose account a person named: --account on the
// command, or an account pinned in the agent's file, its kind's or
// [defaults], with a value that names an account.
func personsMove(a Agent) bool {
	pin := a.Pin()
	return pin != "" && pin != autoAccount
}

// crossHome is rows 3 to 6 over values: o.Home is the home the binding says
// the session ran in, to the home it would run in now. false for the same
// home or one that was not read; else fresh unless on is set, and a
// resume by id where the new home holds the transcript, by the binding's
// own path where it does not. A home that could not be looked in resumes by
// id, as an unread conversation does. on is carries: a person's move, or
// account_resume.
func crossHome(on bool, o Observed, to string) (move, bool) {
	if o.Home == "" || to == "" || o.Home == to {
		return move{}, false
	}
	if !on {
		return move{do: Start, why: fmt.Sprintf("fresh: moves from %s to %s on its own, and a conversation follows only a move a person pins (account_resume to carry it)", o.Home, to)}, true
	}
	m := move{do: Resume, why: fmt.Sprintf("resume: moves from %s to %s; the first turn on %s is not cached", o.Home, to, to)}
	if o.BoundSize != nil {
		if n := o.BoundSize(); n > 0 {
			m.why = fmt.Sprintf("resume: moves from %s to %s; its transcript is %s and the first turn on %s is not cached", o.Home, to, humanize.IBytes(uint64(max(n, 0))), to)
		}
	}
	if o.InHome != nil && o.InHome(to) == spec.No {
		m.transcript = o.BoundTranscript
	}
	return m, true
}

// transcriptFor is the file a resume of o names instead of its id: the
// adopted one, or the binding's own where the session crossed to a
// home that holds no copy of it.
func transcriptFor(a Agent, o Observed, to string) string {
	if o.Transcript != "" {
		return o.Transcript
	}
	if m, ok := crossHome(carries(a), o, to); ok && m.do == Resume {
		return m.transcript
	}
	return ""
}

// NextStart is how a's next start would come up, "resume: ..." or "fresh:
// ...", read from the world as it is: what park says it will do.
func NextStart(w World, a Agent) string {
	_, why := how(w, a, w.Observed[a.Name])
	return why
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
