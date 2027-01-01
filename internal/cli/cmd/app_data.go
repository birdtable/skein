package cmd

// The Data row of the app's This computer screen: the size of skein's
// databases and how old their backups are, as skein-database reads them, since
// it alone has them open.

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dustin/go-humanize"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// engineOff is why a row only the Engine can read is unread while it is down.
const engineOff = "the Engine isn't running"

// databaseOff is why a row only skein-database can read is unread while it is
// down.
const databaseOff = spec.DatabaseTitle + " isn't running"

// dataRow is how much skein's databases take together and how old their
// backup is, the oldest of each one's newest; and its page, a line each. With
// skein-database down none of it is read until ↵ starts the Engine, which
// starts it.
func (s *appSource) dataRow(ctx context.Context, now time.Time) tui.MacRow {
	const name = "Data"
	rows, err := readSizes(s.d, now) //nolint:contextcheck // readSizes bounds its own wait
	switch {
	case errors.Is(err, spec.ErrDatabaseDown):
		return tui.MacRow{Name: name, Opens: true, Unread: databaseOff, Starts: true}
	case errors.Is(err, spec.ErrEngineDown):
		return tui.MacRow{Name: name, Opens: true, Unread: engineOff, Starts: true}
	case err != nil:
		return tui.MacRow{Name: name, Unread: account.Pathless(err)}
	}
	r := dataRowOf(spec.GrowthOf(rows), s.backups(ctx), now)
	if r.Page != nil {
		r.Page.Slow, r.Page.Meanwhile = s.histories, []tui.MacLine{{}, {Text: "Checking each fleet's history…", Dim: true}}
	}
	return r
}

// A backupsRead is each database's newest backup in the folder machine.toml
// names, None where it names none, or why they were not read.
type backupsRead struct {
	none   bool
	unread string
	found  map[string]spec.DatabaseBackup
}

func (s *appSource) backups(ctx context.Context) backupsRead {
	mc, err := thisMachineConfig(s.d)
	if err != nil {
		return backupsRead{unread: account.Pathless(err)}
	}
	if mc.Backup.To == "" {
		return backupsRead{none: true}
	}
	folder, err := s.d.Expand(mc.Backup.To)
	if err != nil {
		return backupsRead{unread: account.Pathless(err)}
	}
	if EngineBackups == nil {
		return backupsRead{unread: errNoDatabaseHere.Error()}
	}
	ctx, cancel := context.WithTimeout(ctx, sizesWait)
	defer cancel()
	found, err := EngineBackups(s.d.State).Last(ctx, folder)
	if err != nil {
		return backupsRead{unread: account.Pathless(err)}
	}
	out := backupsRead{found: map[string]spec.DatabaseBackup{}}
	for _, b := range found {
		out.found[b.Database] = b
	}
	return out
}

// of is what is known of database's backup, in words, and when it was taken:
// zero where it has none or that is unread.
func (b backupsRead) of(database string, now time.Time) (string, time.Time) {
	got, ok := b.found[database]
	switch {
	case b.none:
		return "no backup is set", time.Time{}
	case b.unread != "":
		return "its backup is unread", time.Time{}
	case got.Error != "":
		return "its backup is unread: " + account.Pathless(errors.New(got.Error)), time.Time{}
	case !ok || got.Taken.IsZero():
		return "never backed up", time.Time{}
	}
	return "backed up " + doctor.Age(now.Sub(got.Taken)) + " ago", got.Taken
}

