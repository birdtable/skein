package cmd

// What the app's This computer screen reads: the Engine, the accounts, the disk,
// the job slots, the databases, the policy floor and the permission modes, each as the machine reports it, and unread, never 0, where it
// could not be read (R5). None of it asks for a login (R6), and all but the
// Engine's own row read with the Engine down.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dustin/go-humanize"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/projectscope"
	"github.com/birdtable/skein/internal/app/prune"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// mac is the This computer screen's reading, its rows in the design's order.
func (s *appSource) mac(ctx context.Context) []tui.MacRow {
	if s.unread != "" {
		return []tui.MacRow{{Name: "This computer", Unread: s.unread}}
	}
	now := time.Now()
	rows := []tui.MacRow{s.readyRow(ctx), s.engineRow(ctx, now), s.accountsRow(ctx), s.diskRow(), s.slotsRow(now), s.dataRow(ctx, now)}
	return append(rows, s.policyRows()...)
}

// readyRow is what skein needs that is there, said over the rows: Claude Code,
// by its version, and how many fleets skein knows.
func (s *appSource) readyRow(ctx context.Context) tui.MacRow {
	fleets := -1
	if ps, err := s.projects(); err == nil {
		fleets = len(ps)
	}
	return tui.MacRow{Says: readyWords(s.claudeVersion(ctx), fleets)}
}

// readyWords is that sentence: claude is "" and fleets below 0 where unread,
// and with Claude Code unread nothing is said to be ready (R5).
func readyWords(claude string, fleets int) string {
	knows := plural(fleets, "fleet", "fleets")
	if fleets < 0 {
		knows = "fleets unread"
	}
	if claude == "" {
		return "Claude Code's version is unread, so skein can't tell whether it is ready: " + knows + "."
	}
	return "Ready for skein: claude " + claude + ", " + knows + "."
}

// engineRow is since when the Engine runs, and its page; or what starts it
// while it is not up.
func (s *appSource) engineRow(ctx context.Context, now time.Time) tui.MacRow {
	r := tui.MacRow{Name: "Engine", Opens: true}
	switch s.engine(ctx) {
	case tui.EngineUp:
		r.Text = "up"
		if EngineLooks == nil {
			return r
		}
		got, err := engine.Look(ctx, EngineLooks(s.d.State), time.Now)
		if err != nil {
			r.Text += " · more is unread: " + account.Pathless(err)
			return r
		}
		readAtLogin(ctx, &got)
		countFleets(ctx, s.d, &got)
		r.Text, r.Page = engineWords(got, now), enginePage(got, s.eventsWaiting(), s.engineLog(ctx), now)
	case tui.EngineNeverRan, tui.EngineDown:
		// what needs it, and so whether that is a fault, the app says
		r.Down = true
		r.Page = &tui.MacPage{Lines: []tui.MacLine{{}}}
		if !unitInstalled(ctx) {
			r.Page.Lines = append(r.Page.Lines, tui.MacLine{Text: loginRow(false).Text})
		}
		r.Page.Lines = append(r.Page.Lines, logLine(s.engineLog(ctx)))
	case tui.EngineOther:
		r.Text = "runs another version · skein engine restart"
	case tui.EngineUnread:
		r.Unread = "it did not answer"
	}
	return r
}

// engineWords is the running Engine in one line: each fleet whose queue
// stopped, and since when it is up where none did.
func engineWords(got engine.Looked, now time.Time) string {
	says := []string{"up"}
	for _, f := range got.Fleets {
		if at, err := time.Parse(time.RFC3339, f.QueueStoppedAt); err == nil {
			says = append(says, f.Name+"'s queue stopped at "+clockWords(at, now))
		}
	}
	if len(says) == 1 {
		return "up since " + clockWords(got.Run().StartedAt, now)
	}
	return strings.Join(says, " · ")
}

