package hookport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/hooktoken"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// asked keeps each question and gives one answer.
type asked struct {
	asks   []spec.HookAsk
	answer spec.HookAnswer
	err    error
}

func (a *asked) Decide(_ context.Context, ask spec.HookAsk) (spec.HookAnswer, error) {
	a.asks = append(a.asks, ask)
	return a.answer, a.err
}

func config(d Decider) Config {
	return Config{Port: 48417, Key: bytes.Repeat([]byte{1}, 32), Decider: d, Runtime: "claude", Event: "PreToolUse", Plain: time.Minute,
		Budget: func(string, string) time.Duration { return time.Minute }, NewID: func(time.Time) string { return "id-1" },
		Encode: func(_ string, r spec.Reply, w io.Writer) error {
			return json.NewEncoder(w).Encode(map[string]string{"permissionDecision": "deny", "permissionDecisionReason": r.Deny})
		}}
}

func token(t *testing.T, c Config, agent string) string {
	t.Helper()
	tok, err := hooktoken.Mint(c.Key, spec.HookCaller{Project: "acme", Agent: agent, StartID: "01J"})
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// The port answers a session's hook and nothing else: the question reaches
// the Decider as the session its token names, whatever its payload says; a
// request with no token or another key's, one a web page made, one that
// names another host, another event than the one sessions ask here, and any
// path of the Engine's socket are refused, and none reaches the Decider.
//
// What it costs when this fails: a page open in a browser, or an agent
// under another's name, gets a tool call let through or reads the fleet; or
// a token that got out says its agent stopped.
func TestThePortAnswersASessionsHookAlone(t *testing.T) {
	t.Parallel()
	d := &asked{answer: spec.HookAnswer{Decision: spec.HookAllow}}
	c := config(d)
	h := Handler(c)
	mine := "Bearer " + token(t, c, "builder-2")
	send := func(method, path string, change func(*http.Request)) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), method, "http://"+Addr(c.Port)+path, strings.NewReader(`{"agent":"hub"}`))
		r.Header.Set("Authorization", mine)
		if change != nil {
			change(r)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := send(http.MethodPost, Path+"/PreToolUse/gate", nil); w.Code != http.StatusOK || w.Body.String() != "{}" {
		t.Fatalf("a session's hook: %d %q, want 200 and an empty object", w.Code, w.Body)
	}
	if len(d.asks) != 1 {
		t.Fatalf("%d questions, want 1", len(d.asks))
	}
	if q := d.asks[0]; q.Caller.Agent != "builder-2" || q.Event != "PreToolUse" || q.Guard != "gate" || string(q.Payload) != `{"agent":"hub"}` || q.By.Sub(q.Started) != time.Minute || q.ID != "id-1" {
		t.Errorf("the question is %+v", q)
	}
	auth := func(v string) func(*http.Request) { return func(r *http.Request) { r.Header.Set("Authorization", v) } }
	for name, x := range map[string]struct {
		method, path string
		change       func(*http.Request)
		want         int
	}{
		"no token":         {http.MethodPost, Path + "/PreToolUse", func(r *http.Request) { r.Header.Del("Authorization") }, 401},
		"a made-up token":  {http.MethodPost, Path + "/PreToolUse", auth("Bearer " + hooktoken.Prefix + "e30.AAAA"), 401},
		"an empty bearer":  {http.MethodPost, Path + "/PreToolUse", auth("Bearer "), 401},
		"a web page":       {http.MethodPost, Path + "/PreToolUse", func(r *http.Request) { r.Header.Set("Origin", "https://example.com") }, 403},
		"an opaque page":   {http.MethodPost, Path + "/PreToolUse", func(r *http.Request) { r.Header.Set("Origin", "null") }, 403},
		"a rebound name":   {http.MethodPost, Path + "/PreToolUse", func(r *http.Request) { r.Host = "example.com:48417" }, 403},
		"localhost":        {http.MethodPost, Path + "/PreToolUse", func(r *http.Request) { r.Host = "localhost:48417" }, 403},
		"a read":           {http.MethodGet, Path + "/PreToolUse", nil, 405},
		"another event":    {http.MethodPost, Path + "/Stop", nil, 404},
		"its guard":        {http.MethodPost, Path + "/Stop/wait", nil, 404},
		"the socket's ask": {http.MethodPost, spec.HookAskPath + "x", nil, 404},
		"the fleets":       {http.MethodGet, spec.EngineFleetsPath, nil, 404},
		"a command":        {http.MethodPost, spec.EngineApplyPath, nil, 404},
	} {
		if w := send(x.method, x.path, x.change); w.Code != x.want {
			t.Errorf("%s: %d, want %d", name, w.Code, x.want)
		}
	}
	if len(d.asks) != 1 {
		t.Errorf("a refused request reached the Decider: %+v", d.asks[1:])
	}
}