// all is the row's words for every database of sizes together: how old the
// oldest of their newest backups is, and how many have none or were not read.
func (b backupsRead) all(sizes []spec.DatabaseGrowth, now time.Time) string {
	if b.none {
		return "no backup is set"
	}
	if b.unread != "" {
		return "backups unread: " + b.unread
	}
	var oldest time.Time
	never, unread := 0, 0
	for _, g := range sizes {
		_, at := b.of(g.Database, now)
		switch {
		case b.found[g.Database].Error != "":
			unread++
		case at.IsZero():
			never++
		case oldest.IsZero() || at.Before(oldest):
			oldest = at
		}
	}
	if never == len(sizes) {
		return "never backed up"
	}
	var says []string
	if !oldest.IsZero() {
		says = append(says, "backed up "+shortAge(now.Sub(oldest))+" ago")
	}
	if never > 0 {
		says = append(says, fmt.Sprintf("%d never backed up", never))
	}
	if unread > 0 {
		says = append(says, plural(unread, "backup", "backups")+" unread")
	}
	return strings.Join(says, " · ")
}

// shortAge is d in minutes under an hour, in hours under two days, else in days.
func shortAge(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return strconv.Itoa(int(d/(24*time.Hour))) + " days"
	case d >= time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + " h"
	}
	return strconv.Itoa(int(max(d, 0)/time.Minute)) + " min"
}

// dataRowOf is the row and its page from what was read. A size nobody read is
// counted apart, never as 0 (R5).
func dataRowOf(sizes []spec.DatabaseGrowth, b backupsRead, now time.Time) tui.MacRow {
	r := tui.MacRow{Name: "Data", Opens: true}
	if len(sizes) == 0 {
		r.Text = "not measured yet"
		return r
	}
	var total int64
	var measured time.Time
	unread, width := 0, 0
	for _, g := range sizes {
		width = max(width, len(databaseName(g.Database)))
		if g.At.IsZero() {
			unread++
			continue
		}
		total += g.Bytes
		if measured.IsZero() || g.At.Before(measured) {
			measured = g.At
		}
	}
	size := humanize.Bytes(uint64(max(total, 0)))
	if unread == len(sizes) {
		size = "size unread"
	} else if unread > 0 {
		size += " and " + plural(unread, "database", "databases") + " unread"
	}
	r.Text = size + " · " + b.all(sizes, now)
	page := &tui.MacPage{Edge: size, Typed: names.Tool + " " + names.Doctor}
	for _, g := range sizes {
		says, _ := b.of(g.Database, now)
		line := fmt.Sprintf("%-*s   %-9s   %s", width, databaseName(g.Database), humanize.Bytes(uint64(max(g.Bytes, 0))), says)
		if g.At.IsZero() {
			line = fmt.Sprintf("%-*s   size unread: %s   %s", width, databaseName(g.Database), account.Pathless(errors.New(g.Unread)), says)
		}
		page.Lines = append(page.Lines, tui.MacLine{Text: line})
	}
	page.Lines = append(page.Lines, tui.MacLine{})
	if !measured.IsZero() {
		page.Lines = append(page.Lines, tui.MacLine{Text: measuredOn(measured, now), Dim: true})
	}
	if b.unread != "" {
		page.Lines = append(page.Lines, tui.MacLine{Text: "The backups are unread: " + b.unread, Dim: true})
	}
	if b.none {
		page.Lines = append(page.Lines, tui.MacLine{Text: "To have them backed up, set to = \"<a folder>\" under [backup] in machine.toml.", Dim: true})
	}
	r.Page = page
	return r
}

// measuredOn is the day the oldest size on the page was measured, as a person
// counts days: by the clock of the place now is in.
func measuredOn(at, now time.Time) string {
	day := func(t time.Time) time.Time {
		y, m, d := t.In(now.Location()).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	switch days := int(day(now).Sub(day(at)) / (24 * time.Hour)); {
	case days <= 0:
		return "Measured today."
	case days == 1:
		return "Measured yesterday."
	default:
		return "Measured " + strconv.Itoa(days) + " days ago."
	}
}

// databaseName is a database as a person knows it: its fleet, or this
// computer for the machine's.
func databaseName(database string) string {
	if fleet, ok := strings.CutPrefix(database, "fleet-"); ok {
		return fleet
	}
	if database == machineDatabase {
		return "this computer"
	}
	return database
}
