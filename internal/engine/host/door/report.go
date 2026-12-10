package door

import (
	"net/http"
	"time"

	"github.com/dustin/go-humanize/english"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// reportRoute answers a POST of a fleet's span for the morning report, a
// list even where it has none: the rows' sessions, tokens and notes, and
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
		got := []spec.ReportAgent{}
		if err == nil && rows != nil {
			var found []spec.ReportAgent
			found, err = rows.Report(r.Context(), m)
			got = append(got, found...)
		}
		if err != nil {
			refused(w, err)
			return
		}
		sentIn(got, m.From, m.To)
		answer(w, http.StatusOK, spec.EngineReportRows{Contract: spec.DoorVersion, Agents: got})
	})
}

// sentIn fills each session's messages sent from from to to from its
// transcript, through the build's transcript reader; a session whose
// transcript can't be read says why, unread, never none (R5).
func sentIn(agents []spec.ReportAgent, from, to time.Time) {
	rd, rdErr := spec.WiredTranscripts()
	for i := range agents {
		for j := range agents[i].Sessions {
			s := &agents[i].Sessions[j]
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
