package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// DownLine is what skein engine prints, alone, where the Engine does not run.
const DownLine = spec.EngineTitle + " isn't running. Start it: skein engine start"

// FleetLook is one fleet in `skein engine --json`: its agents as
// contract.Tally counts them, nil where they were not read, with why in
// Unread. LastRoundS is how many seconds ago its last round finished, nil
// where none is read. QueueStoppedAt is when its worker was no longer started,
// after it ended Ends times, so nothing queued there starts, and Acting that
// it starts again by itself, once what its last loop began has ended.
type FleetLook struct {
	Name           string `json:"name"`
	Running        *int   `json:"running"`
	Queued         *int   `json:"queued"`
	Off            *int   `json:"off"`
	Down           *int   `json:"down"`
	UnreadAgents   *int   `json:"unread_agents"`
	NeedsYou       *int   `json:"needs_you"`
	Unread         string `json:"unread,omitempty"`
	QueueStoppedAt string `json:"queue_stopped_at,omitempty"`
	Ends           int    `json:"ends,omitempty"`
	Acting         bool   `json:"acting,omitempty"`
	LastRoundS     *int   `json:"last_round_s"`
	// RoundGapS is how many seconds its loop waits after its last round
	// before one more that no message or stand-down hurries, longer after a
	// long round (spec.GapAfter): nil where no round is read.
	RoundGapS *float64 `json:"round_gap_s"`
	BusyS     *int     `json:"busy_s"`
	BusyWith  string   `json:"busy_with,omitempty"`
	LastUseS  *int     `json:"last_use_s"`
	UsedBy    string   `json:"used_by,omitempty"`

	line string
}

// Says is f's count line, and where its queue stopped, when, after how many
// ends, and the line that starts it again, or that it does so by itself.
func (f FleetLook) Says() string {
	s := f.line
	switch {
	case f.Unread != "":
		s = "unread: " + f.Unread
	case s == "":
		s = keyUnread
	}
	if f.QueueStoppedAt != "" {
		at, err := time.Parse(time.RFC3339, f.QueueStoppedAt)
		switch {
		case err != nil:
		case f.Acting:
			s += fmt.Sprintf(" · its queue stopped at %s: something its last loop began still runs, and it starts again by itself once that ends", at.Local().Format("15:04"))
		default:
			s += fmt.Sprintf(" · its queue stopped at %s, after its loop ended %d times (see engine.log); %s starts it again", at.Local().Format("15:04"), f.Ends, names.Expand(names.Tool+" {up}"))
		}
	}
	return s
}

// Count fills each fleet's counts with read's, the fleet whose agents it
// could not read saying why, never 0 (R5).
func (o *Looked) Count(read func(fleet string) (contract.Count, error)) {
	for i := range o.Fleets {
		f := &o.Fleets[i]
		c, err := read(f.Name)
		if err != nil {
			f.Unread = err.Error()
			continue
		}
		f.Running, f.Queued, f.Off, f.Down, f.UnreadAgents, f.NeedsYou = &c.Running, &c.Queued, &c.Off, &c.Down, &c.Unread, &c.NeedsYou
		f.line = c.Line()
	}
}

// JobLook is one background job in `skein engine --json`: seconds and
// milliseconds are nil where the Engine read none, and Unread says why a
// whole row is not read.
type JobLook struct {
	Name         string `json:"name"`
	BusyWith     string `json:"busy_with,omitempty"`
	BusySince    string `json:"busy_since,omitempty"`
	Waiting      *int   `json:"waiting"`
	LongestWaitS *int   `json:"longest_wait_s"`
	LastUnitMS   *int   `json:"last_unit_ms"`
	LastAt       string `json:"last_at,omitempty"`
	Unread       string `json:"unread,omitempty"`
	// Failed says when the job's last run failed and why, in words.
	Failed string `json:"failed,omitempty"`
}

// WaitLook is Count of What waiting since Since, in `skein engine --json`.
type WaitLook struct {
	What  string `json:"what"`
	Count int    `json:"count"`
	Since string `json:"since"`
}

