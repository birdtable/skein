package databaseclient_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The socket's record is read to make a connection, and not for a call on one
// that is open. A program that ended, and was started again at another socket,
// is found at the next call.
//
// What it costs when this fails: every call the Engine makes reads a file and
// checks who may write it, or a database started again is never found.
func TestTheSocketRecordIsReadOnceAConnection(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	saying := func(build string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"build":"`+build+`"}`) // a reader that hung up is not this test's
		}
	}
	end := serveIn(t, state, saying("first"))
	p := databaseclient.At(state)
	t.Cleanup(p.Close)
	answers := func(when, want string) {
		t.Helper()
		if h, err := p.Health(t.Context()); err != nil || h.Build != want {
			t.Errorf("%s: it says %q, %v, want %q", when, h.Build, err, want)
		}
	}
	answers("as it starts", "first")
	recordIn(t, state, "nowhere")
	answers("on the connection that is open, the record damaged", "first")

	end()
	if _, err := p.Health(t.Context()); err == nil || errors.Is(err, databaseclient.ErrNoAnswer) || !strings.Contains(err.Error(), "nowhere") {
		t.Errorf("once it ended, the record damaged: %v, want what the record holds", err)
	}
	serveIn(t, state, saying("second"))
	answers("started again at another socket", "second")
}
