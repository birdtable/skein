package databaseclient_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-files/trust"
	"github.com/birdtable/go-files/write"
	"github.com/birdtable/go-socket/listen"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// answering is a program whose stream answers each ask with the next of
// answers, a status and a body, and then hangs up, or hangs up with no answer
// for ""; asked is their queries so far.
func answering(t *testing.T, answers ...string) (p *databaseclient.Program, asked func() []string) {
	t.Helper()
	var (
		mu      sync.Mutex
		queries []string
	)
	p = serving(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		queries = append(queries, r.URL.RawQuery)
		status, body, _ := strings.Cut(answers[min(len(queries), len(answers))-1], " ")
		if status == "" {
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(map[string]int{"200": 200, "400": 400, "503": 503}[status])
		_, _ = io.WriteString(w, body) // a reader that hung up is not this test's
	})
	return p, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(queries)
	}
}

// serving is a program that answers each call with answer.
func serving(t *testing.T, answer http.HandlerFunc) *databaseclient.Program {
	t.Helper()
	state := isolate.TempDir(t)
	serveIn(t, state, answer)
	p := databaseclient.At(state)
	t.Cleanup(p.Close)
	return p
}

// serveIn starts a program that answers each call with answer, and records its
// socket in state; end ends it.
func serveIn(t *testing.T, state string, answer http.HandlerFunc) (end func()) {
	t.Helper()
	addr, err := listen.Local(testkit.ShortDir(t), "s")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	l, err := listen.Listen(ctx, addr)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(answer)
	_ = server.Listener.Close()
	server.Listener = l
	server.Start()
	t.Cleanup(server.Close)
	recordIn(t, state, addr)
	return server.Close
}

// recordIn has the socket record of state hold addr.
func recordIn(t *testing.T, state, addr string) {
	t.Helper()
	dir, err := trust.MkdirPrivate(filepath.Join(state, spec.DatabaseSocketFolder), trust.Who{})
	if err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(dir.Name(), spec.DatabaseSocketRecord)
	if err := errors.Join(dir.Close(), write.File(record, []byte(addr+"\n"), write.Mode(0o600))); err != nil {
		t.Fatal(err)
	}
}

// A reader asks a stopping program again, goes on after a break from the last
// move it handed on, and ends with why on what asking again won't mend.
//
// What it costs when this fails: a move made in a break is lost, or a reader
// asks for ever for what it will never be given.
func TestAReaderGoesOnFromTheLastMoveItHandedOn(t *testing.T) {
	t.Parallel()
	p, asked := answering(t,
		`503 {"error":"stopping"}`,
		`200 {"version":1}{"project":"acme","table":"ledger","cursor":{"run":"r 1","seq":5}}`,
		`400 {"error":"no such cursor"}`)
	var heard []string
	err := p.EachMove(t.Context(), func() []string { return []string{"acme"} }, func(m spec.Moved) { heard = append(heard, m.Project+" "+m.Table) })
	if no := (*spec.DatabaseRefusal)(nil); !errors.As(err, &no) || !strings.Contains(no.Text, "no such cursor") {
		t.Errorf("it ended on %v, want the program's refusal", err)
	}
	if want := []string{"", "", "run=r+1&seq=5"}; !slices.Equal(asked(), want) {
		t.Errorf("it asked %q, want %q", asked(), want)
	}
	if want := []string{"acme ", "acme ledger"}; !slices.Equal(heard, want) {
		t.Errorf("it handed on %q, want %q", heard, want)
	}
}

// A stream that does not begin as one is not read.
//
// What it costs when this fails: another program's answer is taken for word
// that nothing moved.
func TestAStreamThatDoesNotBeginAsOneIsRefused(t *testing.T) {
	t.Parallel()
	for _, first := range []string{"200 {}", "200 hello"} {
		p, _ := answering(t, first)
		err := p.EachMove(t.Context(), func() []string { return []string{"acme"} }, func(m spec.Moved) { t.Errorf("%s: it handed on %+v", first, m) })
		if err == nil || errors.Is(err, databaseclient.ErrNoAnswer) || errors.Is(err, context.Canceled) {
			t.Errorf("%s: it ended on %v, want why it can't be read", first, err)
		}
	}
}