// clockWords is at by the clock, with its day where that is not now's.
func clockWords(at, now time.Time) string {
	at = at.Local()
	if at.Format(time.DateOnly) == now.Local().Format(time.DateOnly) {
		return at.Format("15:04")
	}
	return at.Format("2 Jan 15:04")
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
	return accountsUsed(found.Report.Accounts)
}

// accountsUsed is the account in use, how much of its week is used and of its
// session where that is nearly all, and how many others are nearly out.
func accountsUsed(all []account.Account) tui.MacRow {
	r := tui.MacRow{Name: "Accounts", Text: "none in use"}
	others, out, unread := 0, 0, 0
	for _, a := range all {
		nearly := nearlyUsed(a.SessionPct) || nearlyUsed(a.WeekPct)
		switch {
		case a.Active:
			r.Attn, r.Text = nearly, a.Label()+" in use, "+usedShare(a.WeekPct)+" of its week"
			if a.WeekPct == nil {
				r.Text = a.Label() + " in use, its week unread"
			}
			if nearlyUsed(a.SessionPct) {
				r.Text += " and " + usedShare(a.SessionPct) + " of its session"
			}
			continue
		case nearly:
			out++
		case a.SessionPct == nil && a.WeekPct == nil:
			unread++
		}
		others++
	}
	switch {
	case others == 0:
	case out > 0:
		r.Text += "; " + plural(out, "other", "others") + " nearly out"
	case unread == others:
		r.Text += "; " + plural(others, "other", "others") + " unread"
	default:
		r.Text += "; " + plural(others, "other", "others")
	}
	return r
}

// nearlyUsedFrom is the percent of an account's window used from which its row
// is drawn in the attention colour.
const nearlyUsedFrom = 90

func nearlyUsed(p *float64) bool { return p != nil && *p >= nearlyUsedFrom }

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
	free := fmt.Sprintf("%.0f GiB free", float64(*d.Free)/(1<<30))
	return tui.MacRow{Name: "Disk", Text: free + " · " + s.scratchWords(), Page: s.diskPage(free)}
}

// scratchWords is what every fleet's agents hold in scratch and tmp, as the
// Engine last weighed them: at least that where a fleet's was not read.
func (s *appSource) scratchWords() string {
	const unread = "scratch unread"
	ps, err := s.projects()
	if err != nil {
		return unread
	}
	var total int64
	read, atLeast := 0, false
	for _, p := range ps {
		m, err := prune.Kept(s.d, p.Name)
		if err != nil || m.Unread != "" {
			atLeast = true
			continue
		}
		read++
		for _, h := range m.Held {
			total += h.Bytes
			atLeast = atLeast || h.AtLeast
		}
	}
	if read == 0 {
		return unread
	}
	return scratchHeld(total, atLeast)
}

// scratchHeld is bytes of scratch in words.
func scratchHeld(bytes int64, atLeast bool) string {
	says := humanize.IBytes(uint64(max(bytes, 0))) + " of scratch"
	if atLeast {
		return "at least " + says
	}
	return says
}

// slotsRow is the machine's job slots, from their files, in one line, and its
// page: who holds each and who waits.
func (s *appSource) slotsRow(now time.Time) tui.MacRow {
	r := tui.MacRow{Name: "Job slots", Opens: true}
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
	r.Text, r.Page = slotsWords(qs, now), slotsPage(qs, now)
	return r
}

