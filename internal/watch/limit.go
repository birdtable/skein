package watch

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The kinds of a limited turn's findings.
const (
	// TurnLimited is the reset of the limit that ended an agent's turn,
	// kept as a record and told to no one: once the window has reset the
	// switcher no longer says when, and the round that continues the agent
	// reads it here.
	TurnLimited = "at the account's limit"
	// TurnResumed is a turn the account's limit ended, continued once its
	// reset and Thresholds.ResumeAfter have passed: skein posts the agent
	// itself one continue for the limit.
	TurnResumed = "continued after the limit's reset"
)

// limitFindings is a's findings while its last turn ended on the account's
// limit and no turn has begun since: a record of each reset its account's
// windows say (a.LimitUntil), and, once the latest reset read now or kept
// before and th.ResumeAfter past it have gone by, one continue to the agent
// itself. The continue's episode is the limit, so the notice rows post it
// once however many rounds read it. A reset never read gets none: the
// agent stays limited, its reset unread (R5), until its next turn.
func limitFindings(a Agent, mine []spec.SpoolEvent, now time.Time, th Thresholds) []Finding {
	limit, ok := lastLimit(mine)
	if !ok {
		return nil
	}
	var out []Finding
	until := keptUntil(mine, limit.TS)
	if !a.LimitUntil.IsZero() && !a.LimitUntil.Equal(until) {
		out = append(out, Finding{Agent: a.Name, Kind: TurnLimited, Since: limit.TS, Until: a.LimitUntil,
			Detail: "until " + a.LimitUntil.UTC().Format("Mon 2 Jan 15:04Z")})
		if a.LimitUntil.After(until) {
			until = a.LimitUntil
		}
	}
	if until.IsZero() || now.Before(until.Add(th.ResumeAfter)) {
		return out
	}
	return append(out, Finding{Agent: a.Name, Kind: TurnResumed, Since: limit.TS, Senders: []string{a.Name},
		Detail: fmt.Sprintf("continue: your last turn ended on the account's usage limit at %s, and the limit reset at %s; carry on where you left off",
			limit.TS.UTC().Format("15:04Z"), until.UTC().Format("Mon 2 Jan 15:04Z"))})
}

// lastLimit is the last of mine's turns when the account's limit ended it,
// false where another turn began, ended or a session started after it.
func lastLimit(mine []spec.SpoolEvent) (spec.SpoolEvent, bool) {
	var limit spec.SpoolEvent
	found := false
	for _, e := range mine {
		switch e.Kind {
		case spec.SpoolTurnError:
			limit, found = e, e.Str("why") == contract.TurnLimit
		case spec.SpoolTurnStart, spec.SpoolTurnEnd, spec.SpoolSessionStart:
			found = false
		}
	}
	return limit, found
}

// keptUntil is the latest reset the records of mine keep for the limit that
// ended the turn at since, zero for none.
func keptUntil(mine []spec.SpoolEvent, since time.Time) time.Time {
	var until time.Time
	for _, e := range mine {
		if e.Kind != spec.SpoolNotified || e.Str("finding") != TurnLimited {
			continue
		}
		at, ok := timeOf(e.Data["since"])
		if !ok || !at.Equal(since) {
			continue
		}
		if u, ok := timeOf(e.Data["until"]); ok && u.After(until) {
			until = u
		}
	}
	return until
}

// timeOf is v as a time: one kept as itself, or as its RFC 3339 text once
// the record has been through JSON.
func timeOf(v any) (time.Time, bool) {
	switch t := v.(type) {
	case time.Time:
		return t, true
	case string:
		at, err := time.Parse(time.RFC3339Nano, t)
		return at, err == nil
	}
	return time.Time{}, false
}
