package cmd

// The app's Engine page, frames 7.4 and 7.5 of the agreed design page, and the
// two it opens: the fleets the Engine keeps, and Busy with, 7.8, its own jobs.

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// noneWord is a count of nothing, where it was read.
const noneWord = "none"

// The rows of the Engine's page that open a page of their own, its log beside
// them, and those pages' names.
const (
	itsFleets = "Fleets"
	itsJobs   = "Busy with"
)

// pageRow is one of the page's rows, its name in a column.
func pageRow(name, says string) tui.MacLine {
	return tui.MacLine{Text: strings.TrimRight(fmt.Sprintf("%-17s%s", name, says), " ")}
}

// enginePage is what Engine opens: since when it runs and how it was started,
// or, while it takes in what was kept as it was down, that; then its fleets,
// whether it starts at login, the events that wait and when it was last down,
// its own jobs, its log, and the rows that restart and stop it. What it gave
// no answer for is left out.
func enginePage(got engine.Looked, waits eventsWaiting, log *tui.MacPage, now time.Time) *tui.MacPage {
	run := got.Run()
	started := "by a command"
	if run.StartedBy == spec.EngineStartedByService {
		started = "at login"
	}
	since := clockWords(run.StartedAt, now)
	first, edge := "Running since "+since+", started "+started+".", "up since "+since
	if says := waits.catchingUp(run, now); says != "" {
		first, edge = says, "catching up"
	}
	fleets := pageRow(itsFleets+" …", keptWords(got.Fleets, now))
	fleets.Opens, fleets.Page = itsFleets, keptPage(got, now)
	lines := []tui.MacLine{{Start: true}, {Text: first, Says: true}, {}, fleets}
	if on := got.AtLogin; on != nil { // nil is said among the unread below
		lines = append(lines, loginRow(*on))
	}
	events := waits.says(now)
	if g := run.Gap; g != nil {
		last := " · last down "
		if edge == "catching up" {
			last = " · down "
		}
		events += last + agoWords(g.To.Sub(g.From)) + ", " + clockWords(g.From, now) + " to " + clockWords(g.To, now)
	}
	lines = append(lines, pageRow("Events waiting", events))
	if len(got.Jobs) > 0 {
		page := jobsPage(got.Jobs, now)
		busy := pageRow(itsJobs+" …", page.Edge)
		busy.Opens, busy.Page = itsJobs, page
		lines = append(lines, busy)
	}
	restart, stop := pageRow("Restart", ""), pageRow("Stop …", "")
	restart.Text, stop.Text = fmt.Sprintf("%-17s", restart.Text), fmt.Sprintf("%-17s", stop.Text)
	restart.Restart, stop.Stop = true, true
	lines = append(lines, tui.MacLine{}, logLine(log), restart, stop)
	if len(got.Unread) > 0 {
		lines = append(lines, tui.MacLine{})
	}
	for _, u := range got.Unread {
		lines = append(lines, tui.MacLine{Text: "unread: " + account.Pathless(errors.New(u)), Dim: true})
	}
	return &tui.MacPage{Edge: edge, Lines: lines, Typed: names.Tool + " " + names.Engine}
}

// loginRow is whether the Engine starts at login, which ↵ changes. Off is no
// fault: it is how skein comes.
func loginRow(on bool) tui.MacLine {
	l := pageRow("Start at login", "off · stops by itself once nothing needs it")
	if on {
		l = pageRow("Start at login", "on · it starts when you log in")
	}
	l.Login, l.On = true, on
	return l
}