// slotsWords is every queue in one line: who has held a slot of each longest,
// or how many wait where it is full, then the queues that are free, and how
// many slots those in use have to spare.
func slotsWords(qs []jobs.Queue, now time.Time) string {
	var says, free []string
	spare := 0
	for _, q := range qs {
		held, waits := q.Status.Holders, len(q.Status.Waiting)
		switch {
		case len(held) == 0 && waits == 0:
			free = append(free, q.Name)
			continue
		case waits > 0:
			says = append(says, q.Name+": "+strconv.Itoa(waits)+" waiting")
		default:
			long := slices.MinFunc(held, func(a, b jobs.Holder) int { return a.Since.Compare(b.Since) })
			who := cmp.Or(long.Agent, "not an agent")
			if long.Command == spec.SlotUnread {
				who = "held, by whom is unread"
			}
			says = append(says, q.Name+": "+who+", "+agoWords(now.Sub(long.Since)))
		}
		spare += q.Status.Free
	}
	switch {
	case len(says) == 0:
		return "all free"
	case len(free) > 2:
		says = append(says, strconv.Itoa(len(free))+" others free")
	default:
		for _, f := range free {
			says = append(says, f+" free")
		}
	}
	if spare > 0 {
		says = append(says, strconv.Itoa(spare)+" spare")
	}
	return strings.Join(says, " · ")
}

// slotsPage is what Job slots opens: each queue, who holds its slots, longest
// first, then who waits, in turn. A run that has used no CPU time for its
// job's stall_after is in the attention colour.
func slotsPage(qs []jobs.Queue, now time.Time) *tui.MacPage {
	used, total, waiting := 0, 0, 0
	lines := []tui.MacLine{{Text: "Heavy commands take a slot, so only a few run at once."}}
	for _, q := range qs {
		held := slices.Clone(q.Status.Holders)
		slices.SortStableFunc(held, func(a, b jobs.Holder) int { return a.Since.Compare(b.Since) })
		used, total, waiting = used+q.Rule.Slots-q.Status.Free, total+q.Rule.Slots, waiting+len(q.Status.Waiting)
		says := fmt.Sprintf("%d of %d in use", q.Rule.Slots-q.Status.Free, q.Rule.Slots)
		if q.Status.Free == q.Rule.Slots {
			says = fmt.Sprintf("%d of %d free", q.Status.Free, q.Rule.Slots)
		}
		lines = append(lines, tui.MacLine{}, tui.MacLine{Text: q.Title() + "   " + says, Head: true})
		for _, h := range held {
			quiet, stalled := jobs.Stalled(h, now, q.Stall(h))
			says := agoWords(now.Sub(h.Since))
			if stalled {
				says += ", no progress for " + agoWords(quiet)
			}
			lines = append(lines, tui.MacLine{Text: holderName(h) + "   " + says + jobs.OpenMark(h) + "   " + h.Command, Attn: stalled, Cut: true})
		}
		for i, h := range q.Status.Waiting {
			says := "waits " + agoWords(now.Sub(h.Since))
			if i == 0 {
				says += ", next"
			}
			lines = append(lines, tui.MacLine{Text: holderName(h) + "   " + says + "   " + h.Command, Dim: true, Cut: true})
		}
	}
	edge := fmt.Sprintf("%d of %d in use", used, total)
	if waiting > 0 {
		edge += fmt.Sprintf(", %d waiting", waiting)
	}
	return &tui.MacPage{Edge: edge, Lines: lines, Typed: names.Tool + " " + names.Job}
}

// holderName is who holds or waits for a slot: an agent by its fleet and name,
// a person's shell by its pid.
func holderName(h jobs.Holder) string {
	switch {
	case h.Command == spec.SlotUnread:
		return "held, by whom is unread"
	case h.Agent == "":
		return fmt.Sprintf("pid %d, not an agent", h.PID)
	case h.Project == "":
		return h.Agent
	}
	return h.Project + "/" + h.Agent
}

