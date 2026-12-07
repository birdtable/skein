package door

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// following is a keeper whose commits are moved, after any cursor, or
// that refuses with err; after is the cursor it was last asked from.
type following struct {
	*keeper
	moved []spec.Moved
	err   error
	after spec.StreamCursor
}

func (f *following) Follow(_ context.Context, after spec.StreamCursor) (<-chan spec.Moved, error) {
	f.after = after
	if f.err != nil {
		return nil, f.err
	}
	out := make(chan spec.Moved, len(f.moved))
	for _, m := range f.moved {
		out <- m
	}
	close(out)
	return out, nil
}

// The stream answers JSON lines: the contract first, then each commit, from
// the cursor its query names, or from now where it names none. A cursor
// that is half there or not a count is refused before the keeper is asked,
// a stream that can't be followed is 503, and a keeper that follows nothing
// has no stream.
//
// What it costs when this fails: a reader reads a stream of another
// contract, resumes from a cursor the engine never read, or is answered as
// if the engine had nothing to say.
func TestTheStreamAnswersItsCommitsAsLines(t *testing.T) {
	t.Parallel()
	m := spec.Moved{Project: "acme", Table: "agent_state", Cursor: spec.StreamCursor{Run: "r1", Seq: 7}}
	f := &following{keeper: &keeper{}, moved: []spec.Moved{m, {Project: "tidy", Cursor: m.Cursor}}}
	h := Handler(f)
	code, body := call(t, h, http.MethodGet, spec.EngineStreamPath+"?run=r1&seq=6", "")
	want := fmt.Sprintf("{\"contract\":%d}\n{\"project\":\"acme\",\"table\":\"agent_state\",\"cursor\":{\"run\":\"r1\",\"seq\":7}}\n"+
		"{\"project\":\"tidy\",\"table\":\"\",\"cursor\":{\"run\":\"r1\",\"seq\":7}}\n", spec.ContractVersion)
	if code != http.StatusOK || body != want || f.after != (spec.StreamCursor{Run: "r1", Seq: 6}) {
		t.Errorf("a stream from r1/6: %d, asked from %+v\n%s", code, f.after, body)
	}
	if call(t, h, http.MethodGet, spec.EngineStreamPath, ""); f.after != (spec.StreamCursor{}) {
		t.Errorf("a stream from now was asked from %+v", f.after)
	}
	f.after = spec.StreamCursor{Run: "untouched"}
	for _, q := range []string{"?run=r1", "?seq=6", "?run=r1&seq=x", "?run=r1&seq=-1"} {
		if code, body := call(t, h, http.MethodGet, spec.EngineStreamPath+q, ""); code != http.StatusBadRequest || f.after.Run != "untouched" {
			t.Errorf("%s: %d %s, the keeper asked from %+v", q, code, body, f.after)
		}
	}
	f.err = errors.New("skein-engine is stopping")
	if code, body := call(t, h, http.MethodGet, spec.EngineStreamPath, ""); code != http.StatusServiceUnavailable || !strings.Contains(body, "stopping") {
		t.Errorf("a stream that can't be followed: %d %s", code, body)
	}
	if code, _ := call(t, Handler(&keeper{}), http.MethodGet, spec.EngineStreamPath, ""); code == http.StatusOK {
		t.Error("a keeper that follows nothing answered a stream")
	}
}
