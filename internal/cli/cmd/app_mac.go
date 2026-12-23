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
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// mac is the This computer screen's reading, its rows in the design's order.
func (s *appSource) mac(ctx context.Context) []tui.MacRow {
	if s.unread != "" {
		return []tui.MacRow{{Name: "This computer", Unread: s.unread}}
	}
	now := time.Now()
	rows := []tui.MacRow{s.engineRow(ctx, now), s.accountsRow(ctx), s.diskRow(), s.slotsRow(now), s.dataRow(ctx, now)}
	return append(rows, s.policyRows()...) //nolint:contextcheck // the registry bounds its own wait on the Engine
}

// engineRow is since when the Engine runs, and its page; or what starts it
// while it is not up.
func (s *appSource) engineRow(ctx context.Context, now time.Time) tui.MacRow {
	r := tui.MacRow{Name: "Engine"}
	switch s.engine(ctx) {
	case tui.EngineUp:
		r.Text = "running"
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
		r.Text, r.Page = "running since "+clockWords(got.Run().StartedAt, now), enginePage(got, s.eventsWaiting(), s.engineLog(ctx), now)
	case tui.EngineNeverRan, tui.EngineDown:
		// what needs it, and so whether that is a fault, the app says
		r.Down = true
		r.Page = &tui.MacPage{Lines: []tui.MacLine{{}}}
		if !unitInstalled(ctx) {
			r.Page.Lines = append(r.Page.Lines, tui.MacLine{Text: "Start at login   off · it stops by itself when nothing needs it"})
		}
		r.Page.Lines = append(r.Page.Lines, logLine(s.engineLog(ctx)))
	case tui.EngineOther:
		r.Text = "runs another version · skein engine restart"
	case tui.EngineUnread:
		r.Unread = "it did not answer"
	}
	return r
}

// clockWords is at by the clock, with its day where that is not now's.
func clockWords(at, now time.Time) string {
	at = at.Local()
	if at.Format(time.DateOnly) == now.Local().Format(time.DateOnly) {
		return at.Format("15:04")
	}
	return at.Format("2 Jan 15:04")
}

// enginePage is what Engine opens: how it started and what keeps it up, each
// fleet's count line, the events that wait, when it was last down, whether it starts at login, off
// being no fault, its log, the rows that restart and stop it, and the jobs it does for itself, which take no job slot. A
// row it gave no answer for is left out. While it takes in what was kept as it was down, that is said first.
func enginePage(got engine.Looked, waits eventsWaiting, log *tui.MacPage, now time.Time) *tui.MacPage {
	run := got.Run()
	lines, edge := []tui.MacLine{{Start: true}}, "running since "+clockWords(run.StartedAt, now)
	if says := waits.catchingUp(run, now); says != "" {
		lines, edge = append(lines, tui.MacLine{Text: says}, tui.MacLine{}), "catching up"
	}
	row := func(name, says string) {
		lines = append(lines, tui.MacLine{Text: fmt.Sprintf("%-17s%s", name, says)})
	}
	if run.StartedBy == spec.EngineStartedByService {
		row("Started", "at login")
	} else {
		row("Started", "by a command")
	}
	switch {
	case run.RestsAt != nil:
		row("Stops by itself", "at "+clockWords(*run.RestsAt, now)+", nothing needs it")
	case run.NeededBy != "":
		row("Stays up because", run.NeededBy)
	}
	label := "Fleets"
	for _, f := range got.Fleets {
		row(label, f.Name+"  "+f.Says())
		label = ""
	}
	row("Events waiting", waits.says(now))
	if g := run.Gap; g != nil {
		row("Last down", clockWords(g.From, now)+"–"+clockWords(g.To, now)+", "+agoWords(g.To.Sub(g.From)))
	}
	if on := got.AtLogin; on != nil { // nil is said among the unread below
		says := "off · you start it, or a command that needs it"
		if *on {
			says = "on · it starts when you log in"
		}
		row("Start at login", says)
		lines[len(lines)-1].Login, lines[len(lines)-1].On = true, *on
	}
	for _, u := range got.Unread {
		lines = append(lines, tui.MacLine{Text: "unread: " + account.Pathless(errors.New(u)), Dim: true})
	}
	lines = append(lines, tui.MacLine{}, logLine(log), tui.MacLine{Text: fmt.Sprintf("%-17s", "Restart"), Restart: true}, tui.MacLine{Text: fmt.Sprintf("%-17s", "Stop"), Stop: true})
	if len(got.Jobs) > 0 {
		lines = append(lines, tui.MacLine{}, tui.MacLine{Text: "Its own jobs, which take no job slot", Head: true})
		for _, j := range got.Jobs {
			lines = append(lines, tui.MacLine{Text: ownJobName(j.Name) + "   " + ownJobWords(j, now), Dim: j.Unread != ""})
		}
	}
	return &tui.MacPage{Edge: edge, Lines: lines, Typed: names.Tool + " " + names.Engine}
}

