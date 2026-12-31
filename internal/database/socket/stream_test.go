package socket

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/commitstream"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// next is the next commit on moved, or fails t after a while.
func next(t *testing.T, moved <-chan spec.Moved) spec.Moved {
	t.Helper()
	select {
	case m, ok := <-moved:
		if !ok {
			t.Fatal("the stream ended")
		}
		return m
	case <-time.After(10 * time.Second):
		t.Fatal("no commit came")
	}
	return spec.Moved{}
}

// tables is a commit that moved each of names, naming no agent.
func tables(names ...string) []spec.Moved {
	out := make([]spec.Moved, len(names))
	for i, n := range names {
		out[i] = spec.Moved{Table: n}
	}
	return out
}

// what is m without its cursor: "<project>/<table>".
func what(m spec.Moved) string { return m.Project + "/" + m.Table }

// followed is a stream of acme and tidy, and a reader that follows it from
// now.
func followed(t *testing.T) (*commitstream.Stream, <-chan spec.Moved) {
	t.Helper()
	s := commitstream.New("skein-database", func() []string { return []string{"acme", "tidy"} })
	now, err := s.Follow(t.Context(), spec.StreamCursor{})
	if err != nil {
		t.Fatal(err)
	}
	return s, now
}

// Its route answers the version, then a line a commit after the query's
// cursor, and refuses a cursor it can't read.
//
// What it costs when this fails: no client of skein-database hears of a
// change.
func TestTheStreamsRouteSendsALineACommit(t *testing.T) {
	t.Parallel()
	s, now := followed(t)
	s.Moved("acme", tables("agent_state"))
	first := next(t, now)
	s.Moved("tidy", tables("events"))
	server := httptest.NewServer(Streams(s))
	t.Cleanup(server.Close)
	t.Cleanup(s.Stop) // before the server's close, which waits for the request

	get := func(query string) (status int, body *json.Decoder) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+spec.DatabaseStreamPath+query, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		return resp.StatusCode, json.NewDecoder(resp.Body)
	}
	status, lines := get("?run=" + first.Cursor.Run + "&seq=" + strconv.FormatInt(first.Cursor.Seq, 10))
	var open spec.DatabaseStreamOpen
	var m spec.Moved
	if err := errors.Join(lines.Decode(&open), lines.Decode(&m)); err != nil {
		t.Fatal(err)
	}
	if status != http.StatusOK || open.Version != spec.DatabaseMessagesVersion || what(m) != "tidy/events" {
		t.Errorf("%d, %+v then %+v", status, open, m)
	}
	if code, _ := get("?run=r1"); code != http.StatusBadRequest {
		t.Errorf("a cursor with no count: %d", code)
	}
}