// An answer goes out as the runtime reads it: a decision's JSON as it is, a
// refusal by exit as a deny with its reason, which the runtime takes from a
// 2xx alone, and anything that is no decision, an Engine that can't answer or
// a payload over the limit, as a status that is not 2xx, which the entry's
// onFailure "block" refuses the tool call on.
//
// What it costs when this fails: a tool call the gate refused, or one
// nobody judged, goes ahead.
func TestWhatIsNoDecisionIsNoSuccess(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		d    asked
		body string
		want int
		says string
	}{
		"a deny":            {asked{answer: spec.HookAnswer{Stdout: []byte(`{"decision":"deny"}`)}}, "{}", 200, `{"decision":"deny"}`},
		"a refusal by exit": {asked{answer: spec.HookAnswer{Exit: 2, Stderr: []byte("the phase holds it")}}, "{}", 200, `"permissionDecision":"deny","permissionDecisionReason":"the phase holds it"`},
		"no answer":         {asked{err: errors.New("no database")}, "{}", 503, "no database"},
		"torn output":       {asked{answer: spec.HookAnswer{Stdout: []byte("oops")}}, "{}", 500, "no JSON"},
		"a huge payload":    {asked{}, strings.Repeat("x", maxPayload+1), 400, "did not read"},
	} {
		c := config(&x.d)
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+Addr(c.Port)+Path+"/PreToolUse", strings.NewReader(x.body))
		r.Header.Set("Authorization", "Bearer "+token(t, c, "builder-2"))
		w := httptest.NewRecorder()
		Handler(c).ServeHTTP(w, r)
		if w.Code != x.want || !strings.Contains(w.Body.String(), x.says) {
			t.Errorf("%s: %d %q, want %d saying %q", name, w.Code, w.Body, x.want, x.says)
		}
	}
}

// The listener is on 127.0.0.1, answers there, and is gone once its context
// ends.
//
// What it costs when this fails: the port is open to the network, or an
// Engine that stopped leaves it held and the next one can't listen.
func TestThePortListensOnThisMachineUntilItsEngineStops(t *testing.T) {
	t.Parallel()
	l, err := Listen(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	at, ok := l.Addr().(*net.TCPAddr)
	if !ok || !at.IP.Equal(net.IPv4(127, 0, 0, 1)) {
		t.Fatalf("it listens on %s", l.Addr())
	}
	c := config(&asked{answer: spec.HookAnswer{Stdout: []byte(`{"ok":true}`)}})
	c.Port = at.Port
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, l, c) }()
	r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+Addr(at.Port)+Path+"/PreToolUse", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+token(t, c, "builder-2"))
	resp, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(r)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	if cerr := resp.Body.Close(); err != nil || cerr != nil || resp.StatusCode != http.StatusOK || string(body) != `{"ok":true}` {
		t.Errorf("the port answered %d %q, %v", resp.StatusCode, body, err)
	}
	stop()
	if err := <-done; err != nil {
		t.Errorf("the port's stop: %v", err)
	}
	// asked of the listener: binding the port again could meet another program's
	if conn, err := l.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("the port is still held after its Engine stopped: %v, %v", conn, err)
	}
}