// Looked is `skein engine --json`: AnswerMS is how long the Engine took to
// answer, and a field it holds no reading of is null (R5), with why in Unread.
type Looked struct {
	Since    string `json:"since"`
	AnswerMS int    `json:"answer_ms"`
	// AtLogin is whether the Engine starts at login, which the caller reads
	// from the login service; StartedBy is how this run started, NeededBy
	// what keeps it up, and RestsAt when it stops by itself if nothing comes.
	AtLogin   *bool       `json:"start_at_login"`
	StartedBy string      `json:"started_by"`
	NeededBy  string      `json:"needed_by,omitempty"`
	RestsAt   string      `json:"rests_at,omitempty"`
	Fleets    []FleetLook `json:"fleets"`
	Jobs      []JobLook   `json:"jobs"`
	HookP99   *int        `json:"hook_p99_ms"`
	Waiting   []WaitLook  `json:"waiting"`
	// Databases is each database the Engine holds open, as it read them:
	// memory by DuckDB's tag, temporary files, file and write-ahead log.
	Databases []spec.EngineDatabase `json:"databases"`
	// GoMemory is the Engine's own Go memory, outside every database's.
	GoMemory spec.EngineGoMemory `json:"go_memory"`
	// Cost is what the Engine process has spent since it started.
	Cost spec.EngineCost `json:"cost"`
	// Processes is the Engine and each process it started, by footprint and
	// RSS, a worker with its last rounds; Routes is the door's calls by
	// route and asker.
	Processes []spec.EngineProcess `json:"processes"`
	Routes    []spec.EngineRoute   `json:"routes"`
	Unread    []string             `json:"unread,omitempty"`
	// SafetyRound is how often each fleet's worker runs its safety round,
	// the round no event started: machine.toml's [engine] safety_round in
	// words, "off", or "" where machine.toml was not read.
	SafetyRound string `json:"safety_round,omitempty"`
	// SilenceRead is how long a working agent goes unheard before it is
	// read, machine.toml's [engine] silence_read, said as SafetyRound is.
	SilenceRead string `json:"silence_read,omitempty"`
	// AuditRead is how often a fleet's worker audits the events it was told,
	// machine.toml's [engine] audit_read, said as SafetyRound is. What the
	// audits found is each worker's, in Processes.
	AuditRead string `json:"audit_read,omitempty"`
	// HTTPHook is how machine.toml's [engine] http_hook stands, in words
	// (app/httphook), "" where it was not asked.
	HTTPHook string `json:"http_hook,omitempty"`

	run  spec.EngineOwnRun
	keep []spec.Keeping
	kerr error
	jobs spec.EngineJobs
	jerr error
	now  time.Time
}

// Run is the Engine's own run, as it answered.
func (l Looked) Run() spec.EngineOwnRun { return l.run }

// Look reads the Engine's own run and its fleets, uncounted (Count). A socket
// that does not answer is spec.ErrEngineDown; a fleets' read that fails is
// said in Unread and leaves the rest.
func Look(ctx context.Context, l spec.EngineLook, clock func() time.Time) (Looked, error) {
	t0 := clock()
	run, err := l.OwnRun(ctx)
	answered := clock().Sub(t0)
	if err != nil {
		return Looked{}, err
	}
	out := Looked{Since: run.StartedAt.UTC().Format(time.RFC3339), AnswerMS: int(answered.Milliseconds()), Fleets: []FleetLook{}, Databases: run.Databases, GoMemory: run.GoMemory, Cost: run.Cost, Processes: run.Processes, Routes: run.Routes, StartedBy: run.StartedBy, NeededBy: run.NeededBy, RestsAt: iso(run.RestsAt), run: run}
	if out.Databases == nil {
		out.Databases = []spec.EngineDatabase{}
	}
	if out.Processes == nil {
		out.Processes = []spec.EngineProcess{}
	}
	if out.Routes == nil {
		out.Routes = []spec.EngineRoute{}
	}
	out.keep, out.kerr = l.Keeping(ctx)
	if out.kerr != nil {
		out.Unread = append(out.Unread, "fleets: "+out.kerr.Error())
	}
	out.jobs, out.jerr = l.Jobs(ctx)
	if out.jerr != nil {
		out.Unread = append(out.Unread, "jobs: "+out.jerr.Error())
	}
	out.now = clock()
	out.Jobs, out.Waiting, out.HookP99 = []JobLook{}, []WaitLook{}, out.jobs.HookP99MS
	for _, j := range out.jobs.Jobs {
		out.Jobs = append(out.Jobs, out.jobLook(j))
	}
	for _, w := range out.jobs.Waiting {
		out.Waiting = append(out.Waiting, WaitLook{What: w.What, Count: w.Count, Since: w.Since.UTC().Format(time.RFC3339)})
	}
	for _, k := range out.keep {
		f := FleetLook{Name: k.Fleet}
		if k.State == spec.KeepingHeld {
			f.QueueStoppedAt, f.Ends, f.Acting = k.Since.UTC().Format(time.RFC3339), k.Ends, k.Acting
		}
		if k.LastRound != nil {
			s := int(out.now.Sub(*k.LastRound).Seconds())
			f.LastRoundS = &s
		}
		f.RoundGapS = gapOf(out.Processes, k.Fleet)
		if k.LastUse != nil {
			s := int(out.now.Sub(*k.LastUse).Seconds())
			f.LastUseS, f.UsedBy = &s, k.UsedBy
		}
		out.Fleets = append(out.Fleets, f)
	}
	return out, nil
}

