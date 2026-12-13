package door

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/dustin/go-humanize/english"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// reportRoute answers a POST of a fleet's span for the morning report, a
// page at a time, a list even where it has none: the rows' sessions, tokens and notes, and
// each session's messages sent in the span, read here from its transcript
// so the report's process parses none. The fleet need not be owned, and one
// with no database has none.
func reportRoute(mux *http.ServeMux, k Keeper) {
	mux.HandleFunc("POST "+spec.EngineReportPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.ReportAsk
		if !read(w, r, &m, &m.Contract) {
			return
		}
		rows, err := k.Ledger(r.Context(), m.Project, false)
		var found []spec.ReportAgent
		if err == nil && rows != nil {
			found, err = rows.Report(r.Context(), m)
		}
		var page spec.EngineReportRows
		if err == nil {
			page, err = reportPage(found, m)
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, page)
	})
}

// reportPage is the page of agents, by name, that one answer holds: those
// named after m's After, each with its messages sent, up to
// spec.DoorPageBytes, though never less than one agent. Only the page's
// agents' transcripts are read.
func reportPage(agents []spec.ReportAgent, m spec.ReportAsk) (spec.EngineReportRows, error) {
	out := spec.EngineReportRows{Contract: spec.DoorVersion, Agents: []spec.ReportAgent{}}
	size := 0
	for _, a := range agents {
		if m.After != "" && a.Agent <= m.After {
			continue
		}
		sentIn(&a, m.From, m.To)
		line, err := json.Marshal(a)
		if err != nil {
			return spec.EngineReportRows{}, fmt.Errorf("the size of %s's span: %w", a.Agent, err)
		}
		size += len(line) + 1
		if len(out.Agents) > 0 && size > spec.DoorPageBytes {
			out.More = true
			return out, nil
		}
		out.Agents = append(out.Agents, a)
	}
	return out, nil
}

// sentIn fills each of a's sessions' messages sent from from to to from
// its transcript, through the build's transcript reader; a session whose
// transcript can't be read says why, unread, never none (R5).
func sentIn(a *spec.ReportAgent, from, to time.Time) {
	rd, rdErr := spec.WiredTranscripts()
	for j := range a.Sessions {
		s := &a.Sessions[j]
		switch {
		case rdErr != nil:
			s.SentUnread = rdErr.Error()
		case s.Transcript == "":
			s.SentUnread = "the session names no transcript"
		default:
			s.Sent, s.SentUnread = sentOf(rd, s.Transcript, from, to)
		}
	}
}

// sentOf is the messages the transcript at path sent from from to to, with
// their text, and why it could not be read, or how many of its messages
// could not be read again.
func sentOf(rd spec.TranscriptReader, path string, from, to time.Time) ([]spec.ReportSent, string) {
	f, err := rd.NewCache(nil).Read(path)
	if err != nil {
		return []spec.ReportSent{}, err.Error()
	}
	out, lost := []spec.ReportSent{}, 0
	for _, s := range f.Sent {
		if s.At.Before(from) || s.At.After(to) {
			continue
		}
		text, ok := rd.SentText(f, s)
		if !ok {
			lost++
			continue
		}
		out = append(out, spec.ReportSent{To: s.To, At: s.At, Text: text})
	}
	if lost > 0 {
		return out, english.Plural(lost, "message", "") + " could not be read again"
	}
	return out, ""
}
