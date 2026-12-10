package cmd

// What the This Mac screen reads: the Engine and the disk, each said as the
// machine reports it, and unread, never 0, where it could not be read (R5).

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/jobs"

	"github.com/birdtable/skein/internal/surfaces/tui"
)

// The rows named more than once.
const (
	rowEngine = "Engine"
	rowDisk   = "Disk"

	// unreadWord is what a share nothing read says.
	unreadWord = "unread"
)

// notReadYet is the rows whose reader is not in this build: said as unread,
// never as nothing.
const notReadYet = "this screen does not read it yet"

// mac is the This Mac screen's reading.
func (s *appSource) mac(ctx context.Context) tui.Mac {
	return tui.Mac{
		Ready: "This Mac, as skein reads it.",
		Rows: []tui.MacRow{
			s.engineRow(ctx),
			s.accountsRow(),
			s.diskRow(),
			s.slotsRow(),
			{Name: "Data", Unread: notReadYet},
		},
	}
}

// engineRow is the Engine as the screen says it: what it does while it is up,
// and the command that starts it while it is not.
func (s *appSource) engineRow(ctx context.Context) tui.MacRow {
	switch s.engine(ctx) {
	case tui.EngineUp:
		return tui.MacRow{Name: rowEngine, Text: "keeps skein"}
	case tui.EngineNeverRan, tui.EngineDown:
		return tui.MacRow{Name: rowEngine, Text: "isn't running · skein engine start"}
	case tui.EngineOther:
		return tui.MacRow{Name: rowEngine, Text: "is another release · restart it"}
	case tui.EngineUnread:
	}
	return tui.MacRow{Name: rowEngine, Unread: "it did not answer"}
}

// diskRow is the free space of the volume skein's state is on.
func (s *appSource) diskRow() tui.MacRow {
	if s.d.State == "" {
		return tui.MacRow{Name: rowDisk, Unread: "skein's state folder is not known"}
	}
	r := machineInfo(s.d.State).Disk
	if r.Unread != "" || r.Free == nil {
		why := r.Unread
		if why == "" {
			why = "the volume did not say"
		}
		return tui.MacRow{Name: rowDisk, Unread: why}
	}
	return tui.MacRow{Name: rowDisk, Text: fmt.Sprintf("%.0f GiB free", float64(*r.Free)/(1<<30))}
}

// slotsRow is the machine's job slots, read from their files, so it reads
// with the Engine down: each job's free slots of its total and who waits.
func (s *appSource) slotsRow() tui.MacRow {
	const name = "Job slots"
	all, err := jobs.Machine(s.d)
	if err != nil {
		return tui.MacRow{Name: name, Unread: err.Error()}
	}
	qs, err := jobs.Queues(s.d, all)
	if err != nil {
		return tui.MacRow{Name: name, Unread: err.Error()}
	}
	if len(qs) == 0 {
		return tui.MacRow{Name: name, Text: "machine.toml has no [jobs]"}
	}
	parts := make([]string, 0, len(qs))
	for _, q := range qs {
		parts = append(parts, fmt.Sprintf("%s %d of %d free", q.Title(), q.Status.Free, q.Rule.Slots))
		if w := len(q.Status.Waiting); w > 0 {
			parts[len(parts)-1] += fmt.Sprintf(", %d waiting", w)
		}
	}
	return tui.MacRow{Name: name, Text: strings.Join(parts, " · ")}
}

// accountsRow is the accounts the switcher holds, read from its files and
// never from a login: how many, which is active and its usage, with a share
// the switcher did not read said as unread, never 0 (R5).
func (s *appSource) accountsRow() tui.MacRow {
	const name = "Accounts"
	dir, err := account.Dir()
	if err != nil {
		return tui.MacRow{Name: name, Unread: account.Pathless(err)}
	}
	r, err := account.Read(dir)
	switch {
	case errors.Is(err, account.ErrNoSwitcher):
		return tui.MacRow{Name: name, Text: "no account switcher on this machine"}
	case err != nil:
		return tui.MacRow{Name: name, Unread: account.Pathless(err)}
	case len(r.Accounts) == 0 && len(r.Unread) > 0:
		return tui.MacRow{Name: name, Unread: r.Unread[0]}
	}
	text := fmt.Sprintf("%d accounts", len(r.Accounts))
	if i := slices.IndexFunc(r.Accounts, func(a account.Account) bool { return a.Active }); i >= 0 {
		a := r.Accounts[i]
		text = fmt.Sprintf("%s · %s: session %s, week %s", text, a.Name, share(a.SessionPct), share(a.WeekPct))
	}
	return tui.MacRow{Name: name, Text: text}
}

// share is a usage share as a whole percent, and unread where it was not read.
func share(p *float64) string {
	if p == nil {
		return unreadWord
	}
	return fmt.Sprintf("%.0f%%", *p)
}
