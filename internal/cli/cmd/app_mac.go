package cmd

// What the app's This computer screen reads: the Engine, the accounts, the disk and
// the job slots, each as the machine reports it, and unread, never 0, where it
// could not be read (R5). None of it asks for a login (R6), and all but the
// Engine's own row read with the Engine down.

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// mac is the This computer screen's reading, its rows in the design's order.
func (s *appSource) mac(ctx context.Context) []tui.MacRow {
	if s.unread != "" {
		return []tui.MacRow{{Name: "This computer", Unread: s.unread}}
	}
	return []tui.MacRow{
		s.engineRow(ctx),
		s.accountsRow(ctx),
		s.diskRow(),
		s.slotsRow(),
	}
}

// engineRow is what the Engine does while it is up, and what starts it while
// it is not.
func (s *appSource) engineRow(ctx context.Context) tui.MacRow {
	r := tui.MacRow{Name: "Engine"}
	switch s.engine(ctx) {
	case tui.EngineUp:
		r.Text = "running"
	case tui.EngineNeverRan, tui.EngineDown:
		r.Text = "isn't running · skein engine start"
	case tui.EngineOther:
		r.Text = "runs another version · skein engine restart"
	case tui.EngineUnread:
		r.Unread = "it did not answer"
	}
	return r
}

// accountsRow is the accounts the switcher holds, as skein doctor reads them:
// how many, and the active one's shares.
func (s *appSource) accountsRow(ctx context.Context) tui.MacRow {
	r := tui.MacRow{Name: "Accounts"}
	found, _, _, err := machineHomesIn(ctx, s.d)
	switch {
	case err != nil:
		r.Unread = account.Pathless(err)
		return r
	case errors.Is(found.ReportErr, account.ErrNoSwitcher):
		r.Text = "no account switcher on this computer"
		return r
	case found.ReportErr != nil:
		r.Unread = account.Pathless(found.ReportErr)
		return r
	case len(found.Report.Accounts) == 0 && len(found.Report.Unread) > 0:
		r.Unread = found.Report.Unread[0]
		return r
	}
	r.Text = plural(len(found.Report.Accounts), "account", "accounts")
	for _, a := range found.Report.Accounts {
		if a.Active {
			r.More = append(r.More, a.Label()+" in use: "+usedWords(a.SessionPct, a.WeekPct))
			r.Attn = nearlyUsed(a.SessionPct) || nearlyUsed(a.WeekPct)
		}
	}
	return r
}

// nearlyUsedFrom is the percent of an account's window used from which its row
// is drawn in the attention colour.
const nearlyUsedFrom = 90

func nearlyUsed(p *float64) bool { return p != nil && *p >= nearlyUsedFrom }

// usedWords is how much of an account's session and week is used, each unread
// where the switcher read none.
func usedWords(session, week *float64) string {
	of := func(p *float64, window, used string) string {
		if p == nil {
			return window + " " + usedShare(p)
		}
		return usedShare(p) + " of its " + window + used
	}
	return of(session, "session", " used") + ", " + of(week, "week", "")
}

// usedShare is a usage share as a whole percent, and unread where the switcher
// read none.
func usedShare(p *float64) string {
	if p == nil {
		return string(reasons.Unread)
	}
	return fmt.Sprintf("%.0f%%", *p)
}

// diskRow is the free space of the volume skein's state is on.
func (s *appSource) diskRow() tui.MacRow {
	d := machine.Read(s.d.State).Disk
	if d.Free == nil {
		return tui.MacRow{Name: "Disk", Unread: d.Unread}
	}
	return tui.MacRow{Name: "Disk", Text: fmt.Sprintf("%.0f GiB free", float64(*d.Free)/(1<<30))}
}

// slotsRow is the machine's job slots, from their files: each queue's free
// slots of its total, and who waits, a row each, so none is cut off.
func (s *appSource) slotsRow() tui.MacRow {
	r := tui.MacRow{Name: "Job slots"}
	all, err := jobs.Machine(s.d)
	if err != nil {
		r.Unread = err.Error()
		return r
	}
	qs, err := jobs.Queues(s.d, all)
	if err != nil {
		r.Unread = err.Error()
		return r
	}
	if len(qs) == 0 {
		r.Text = "machine.toml has no [jobs]"
		return r
	}
	parts := make([]string, 0, len(qs))
	for _, q := range qs {
		p := fmt.Sprintf("%s %d of %d free", q.Name, q.Status.Free, q.Rule.Slots)
		if w := len(q.Status.Waiting); w > 0 {
			p += fmt.Sprintf(", %d waiting", w)
		}
		parts = append(parts, p)
	}
	r.Text, r.More = parts[0], parts[1:]
	return r
}
