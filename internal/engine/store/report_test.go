//go:build cgo

package store

import (
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The morning report's read sums every session of an agent in the span, not
// the one it is bound to now: builder-2, restarted twice, has three main
// sessions and a subagent's calls, all summed, while a session that ended
// before the span and a session no agent claims add nothing. The hub's call
// with a count unread is counted unread and adds nothing (R5). A note
// delivered within a minute of a session's start in the span is the wake
// that started it; the hub's session, begun before the span, woke nothing,
// and every note delivered in the span is counted. Each agent's tokens by
// kind are its span's calls alone, each call with no tool call a reply, split
// by the model and effort the call recorded, "" where it recorded none.
//
// What it costs when this fails: an agent restarted N times loses N
// sessions' tokens in the report (B-606), or a call left unread reads as 0.
func TestTheReportReadSumsEverySession(t *testing.T) {
	t.Parallel()
	db := recordDB(t)
	t0 := int64(1795141200000)
	h := func(n float64) string { return strconv.FormatInt(t0+int64(n*float64(time.Hour/time.Millisecond)), 10) }
	session := func(id, kind, agent, start, end string) {
		r := map[string]string{"id": id, "machine": "box", "kind": kind, "project": "acme", "started_at": start, "source_id": "1", "transcript_path": "/x/" + id + ".jsonl"}
		if agent != "" {
			r["agent"] = agent
		}
		if end != "" {
			r["ended_at"] = end
		}
		insertTSV(t, db, "sessions", r)
	}
	seq := 0
	call := func(sessionID, at string, in, out, cacheRead, cacheWrite string) {
		seq++
		r := map[string]string{"id": "c" + strconv.Itoa(seq), "session_id": sessionID, "seq": strconv.Itoa(seq), "at": at,
			"tokens_out": out, "cache_read": cacheRead, "cache_write": cacheWrite, "machine": "box", "source_id": "1", "at_offset": strconv.Itoa(seq)}
		if in != "" {
			r["tokens_in"] = in
		}
		insertTSV(t, db, "api_calls", r)
	}
	note := func(id, to, at string) {
		insertTSV(t, db, "messages", map[string]string{"action_id": id, "to_session_id": to, "delivered_at": at, "bytes": "10"})
	}
	session("s0", "main", "builder-2", h(-5), h(-1))
	session("s1", "main", "builder-2", h(0.5), h(2))
	session("s2", "main", "builder-2", h(3), h(5))
	session("s3", "main", "builder-2", h(6), "")
	session("sub", "subagent", "builder-2", h(6.5), h(7))
	session("h1", "main", "hub", h(-1), "")
	session("x1", "main", "", h(1), "")
	call("s0", h(-2), "1000", "1000", "1000", "1000")
	call("s1", h(1), "10", "1", "100", "5")
	call("s2", h(4), "20", "2", "200", "6")
	call("s3", h(7), "30", "3", "300", "7")
	call("sub", h(6.6), "40", "4", "400", "8")
	call("h1", h(2), "", "9", "90", "9")
	call("h1", h(2.5), "50", "5", "500", "1")
	call("x1", h(1.5), "7", "7", "7", "7")
	if _, err := db.ExecContext(t.Context(), `UPDATE api_calls SET model = 'm-a', effort = 'high' WHERE id = 'c2'`); err != nil {
		t.Fatal(err)
	}
	note("n1", "s2", strconv.FormatInt(t0+3*int64(time.Hour/time.Millisecond)+10_000, 10))
	note("n2", "s3", h(8))
	note("n3", "h1", h(-0.5))

	at := func(n float64) time.Time { v, _ := strconv.ParseInt(h(n), 10, 64); return time.UnixMilli(v).UTC() }
	got, err := reportOf(t.Context(), db, spec.ReportAsk{Project: "acme", From: at(0), To: at(10)})
	if err != nil {
		t.Fatal(err)
	}
	sess := func(id string, start float64, woke bool) spec.ReportSession {
		return spec.ReportSession{ID: id, Started: at(start), Transcript: "/x/" + id + ".jsonl", Sent: []spec.ReportSent{}, Woke: woke}
	}
	want := []spec.ReportAgent{
		{Agent: "builder-2", Sessions: []spec.ReportSession{sess("s1", 0.5, false), sess("s2", 3, true), sess("s3", 6, false)},
			Input: 100, Output: 10, CacheRead: 1000, CacheWrite: 26, Notes: 2, Kinds: []spec.ReportKind{
				{Kind: "reply", Actions: 3, Out: 9},
				{Kind: "reply", Model: "m-a", Effort: "high", Actions: 1, Out: 1},
			}},
		{Agent: "hub", Sessions: []spec.ReportSession{sess("h1", -1, false)}, Input: 50, Output: 5, CacheRead: 500, CacheWrite: 1, Unread: 1,
			Kinds: []spec.ReportKind{{Kind: "reply", Actions: 2, Out: 14, In: 51}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the span:\n%+v\nwant\n%+v", got, want)
	}

	one, err := reportOf(t.Context(), db, spec.ReportAsk{Project: "acme", From: at(5.5), To: at(10)})
	if err != nil || len(one) != 2 || len(one[0].Sessions) != 1 || one[0].Input != 70 {
		t.Errorf("a span holding only s3 reads it and the subagent alone: %+v, %v", one, err)
	}
	near, err := reportOf(t.Context(), db, spec.ReportAsk{Project: "acme", From: at(0), To: at(10), WakeWithin: 5 * time.Second})
	if err != nil || near[0].Sessions[1].Woke {
		t.Errorf("with wake_within 5s a note 10s after s2's start is no wake: %+v, %v", near, err)
	}
	none, err := reportOf(t.Context(), db, spec.ReportAsk{Project: "other", From: at(0), To: at(10)})
	if err != nil || none == nil || len(none) != 0 {
		t.Errorf("a fleet with no rows is an empty list: %+v, %v", none, err)
	}
}

// A session's transcript is the file its source row holds: the intake
// writes the session with its source and never a transcript_path, so the
// report names the source's path where the session's own column is empty,
// and the session's own column where it is set. A session whose source
// holds no path names none, and the report says so.
//
// What it costs when this fails: every session the intake wrote reads
// "names no transcript" in skein fleet report --check, and the night can never
// be judged.
func TestTheReportNamesTheTranscriptItsSourceHolds(t *testing.T) {
	t.Parallel()
	db := recordDB(t)
	t0 := int64(1795141200000)
	ms := strconv.FormatInt(t0, 10)
	insertTSV(t, db, "sources", map[string]string{"id": "7", "machine": "box", "kind": "transcript", "path": "/h/projects/p/s-src.jsonl", "first_read_at": ms, "last_read_at": ms})
	insertTSV(t, db, "sources", map[string]string{"id": "8", "machine": "box", "kind": "transcript", "first_read_at": ms, "last_read_at": ms})
	session := func(id, source, own string) {
		r := map[string]string{"id": id, "machine": "box", "kind": "main", "project": "acme", "agent": "hub", "started_at": strconv.FormatInt(t0+1000, 10), "source_id": source}
		if own != "" {
			r["transcript_path"] = own
		}
		insertTSV(t, db, "sessions", r)
	}
	session("s-src", "7", "")
	session("s-own", "7", "/own/s-own.jsonl")
	session("s-none", "8", "")

	got, err := reportOf(t.Context(), db, spec.ReportAsk{Project: "acme", From: time.UnixMilli(t0).UTC(), To: time.UnixMilli(t0 + 3600_000).UTC()})
	if err != nil || len(got) != 1 {
		t.Fatalf("the report: %+v, %v", got, err)
	}
	paths := map[string]string{}
	for _, s := range got[0].Sessions {
		paths[s.ID] = s.Transcript
	}
	want := map[string]string{"s-src": "/h/projects/p/s-src.jsonl", "s-own": "/own/s-own.jsonl", "s-none": ""}
	if !reflect.DeepEqual(paths, want) {
		t.Errorf("transcripts by session = %v, want %v", paths, want)
	}
}