// keptWords is the fleets the Engine keeps in one line: their names, then each
// whose queue stopped, and when.
func keptWords(fleets []engine.FleetLook, now time.Time) string {
	var names, stopped []string
	for _, f := range fleets {
		if at, err := time.Parse(time.RFC3339, f.QueueStoppedAt); err == nil {
			stopped = append(stopped, f.Name+"'s queue stopped at "+clockWords(at, now))
			continue
		}
		names = append(names, f.Name)
	}
	if len(fleets) == 0 {
		return noneWord
	}
	if len(names) > 3 {
		names = []string{plural(len(names), "fleet", "fleets")}
	}
	if len(names) > 0 {
		stopped = append([]string{andWords(names)}, stopped...)
	}
	return strings.Join(stopped, " · ")
}

// andWords is words as a list: "a", "a and b", "a, b and c".
func andWords(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// keptPage is what Fleets opens there: each fleet's count line, and what keeps
// the Engine up or when it stops by itself.
func keptPage(got engine.Looked, now time.Time) *tui.MacPage {
	run, width := got.Run(), 10
	p := &tui.MacPage{Edge: plural(len(got.Fleets), "fleet", "fleets"), Typed: names.Tool + " " + names.Engine}
	for _, f := range got.Fleets {
		width = max(width, utf8.RuneCountInString(f.Name))
	}
	for _, f := range got.Fleets {
		p.Lines = append(p.Lines, tui.MacLine{Text: fmt.Sprintf("%-*s   %s", width, f.Name, f.Says())})
	}
	switch {
	case run.RestsAt != nil:
		p.Lines = append(p.Lines, tui.MacLine{}, tui.MacLine{Text: "Nothing needs the Engine: it stops by itself at " + clockWords(*run.RestsAt, now) + ".", Dim: true})
	case run.NeededBy != "":
		p.Lines = append(p.Lines, tui.MacLine{}, tui.MacLine{Text: "The Engine stays up because " + run.NeededBy + ".", Dim: true})
	}
	return p
}

// jobsPage is what Busy with opens: each job the Engine does for itself, the
// busy ones first, and those it could not read apart, never idle (R5).
func jobsPage(jobs []engine.JobLook, now time.Time) *tui.MacPage {
	width, by := 9, map[string][]tui.MacLine{}
	for _, j := range jobs {
		kind, _, _ := strings.Cut(j.Name, " ")
		width = max(width, utf8.RuneCountInString(kind))
	}
	for _, j := range jobs {
		kind, _, _ := strings.Cut(j.Name, " ")
		head := "Idle"
		switch {
		case j.Unread != "":
			head = "Unread"
		case j.BusyWith != "":
			head = "Busy"
		}
		by[head] = append(by[head], tui.MacLine{Text: fmt.Sprintf("%-*s   %s", width, kind, jobWords(j, now)), Opens: j.Name, Page: jobPage(j, now)})
	}
	p := &tui.MacPage{Edge: "all idle", Typed: names.Tool + " " + names.Engine,
		Lines: []tui.MacLine{{Text: "Each job: what it's doing, how long its last one took, what waits.", Says: true}, {}}}
	switch busy, unread := len(by["Busy"]), len(by["Unread"]); {
	case busy > 0:
		p.Edge = strconv.Itoa(busy) + " busy"
	case unread > 0:
		p.Edge = strconv.Itoa(unread) + " unread"
	}
	for _, head := range []string{"Busy", "Idle", "Unread"} {
		if len(by[head]) > 0 {
			p.Lines = slices.Concat(p.Lines, []tui.MacLine{{Text: head, Head: true}}, by[head])
		}
	}
	return p
}

// jobWords is one job in a line: what it does and for how long so far, or when
// it last ran, then how long its last one took and what waits. A figure the
// Engine gave none of is left out.
func jobWords(j engine.JobLook, now time.Time) string {
	_, fleet, _ := strings.Cut(j.Name, " ")
	if j.Unread != "" {
		return strings.TrimPrefix(fleet+" · ", " · ") + j.Unread
	}
	var says []string
	if j.BusyWith != "" {
		says = append(says, busyWords(j, now))
		if j.LastUnitMS != nil {
			says = append(says, "last "+tookWords(*j.LastUnitMS))
		}
	} else {
		last := lastWords(j, now)
		if fleet != "" {
			last = fleet + " · " + last
		}
		says = append(says, last)
	}
	if j.Waiting != nil && *j.Waiting > 0 {
		says = append(says, commas(*j.Waiting)+" waiting")
	}
	return strings.Join(says, "   ")
}

// busyWords is what j does now, whose it is, and for how long so far.
func busyWords(j engine.JobLook, now time.Time) string {
	kind, fleet, _ := strings.Cut(j.Name, " ")
	what := j.BusyWith
	if kind == "intake" {
		what = "events"
	}
	if fleet != "" {
		what = fleet + "'s " + what
	}
	if at, err := time.Parse(time.RFC3339, j.BusySince); err == nil {
		what += ", " + tookWords(int(max(now.Sub(at), 0).Truncate(time.Second).Milliseconds())) + " so far"
	}
	return what
}

// lastWords is when j last ran and what it took, as far as the Engine says.
func lastWords(j engine.JobLook, now time.Time) string {
	at, err := time.Parse(time.RFC3339, j.LastAt)
	switch {
	case j.Failed != "":
		return j.Failed
	case err == nil && j.LastUnitMS != nil:
		return "last at " + clockWords(at, now) + ", took " + tookWords(*j.LastUnitMS)
	case err == nil:
		return "last at " + clockWords(at, now)
	case j.LastUnitMS != nil:
		return "last took " + tookWords(*j.LastUnitMS)
	}
	return "none yet since the Engine started"
}

// tookWords is ms in milliseconds under a tenth of a second, in seconds under
// two minutes, and in minutes from there.
func tookWords(ms int) string {
	switch {
	case ms < 100:
		return strconv.Itoa(ms) + " ms"
	case ms < 10_000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(ms)/1000), ".0") + " s"
	case ms < 120_000:
		return strconv.Itoa(ms/1000) + " s"
	}
	return agoWords(time.Duration(ms) * time.Millisecond)
}