// ownJobName is one of the Engine's own jobs in plain words, "writer acme" as
// "Saves changes, acme"; one with no words here keeps its own name.
func ownJobName(name string) string {
	kind, of, _ := strings.Cut(name, " ")
	says, ok := map[string]string{"writer": "Saves changes", "intake": "Takes in events", "compaction": "Tidies its data"}[kind]
	switch {
	case !ok:
		return name
	case of == "":
		return says
	}
	return says + ", " + of
}

// ownJobWords is what one of the Engine's own jobs does now.
func ownJobWords(j engine.JobLook, now time.Time) string {
	says := "idle"
	switch {
	case j.Unread != "":
		return "unread: " + j.Unread
	case j.BusyWith != "":
		says = "busy"
		if at, err := time.Parse(time.RFC3339, j.BusySince); err == nil {
			says += " since " + clockWords(at, now)
		}
	}
	if j.Waiting != nil && *j.Waiting > 0 {
		says += fmt.Sprintf(" · %d waiting", *j.Waiting)
		if j.LongestWaitS != nil {
			says += fmt.Sprintf(", the oldest %d s", *j.LongestWaitS)
		}
	}
	return says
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
	free := fmt.Sprintf("%.0f GiB free", float64(*d.Free)/(1<<30))
	return tui.MacRow{Name: "Disk", Text: free, Page: s.diskPage(free)}
}

// slotsRow is the machine's job slots, from their files, in one line, and its
// page: who holds each and who waits.
func (s *appSource) slotsRow(now time.Time) tui.MacRow {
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
	r.Text, r.Page = slotsWords(qs), slotsPage(qs, now)
	return r
}

// slotsWords is every queue in one line: the free slots of them all, or which
// are full and how many wait.
func slotsWords(qs []jobs.Queue) string {
	var full []string
	free, total, waiting := 0, 0, 0
	for _, q := range qs {
		free, total, waiting = free+q.Status.Free, total+q.Rule.Slots, waiting+len(q.Status.Waiting)
		if q.Status.Free == 0 {
			full = append(full, q.Name)
		}
	}
	tail := ""
	if waiting > 0 {
		tail = fmt.Sprintf(", %d waiting", waiting)
	}
	switch {
	case len(full) == 0 && free == total:
		return fmt.Sprintf("all %d free%s", total, tail)
	case len(full) == 0:
		return fmt.Sprintf("%d of %d free%s", free, total, tail)
	case len(full) == 1 && len(qs) > 1:
		return full[0] + " is full" + tail + " · the others have room"
	case len(full) == 1:
		return full[0] + " is full" + tail
	}
	return strings.Join(full, " and ") + " are full" + tail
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
func (s *appSource) modes(ps []registry.Project) []modeFleet {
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
	n, all := 0, 0
	var unread []string
	for _, f := range fleets {
		n += len(f.agents["bypassPermissions"])
		for _, as := range f.agents {
			all += len(as)
		}
		if f.unread != "" {
			unread = append(unread, f.name)
		}
	}
	r := tui.MacRow{Name: "Permissions", Text: "no agent runs without permission prompts"}
	if n > 0 {
		r.Text = plural(n, "agent runs", "agents run") + " without permission prompts"
	}
	if len(unread) == 1 {
		r.Text += " · " + unread[0] + " is unread"
	} else if len(unread) > 1 {
		r.Text += fmt.Sprintf(" · %d fleets are unread", len(unread))
	}
	r.Page = &tui.MacPage{Edge: plural(all, "agent", "agents"), Lines: modeLines(fleets), Typed: names.Tool + " " + names.Doctor}
	return r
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
// and the step that places it. No row says it is in place: nothing reads it.
func floorRow(f *DoctorFloor, bypass int) tui.MacRow {
	const name = "Policy floor"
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
		r.Text = setup + " writes it"
		lines = append(lines, tui.MacLine{}, tui.MacLine{Text: "To put it in place", Head: true}, tui.MacLine{Text: setup + " writes it at " + f.Path})
	default:
		r.Text = "optional, a person places it · ↵ says how"
		lines = append(lines, tui.MacLine{}, tui.MacLine{Text: "To put it in place", Head: true},
			tui.MacLine{Text: checks + " prints it. A person with admin rights saves it at " + f.Path},
			tui.MacLine{}, tui.MacLine{Text: "To let skein write it", Head: true}, tui.MacLine{Text: "set write = true under [floor] in machine.toml"})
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
		return []tui.MacRow{{Name: "Policy floor", Unread: why}, {Name: "Permissions", Unread: why}}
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
	return []tui.MacRow{floorRow(floor, bypass), permissionsRow(fleets)}
}
