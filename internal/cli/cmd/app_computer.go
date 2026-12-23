package cmd

// What Fleets says of the machine in one row.

import (
	"context"
	"errors"
	"strings"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// computer is the machine in the words of one row. Claude Code's version is
// looked up only where there is no fleet, since asking for it starts a program,
// and once.
func (s *appSource) computer(ctx context.Context, noFleet bool) tui.Computer {
	const unread = " " + string(reasons.Unread)
	c := tui.Computer{Disk: "disk" + unread}
	if disk := s.diskRow(); disk.Unread == "" {
		c.Disk, _, _ = strings.Cut(disk.Text, " · ") // the free space alone
	}
	c.Accounts, c.Account = s.accountWords(ctx)
	if !noFleet {
		return c
	}
	c.Claude = "claude" + unread
	if v := s.claudeVersion(ctx); v != "" {
		c.Claude = "claude " + v
	}
	return c
}

// claudeVersion is Claude Code's version, asked for until it answers once, ""
// where it did not.
func (s *appSource) claudeVersion(ctx context.Context) string {
	s.claudeMu.Lock()
	defer s.claudeMu.Unlock()
	if s.claude == "" {
		if v, err := statusread.RuntimeVersion(ctx); err == nil {
			s.claude = v
		}
	}
	return s.claude
}

// accountWords is how many accounts the switcher holds, and the one in use with
// how much of its week is used: both "" on a machine with no switcher.
func (s *appSource) accountWords(ctx context.Context) (all, inUse string) {
	const unread = "accounts " + string(reasons.Unread)
	found, _, _, err := machineHomesIn(ctx, s.d)
	switch {
	case errors.Is(found.ReportErr, account.ErrNoSwitcher):
		return "", ""
	case err != nil, found.ReportErr != nil, len(found.Report.Accounts) == 0 && len(found.Report.Unread) > 0:
		return unread, unread
	}
	for _, a := range found.Report.Accounts {
		if a.Active {
			inUse = a.Label() + " at " + usedShare(a.WeekPct)
			if a.WeekPct == nil {
				inUse = a.Label() + " " + string(reasons.Unread)
			}
		}
	}
	return plural(len(found.Report.Accounts), "account", "accounts"), inUse
}