// jobPage is one job alone: what it is for, and each figure the Engine gave.
func jobPage(j engine.JobLook, now time.Time) *tui.MacPage {
	p := &tui.MacPage{Edge: "idle", Typed: names.Tool + " " + names.Engine, Lines: []tui.MacLine{{Text: ownJobName(j.Name) + ".", Says: true}, {}}}
	if j.Unread != "" {
		p.Edge = "unread"
		p.Lines = append(p.Lines, tui.MacLine{Text: "unread: " + j.Unread, Dim: true})
		return p
	}
	if j.BusyWith != "" {
		p.Edge = "busy"
		says := j.BusyWith
		if at, err := time.Parse(time.RFC3339, j.BusySince); err == nil {
			says += ", since " + clockWords(at, now)
		}
		p.Lines = append(p.Lines, pageRow("Busy with", says))
	}
	p.Lines = append(p.Lines, pageRow("Last one", lastWords(j, now)))
	switch {
	case j.Waiting == nil:
	case *j.Waiting == 0:
		p.Lines = append(p.Lines, pageRow("Waiting", "nothing"))
	case j.LongestWaitS != nil:
		p.Lines = append(p.Lines, pageRow("Waiting", commas(*j.Waiting)+", the oldest "+tookWords(*j.LongestWaitS*1000)))
	default:
		p.Lines = append(p.Lines, pageRow("Waiting", commas(*j.Waiting)))
	}
	return p
}

// ownJobName is one of the Engine's own jobs in plain words, "writer acme" as
// "Saves changes, acme"; one with no words here keeps its own name.
func ownJobName(name string) string {
	kind, of, _ := strings.Cut(name, " ")
	says, ok := map[string]string{"writer": "Saves changes", "intake": "Takes in events", "compaction": "Tidies its data", "measures": "Measures what runs"}[kind]
	switch {
	case !ok:
		return name
	case of == "":
		return says
	}
	return says + ", " + of
}
