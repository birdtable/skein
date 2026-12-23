package cmd

// What the app's Engine page reads beside the Engine's own answer: the events
// kept on this computer until it takes them in, and its log. Both are files,
// so they read with the Engine down too.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// itsLog is the Engine page's row that opens its log, and that page's name.
const itsLog = "Its log"

// eventsWaiting is how many events wait for the Engine to take them in and
// since when the oldest does, or why that was not read.
type eventsWaiting struct {
	n      int
	oldest time.Time
	unread string
}

// eventsWaiting reads them from every fleet's folder of kept events.
func (s *appSource) eventsWaiting() eventsWaiting {
	n, oldest, err := engine.EventsWaiting(s.d.State)
	if err != nil {
		return eventsWaiting{unread: account.Pathless(err)}
	}
	return eventsWaiting{n: n, oldest: oldest}
}

// says is the row's words: never none where they were not read (R5).
func (e eventsWaiting) says(now time.Time) string {
	switch {
	case e.unread != "":
		return "unread: " + e.unread
	case e.n == 0:
		return "none"
	case e.n == 1:
		return "1, " + e.age(now) + " old"
	}
	return commas(e.n) + ", the oldest " + e.age(now)
}

// age is how long the oldest has waited, never 0 min.
func (e eventsWaiting) age(now time.Time) string {
	if d := now.Sub(e.oldest); d >= time.Minute {
		return agoWords(d)
	}
	return "under 1 min"
}

// catchingUp is what the page says first while events kept as the Engine was
// down still wait: how many and since when, and that each is kept. It is ""
// once they are in, and for an Engine that knows of no time down.
func (e eventsWaiting) catchingUp(run spec.EngineOwnRun, now time.Time) string {
	switch {
	case e.unread != "" || e.n == 0 || run.Gap == nil || !e.oldest.Before(run.Gap.To):
		return ""
	case e.n == 1:
		return "Catching up: 1 event waits, " + e.age(now) + " old. It isn't lost: skein keeps it until it's taken in."
	}
	return "Catching up: " + commas(e.n) + " events wait, the oldest " + e.age(now) + ". None is lost: skein keeps each until it's taken in."
}

// logLine is the row that opens the log's page.
func logLine(log *tui.MacPage) tui.MacLine {
	if log == nil {
		return tui.MacLine{}
	}
	return tui.MacLine{Text: itsLog, Opens: itsLog, Page: log}
}

// engineLog is the end of the Engine's log as skein engine logs gives it, nil
// where this skein reads none.
func (s *appSource) engineLog(ctx context.Context) *tui.MacPage {
	if EngineLogs == nil || EngineTraces == nil {
		return nil
	}
	tail, err := engine.Log(ctx, EngineLogs(s.d.State), EngineTraces(s.d.State))
	page := &tui.MacPage{Typed: names.Tool + " " + names.Engine + " " + names.Logs, AtEnd: true}
	for _, l := range tail.Lines {
		page.Lines = append(page.Lines, tui.MacLine{Text: l})
	}
	switch {
	case err != nil:
		page.Lines = append(page.Lines, tui.MacLine{Text: "unread: " + account.Pathless(err), Dim: true})
	case len(tail.Lines) == 0:
		page.Lines = append(page.Lines, tui.MacLine{Text: "It has written nothing yet.", Dim: true})
	case len(tail.Lines) == 1:
		page.Edge = "1 line"
	default:
		page.Edge = "its last " + plural(len(tail.Lines), "line", "lines")
	}
	for _, n := range tail.Notes {
		page.Lines = append(page.Lines, tui.MacLine{Text: n, Dim: true})
	}
	return page
}
