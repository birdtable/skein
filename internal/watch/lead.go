package watch

import (
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/formation"
)

// IdleLead is a lead idle at its prompt while its team stands down (#554). It
// claims what skein reads and nothing more: who of the team is parked, asleep
// or idle, and how many notes wait for them. It does not say work is ready,
// which the roster alone knows (#354 reads it).
const IdleLead = "idle with a team standing down"

// A Member is one of a lead's direct reports, as the finding reads it.
type Member struct {
	Name string
	// Standing is how it stands down: "parked", "asleep" or "idle". It is
	// "" for one that runs, waits on a person or has not started.
	Standing string
	// Held is the notes waiting in its inbox, and HeldUnread says the inbox
	// could not be read: unread, never none (R5).
	Held       int
	HeldUnread bool
	// Since is when it took up its Standing, and HeldSince when its oldest
	// held note was written: zero when unread. Together they date the team's
	// wait, which is what the lead is told of once (#3510).
	Since, HeldSince time.Time
}

// AssessLead is the finding for lead, idle since idleSince, when it has idled
// past after while a member of team stands down or has notes waiting, and the
// lines of what it could not read. It tells the agent lead reports to, and
// the operator through the notifier, once for the team's wait: the finding's
// Spell is the latest a member took up its standing or had a note held, so a
// turn the lead takes, the notice's own among them, starts no new one, and
// Round keeps the mark while the lead is busy (#3510). Where a member's date
// is unread the lead's own idle start stands, as before. It is for a lead and for no other: not the top agent, whose idle
// is the operator's to see, and not an engineer, which has no team. after
// <= 0 tells no one: the roster opts in.
func AssessLead(lead Agent, idleSince time.Time, team []Member, now time.Time, after time.Duration) ([]Finding, []string) {
	if after <= 0 || len(team) == 0 || lead.Parent == "" || lead.Parent == formation.Operator || lead.State != contract.Idle {
		return nil, nil
	}
	if idleSince.IsZero() {
		return nil, []string{lead.Name + "'s idle time: its record carries no date, so a spell cannot be dated"}
	}
	if now.Sub(idleSince) < after {
		return nil, nil
	}
	var standing, held, unread []string
	var spell time.Time
	dated := true
	later := func(t time.Time) {
		if t.IsZero() {
			dated = false
		} else if t.After(spell) {
			spell = t
		}
	}
	for _, m := range team {
		if m.Standing != "" {
			standing = append(standing, m.Name+" "+m.Standing)
			later(m.Since)
		}
		switch {
		case m.HeldUnread:
			unread = append(unread, m.Name+"'s inbox: its notes could not be counted")
		case m.Held > 0:
			later(m.HeldSince)
			word := "notes"
			if m.Held == 1 {
				word = "note"
			}
			held = append(held, fmt.Sprintf("%d %s held for %s", m.Held, word, m.Name))
		}
	}
	if len(standing) == 0 && len(held) == 0 {
		return nil, unread
	}
	var parts []string
	if len(standing) > 0 {
		parts = append(parts, strings.Join(standing, ", "))
	}
	if len(held) > 0 {
		parts = append(parts, strings.Join(held, ", "))
	}
	if !dated {
		spell = idleSince
	}
	return []Finding{{Agent: lead.Name, Kind: IdleLead, Since: idleSince, Spell: spell, Lead: lead.Parent, Operator: true,
		Detail: strings.Join(parts, "; ")}}, unread
}

// IdleAgent is an agent with no team idle at its prompt with nothing waiting
// in its inbox (#347). It says no more than skein reads: the state, how long,
// and that no note waits. It does not say the agent holds no ticket.
const IdleAgent = "idle at its prompt"

// AssessIdle is the finding for a, an agent with no reports (an engineer),
// idle since idleSince, when it has idled past after with no note pending or
// held for it, and the lines of what it could not read. It tells the agent a
// reports to, once for the spell, and not the operator: an idle engineer is
// its lead's to act on. Not the top agent, whose idle is the operator's to
// see, and not a lead (AssessLead's). An agent that holds or waits for a job
// slot is running something, whatever its prompt shows, and its lead is not
// told (#3354). An idle time, an inbox or the job slots that cannot be read
// tell no one and are said (R5). after <= 0 tells no one.
func AssessIdle(a Agent, idleSince time.Time, now time.Time, after time.Duration) ([]Finding, []string) {
	if after <= 0 || a.Parent == "" || a.Parent == formation.Operator || a.State != contract.Idle {
		return nil, nil
	}
	if idleSince.IsZero() {
		return nil, []string{a.Name + "'s idle time: its record carries no date, so a spell cannot be dated"}
	}
	if now.Sub(idleSince) < after {
		return nil, nil
	}
	if a.Inbox == nil {
		return nil, []string{a.Name + "'s inbox: its notes could not be counted, so no notice goes for its idle"}
	}
	if *a.Inbox > 0 || a.Held > 0 || a.Jobs > 0 {
		return nil, nil
	}
	if a.JobsUnread {
		return nil, nil // the job lines are said once, by the caller
	}
	return []Finding{{Agent: a.Name, Kind: IdleAgent, Since: idleSince, Lead: a.Parent,
		Detail: "no note waits in its inbox"}}, nil
}
