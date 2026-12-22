package cmd

// What the app's This computer screen reads: the Engine, the accounts, the disk and
// the job slots, each as the machine reports it, and unread, never 0, where it
// could not be read (R5). None of it asks for a login (R6), and all but the
// Engine's own row read with the Engine down.

import (
	"context"
	"errors"
	"fmt"
	"strings"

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
		s.accountsRow(),
		s.diskRow(),
		s.slotsRow(),
		// the record's size, backup and check are the Engine's to read
		{Name: "Data", Unread: "this screen does not read it yet"},
	}
}

// engineRow is what the Engine does while it is up, and what starts it while
// it is not.
func (s *appSource) engineRow(ctx context.Context) tui.MacRow {
	r := tui.MacRow{Name: "Engine"}
	switch s.engine(ctx) {
	case tui.EngineUp:
		r.Text = "keeps skein"
	case tui.EngineNeverRan, tui.EngineDown:
		r.Text = "isn't running · skein engine start"
	case tui.EngineOther:
		r.Text = "is another release · skein engine restart"
	case tui.EngineUnread:
		r.Unread = "it did not answer"
	}
	return r
}

// accountsRow is the accounts the switcher holds, as skein doctor reads them:
// how many, and the active one's shares.
func (s *appSource) accountsRow() tui.MacRow {
	r := tui.MacRow{Name: "Accounts"}
	found, _, _, err := machineHomes(s.d)
	switch {
	case err != nil:
		r.Unread = account.Pathless(err)
		return r
	case errors.Is(found.ReportErr, account.ErrNoSwitcher):
		r.Text = "no account switcher on this machine"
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
			r.Text += fmt.Sprintf(" · %s: session %s, week %s", a.Label(), usedShare(a.SessionPct), usedShare(a.WeekPct))
		}
	}
	return r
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
// slots of its total, and who waits.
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
	r.Text = strings.Join(parts, " · ")
	return r
}