// IsDown is whether err says the Engine does not run.
func IsDown(err error) bool { return errors.Is(err, spec.ErrEngineDown) }

// Lines is the plain-words block: since when the Engine is up and how it was
// started, what it does for itself, then each fleet and its settings.
func (o Looked) Lines() []string {
	ls := []string{fmt.Sprintf("%s   up since %s · %s", spec.EngineTitle, o.run.StartedAt.Local().Format("15:04"), Stays(o.run)), ""}
	ls = append(append(ls, o.jobLines()...), "Fleets")
	switch {
	case o.kerr != nil:
		ls = append(ls, fmt.Sprintf("  unread: %v", o.kerr))
	case len(o.keep) == 0:
		ls = append(ls, "  none")
	}
	for _, f := range o.Fleets {
		ls = append(ls, fmt.Sprintf("  %-8s %s", f.Name, f.Says()))
	}
	if o.SafetyRound != "" {
		ls = append(ls, "Safety round", "  "+o.SafetyRound)
	}
	ls = append(ls, gapLines(o.Processes)...)
	if o.SilenceRead != "" {
		ls = append(ls, "Silence read", "  "+o.SilenceRead)
	}
	if o.AuditRead != "" {
		ls = append(ls, "Audit", "  "+o.AuditRead)
		for _, p := range o.Processes {
			if p.Audit != nil {
				ls = append(ls, fmt.Sprintf("  %-8s %s", p.Fleet, auditWords(*p.Audit)))
			}
		}
	}
	if o.HTTPHook != "" {
		ls = append(ls, "HTTP hook", "  "+o.HTTPHook)
	}
	ls = append(ls, o.waitLines()...)
	ls = append(ls, processLines(o.Processes)...)
	ls = append(ls, databaseLines(o.Databases, o.GoMemory)...)
	return append(ls, routeLines(o.Routes)...)
}

// auditWords is what a worker's audits found, in the block's words.
func auditWords(a spec.EngineAudit) string {
	if a.LastAt == nil {
		return "no audit yet since its loop started"
	}
	w := fmt.Sprintf("last at %s, %d since its loop started · no event missed", a.LastAt.Local().Format("15:04"), a.Audits)
	if a.Misses == 0 {
		return w
	}
	var by []string
	for _, kind := range slices.Sorted(maps.Keys(a.ByEvent)) {
		by = append(by, fmt.Sprintf("%s %d", kind, a.ByEvent[kind]))
	}
	return strings.TrimSuffix(w, "no event missed") + fmt.Sprintf("events missed %d: %s", a.Misses, strings.Join(by, ", "))
}

// jobLook is j in the JSON's shape.
func (o Looked) jobLook(j spec.JobState) JobLook {
	l := JobLook{Name: j.Name, BusyWith: j.BusyWith, Waiting: j.Waiting, Unread: j.Unread}
	if j.Failed != "" {
		l.Failed = failedWords(j.Failed)
	}
	if j.BusySince != nil {
		l.BusySince = j.BusySince.UTC().Format(time.RFC3339)
	}
	if j.LongestWait != nil {
		s := int(j.LongestWait.Seconds())
		l.LongestWaitS = &s
	}
	if j.LastAt != nil {
		l.LastAt = j.LastAt.UTC().Format(time.RFC3339)
	}
	if j.LastUnit != nil {
		ms := int(j.LastUnit.Milliseconds())
		l.LastUnitMS = &ms
	}
	return l
}