// agoWords is d to the minute, in minutes or hours and minutes.
func agoWords(d time.Duration) string {
	m := max(int(d.Minutes()), 0)
	if m < 60 {
		return fmt.Sprintf("%d min", m)
	}
	if m%60 == 0 {
		return fmt.Sprintf("%d h", m/60)
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}

// A modeFleet is one fleet's agents by the permission mode each starts in, or
// why they were not read.
type modeFleet struct {
	name   string
	agents map[string][]string
	unread string
}

// modes reads every fleet's agents by permission mode, from their files.
func (s *appSource) modes(ps []projectscope.Project) []modeFleet {
	mp, mErr := machine.ConfigPath(s.d)
	out := make([]modeFleet, 0, len(ps))
	for _, p := range ps {
		f := modeFleet{name: p.Name, agents: map[string][]string{}}
		t, err := rostertree.LoadKept(rostertree.Paths{Roster: p.File, Machine: mp, Dirs: s.d})
		if err = cmp.Or(mErr, p.Err, err); err != nil {
			f.unread = rosterWhy(p.File, account.Pathless(err))
			out = append(out, f)
			continue
		}
		for _, a := range t.Agents() {
			e, err := t.Resolve(a)
			if err != nil {
				f.unread = a + ": " + rosterWhy(p.File, account.Pathless(err))
				continue
			}
			f.agents[e.Mode] = append(f.agents[e.Mode], a)
		}
		out = append(out, f)
	}
	return out
}

// modeWords is each permission mode of Claude's in plain words, the most open
// first (code.claude.com/docs/en/permission-modes).
func modeWords() [][2]string {
	return [][2]string{
		{"bypassPermissions", "Never asks"},
		{"auto", "A second model checks each action, and nobody is asked"},
		{"acceptEdits", "Edits files without asking"},
		{"default", "Asks first"},
		{"manual", "Asks first"},
		{"dontAsk", "Refuses what its rules don't allow, and never asks"},
		{"plan", "Reads and plans, and edits nothing"},
		{"", "Not set: Claude's own settings decide"},
	}
}

// permissionsRow is how many agents run without permission prompts, and its
// page: every mode an agent has, and who has it.
func permissionsRow(fleets []modeFleet) tui.MacRow {
	all := 0
	var unread []string
	for _, f := range fleets {
		for _, as := range f.agents {
			all += len(as)
		}
		if f.unread != "" {
			unread = append(unread, f.name)
		}
	}
	r := tui.MacRow{Name: "Permissions", Text: skipWords(fleets)}
	if len(unread) == 1 {
		r.Text += " · " + unread[0] + " is unread"
	} else if len(unread) > 1 {
		r.Text += fmt.Sprintf(" · %d fleets are unread", len(unread))
	}
	r.Page = &tui.MacPage{Edge: plural(all, "agent", "agents"), Lines: modeLines(fleets), Typed: names.Tool + " " + names.Doctor}
	return r
}

// skipWords is whose agents run without Claude's prompts, and how many.
func skipWords(fleets []modeFleet) string {
	var whose []string
	n := 0
	for _, f := range fleets {
		if skip := len(f.agents["bypassPermissions"]); skip > 0 {
			n += skip
			whose = append(whose, f.name+"'s "+strconv.Itoa(skip))
		}
	}
	if len(whose) > 2 {
		return fmt.Sprintf("%d agents in %d fleets skip Claude's prompts (bypass)", n, len(whose))
	}
	switch n {
	case 0:
		return "no agent skips Claude's prompts"
	case 1:
		return whose[0] + " agent skips Claude's prompts (bypass)"
	}
	return andWords(whose) + " agents skip Claude's prompts (bypass)"
}

// modeLines is every mode an agent has, the most open first, with who has it,
// then the fleets nobody read.
func modeLines(fleets []modeFleet) []tui.MacLine {
	var lines []tui.MacLine
	for _, m := range modeWords() {
		var who []tui.MacLine
		for _, f := range fleets {
			if as := f.agents[m[0]]; len(as) > 0 {
				who = append(who, tui.MacLine{Text: f.name + "   " + strings.Join(as, ", ")})
			}
		}
		if len(who) == 0 {
			continue
		}
		lines = append(lines, tui.MacLine{Text: strings.TrimSpace(m[1] + "   " + m[0]), Head: true})
		if m[0] == "bypassPermissions" {
			lines = append(lines, tui.MacLine{Text: "Deny rules and skein's own guards still hold.", Dim: true})
		}
		lines = append(append(lines, who...), tui.MacLine{})
	}
	for _, f := range fleets {
		if f.unread != "" {
			lines = append(lines, tui.MacLine{Text: f.name + "   unread: " + f.unread, Dim: true})
		}
	}
	return append(lines, tui.MacLine{Text: "Whether agents ask before they act. Set permission_mode in the fleet's files; an agent's next start takes it.", Dim: true})
}

// floorRow is who puts the policy floor in place, and its page: what it holds
// and the step that places it. placed is what looking for a file at its place
// gave, nil for one that is there: no row says it is the floor, since nothing
// reads what it holds.
func floorRow(f *DoctorFloor, bypass int, placed error) tui.MacRow {
	const name = "Floor"
	if f == nil {
		return tui.MacRow{Name: name, Text: "none: no fleet's agents take one"}
	}
	checks, setup := names.Tool+" "+names.Doctor, names.Tool+" "+names.Init+""
	lines := []tui.MacLine{
		{Text: "A settings file Claude reads before any other. It holds for every Claude session on this computer, skein's or not:"},
		{Text: "· only the hooks in managed settings run"},
		{Text: "· telemetry is off"},
	}
	if bypass > 0 {
		lines = append(lines, tui.MacLine{Text: "· running without permission prompts stays allowed: " + plural(bypass, "agent needs", "agents need") + " it"})
	} else {
		lines = append(lines, tui.MacLine{Text: "· running without permission prompts is turned off"})
	}
	r := tui.MacRow{Name: name}
	switch {
	case f.Path == "":
		r.Text = "none: skein knows no place for it on this system"
		lines = append(lines, tui.MacLine{}, tui.MacLine{Text: "skein knows no place for it on this system, so it writes none."})
	case f.Writes:
		r.Text = "not installed · " + setup + " writes it"
		lines = append(lines, tui.MacLine{}, tui.MacLine{Text: "To put it in place", Head: true}, tui.MacLine{Text: setup + " writes it at " + f.Path})
	default:
		r.Text = "not installed · optional, needs an admin"
		lines = append(lines, tui.MacLine{}, tui.MacLine{Text: "To put it in place", Head: true},
			tui.MacLine{Text: checks + " prints it. A person with admin rights saves it at " + f.Path},
			tui.MacLine{}, tui.MacLine{Text: "To let skein write it", Head: true}, tui.MacLine{Text: "set write = true under [floor] in machine.toml"})
	}
	switch {
	case f.Path == "" || errors.Is(placed, fs.ErrNotExist):
	case placed != nil:
		r.Unread = account.Pathless(placed)
	default:
		r.Text = "a settings file is at its place"
	}
	r.Page = &tui.MacPage{Lines: lines, Typed: checks}
	return r
}

// policyRows is the policy floor's row and the permissions', read from every
// fleet's files.
func (s *appSource) policyRows() []tui.MacRow {
	ps, err := s.projects()
	if err != nil {
		why := cause(err)
		if errors.Is(err, spec.ErrEngineDown) {
			why = engineOff
		}
		return []tui.MacRow{{Name: "Permissions", Unread: why}, {Name: "Floor", Unread: why}}
	}
	fleets := s.modes(ps)
	bypass := 0
	for _, f := range fleets {
		bypass += len(f.agents["bypassPermissions"])
	}
	var floor *DoctorFloor
	for _, p := range ps {
		if floor = rosterFloor(s.d, p.File); floor != nil {
			break
		}
	}
	placed := fs.ErrNotExist
	if floor != nil && floor.Path != "" {
		_, placed = os.Lstat(floor.Path)
	}
	return []tui.MacRow{permissionsRow(fleets), floorRow(floor, bypass, placed)}
}
