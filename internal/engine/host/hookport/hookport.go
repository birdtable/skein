// Package hookport is the Engine's port for a session's http hook: a
// listener on 127.0.0.1 with one call, a hook's question, answered by the
// Decider the socket's own hook call reaches. It is no door: it owns no
// fleet, takes no command and reads out no state. It is off unless a person
// turns it on.
//
// A port has no check of who connects, as the socket has, so each request
// carries its session's token (facts/hooktoken), and who is asking is read
// from that and never from the request. A page in a browser on this machine
// can reach the port too: a request that names an Origin, or a Host that is
// not the port's own, is refused before its token is looked at.
//
// Every answer that is not a decision is a status that is not 2xx, and the
// session's entry carries onFailure "block", so a request the port can't
// answer refuses the tool call (R9).
package hookport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/hooktoken"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Path is the one path the port answers, Config's event and an entry's guard
// word after it: POST Path/<event> or Path/<event>/<guard>.
const Path = spec.HookPortPath

// maxPayload is the most bytes a hook's payload may hold: a tool call's
// input whole, as the socket's hook call takes it.
const maxPayload = 6 << 20

// A Decider answers a hook's question, its record written before it returns.
type Decider interface {
	Decide(ctx context.Context, ask spec.HookAsk) (spec.HookAnswer, error)
}

// Config is what the port runs over: the port itself, the key its tokens
// are signed under, who answers, the runtime its sessions run, the one
// event they ask here, how long each entry has, and each question's id. Any
// other event is refused, so a token that got out can't say its agent
// stopped, or was prompted. Encode writes a refusal as the runtime reads
// one in an answer. Plain is how long the plain entry waits for the
// Decider before the answer is the one given alone.
type Config struct {
	Port    int
	Key     []byte
	Decider Decider
	Runtime string
	Event   string
	Budget  func(event, guard string) time.Duration
	NewID   func(time.Time) string
	Encode  func(event string, r spec.Reply, w io.Writer) error
	Plain   time.Duration
}

// Listen is a listener on 127.0.0.1 at port, and on no other address.
func Listen(ctx context.Context, port int) (net.Listener, error) {
	var lc net.ListenConfig
	l, err := lc.Listen(ctx, "tcp4", Addr(port))
	if err != nil {
		return nil, fmt.Errorf("the http hook's port %d: %w", port, err)
	}
	return l, nil
}

// Addr is the address of port, which a request's Host must name.
func Addr(port int) string { return fmt.Sprintf("127.0.0.1:%d", port) }

// Serve answers the port's calls on l until ctx ends, then closes it, a
// call still open 5 seconds later cut.
func Serve(ctx context.Context, l net.Listener, c Config) error {
	srv := &http.Server{Handler: Handler(c), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(l) }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	end, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := srv.Shutdown(end)
	if errors.Is(err, context.DeadlineExceeded) {
		err = srv.Close()
	}
	if serr := <-served; !errors.Is(serr, http.ErrServerClosed) {
		err = errors.Join(err, serr)
	}
	return err
}

// Handler answers the port's one call.
func Handler(c Config) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+Path+"/"+c.Event, c.ask)
	mux.HandleFunc("POST "+Path+"/"+c.Event+"/{guard}", c.ask)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, page := r.Header["Origin"]; page || r.Host != Addr(c.Port) {
			http.Error(w, "this port answers a session's hook, never a web page", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// ask puts one hook's question to the Decider as the session its token
// names, by the entry's deadline.
func (c Config) ask(w http.ResponseWriter, r *http.Request) {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	caller, err := hooktoken.Caller(c.Key, token)
	if err != nil {
		http.Error(w, "skein does not know this session's hook token", http.StatusUnauthorized)
		return
	}
	started, guard := time.Now(), r.PathValue("guard")
	by := started.Add(c.Budget(c.Event, guard))
	ctx, cancel := context.WithDeadline(r.Context(), by)
	defer cancel()
	payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPayload))
	if err != nil {
		http.Error(w, "the event did not read", http.StatusBadRequest)
		return
	}
	q := spec.HookAsk{Contract: spec.DoorVersion, ID: c.NewID(started), Runtime: c.Runtime, Event: c.Event, Guard: guard,
		Caller: caller, Payload: payload, Started: started, By: by}
	var a spec.HookAnswer
	if guard == "" {
		a, err = c.plain(ctx, q)
	} else {
		a, err = c.Decider.Decide(ctx, q)
	}
	switch {
	case err != nil:
		http.Error(w, "skein-engine gave no answer: "+err.Error(), http.StatusServiceUnavailable)
	case a.Exit != 0:
		c.refuse(w, strings.TrimSpace(string(a.Stderr)))
	case len(a.Stdout) == 0:
		answer(w, []byte("{}")) // the runtime reads a 2xx with no JSON object as a failure
	case !json.Valid(a.Stdout):
		http.Error(w, "skein-engine's answer is no JSON", http.StatusInternalServerError)
	default:
		answer(w, a.Stdout)
	}
}

// plain is the answer to the plain entry's question: the Decider's where it
// comes within c.Plain, else the one given alone, as the hook program gives
// it, since a slow Engine is not a down one. A guard of that entry fails
// open, so one that can't be given in the entry's time either lets the call
// through (R9). A fleet that is not set up stays refused.
func (c Config) plain(ctx context.Context, q spec.HookAsk) (spec.HookAnswer, error) {
	first := q
	if by := q.Started.Add(c.Plain); by.Before(q.By) {
		first.By = by
	}
	a, err := c.within(ctx, first)
	if err == nil || errors.Is(err, spec.ErrFleetNotSetUp) {
		return a, err
	}
	q.AloneAfter = time.Since(q.Started)
	a, err = c.within(ctx, q)
	if errors.Is(err, context.DeadlineExceeded) {
		return spec.HookAnswer{}, nil
	}
	return a, err
}

// within is the Decider's answer to q by q.By, context.DeadlineExceeded
// where it is later, though the Decider may still be at it: an answer made
// as its time ran out may be half of one.
func (c Config) within(ctx context.Context, q spec.HookAsk) (spec.HookAnswer, error) {
	ctx, cancel := context.WithDeadline(ctx, q.By)
	defer cancel()
	type decided struct {
		a   spec.HookAnswer
		err error
	}
	done := make(chan decided, 1)
	go func() {
		a, err := c.Decider.Decide(ctx, q)
		done <- decided{a, err}
	}()
	select {
	case d := <-done:
		if ctx.Err() == nil {
			return d.a, d.err
		}
	case <-ctx.Done():
	}
	return spec.HookAnswer{}, ctx.Err()
}

// refuse is what exit 2 does for a command hook, over http: a 2xx that says
// deny and why. Any other status is a hook that failed to the runtime, not a
// guard that said no; it is what goes out where the deny can't be written,
// and refuses the call all the same.
func (c Config) refuse(w http.ResponseWriter, why string) {
	var b bytes.Buffer
	if err := c.Encode(c.Event, spec.Reply{Deny: why}, &b); err != nil || b.Len() == 0 {
		http.Error(w, why, http.StatusForbidden)
		return
	}
	answer(w, b.Bytes())
}

func answer(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body) //nolint:errcheck // a runtime that hung up has no one left to tell
}