// jobNames is the Engine's own jobs in a person's words, by the names the
// Engine gives them. Any other is said by its own name.
var jobNames = map[string]string{"writer": "Saves changes", "intake": "Takes in events", "compaction": "Tidies its data"} //nolint:gochecknoglobals // a table, read only

// jobLines is each job the Engine does for itself, the machine's first and
// then each fleet's under its name, in the Engine's order.
func (o Looked) jobLines() []string {
	switch {
	case o.jerr != nil:
		return []string{fmt.Sprintf("  its own jobs are unread: %v", o.jerr)}
	case len(o.jobs.Jobs) == 0:
		return []string{"  its own jobs: none read"}
	}
	of := map[string][]string{}
	var whose []string
	for _, j := range o.jobs.Jobs {
		name, fleet, _ := strings.Cut(j.Name, " ")
		if fleet == "" {
			fleet = "this computer"
		}
		if w, ok := jobNames[name]; ok {
			name = w
		}
		if _, ok := of[fleet]; !ok {
			whose = append(whose, fleet)
		}
		of[fleet] = append(of[fleet], fmt.Sprintf("    %-18s %s", name, jobWords(j)))
	}
	var ls []string
	for _, w := range whose {
		ls = append(append(ls, "  "+w), of[w]...)
	}
	return ls
}

// waitLines is what waits on the Engine, and how fast it answers a hook.
func (o Looked) waitLines() []string {
	ls := []string{"Waiting"}
	switch {
	case o.jerr != nil:
		return append(ls, "  unread", "Hook answers", "  p99 unread")
	case len(o.jobs.Waiting) == 0:
		ls = append(ls, "  nothing")
	}
	for _, w := range o.jobs.Waiting {
		ls = append(ls, fmt.Sprintf("  %d %s since %s", w.Count, w.What, w.Since.Local().Format("15:04")))
	}
	p99 := "p99 unread: the Engine has answered no hook call yet"
	if o.HookP99 != nil {
		p99 = fmt.Sprintf("p99 %d ms", *o.HookP99)
	}
	return append(ls, "Hook answers", "  "+p99+fmt.Sprintf(" · this page in %d ms", o.AnswerMS))
}

// jobWords says j: idle or busy since when, what waits for it, when it last
// ran, and a last run that failed. What it is busy with is --json's.
func jobWords(j spec.JobState) string {
	if j.Unread != "" {
		return "unread: " + j.Unread
	}
	w := "idle"
	switch {
	case j.BusySince != nil:
		w = "busy since " + j.BusySince.Local().Format("15:04")
	case j.Failed != "":
		w = failedWords(j.Failed)
	case j.LastAt != nil:
		w = "last at " + j.LastAt.Local().Format("15:04")
		if j.LastUnit != nil {
			w += ", took " + took(*j.LastUnit)
		}
	}
	if j.Waiting != nil && *j.Waiting > 0 {
		w += fmt.Sprintf(" · %d waiting", *j.Waiting)
		if j.LongestWait != nil {
			w += ", the oldest " + age(*j.LongestWait)
		}
	}
	return w
}

// failedWords is a job's last run that failed, "<when>: <why>" as the store
// says it, with its time in this computer's.
func failedWords(failed string) string {
	if at, why, ok := strings.Cut(failed, ": "); ok {
		if t, err := time.Parse(time.RFC3339, at); err == nil {
			failed = t.Local().Format("15:04") + ": " + why
		}
	}
	return "failed at " + failed + ". The data is as it was."
}

// took is d in milliseconds under a second, else as age says it.
func took(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return age(d)
}

// age is d in whole seconds under two minutes, else in whole minutes.
func age(d time.Duration) string {
	if d < 2*time.Minute {
		return fmt.Sprintf("%d s", int(d.Seconds()))
	}
	return fmt.Sprintf("%d min", int(d.Minutes()))
}
