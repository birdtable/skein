package door

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-socket/dial"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// askedReader is a transcript reader whose ContextOf answers each agent by
// its folder's length, and keeps what it was asked, several at once.
type askedReader struct {
	spec.TranscriptReader
	mu    sync.Mutex
	homes []string
	at    time.Time
}

func (r *askedReader) ContextOf(homes []string, q spec.ContextAsk, at time.Time) spec.ContextReading {
	r.mu.Lock()
	r.homes, r.at = homes, at
	r.mu.Unlock()
	if q.Session == "" {
		return spec.ContextReading{Agent: q.Agent, Unread: "no transcript in its folders"}
	}
	out := spec.ContextReading{Agent: q.Agent, Context: new(len(q.Dir))}
	if q.Mode {
		out.Mode = "acceptEdits"
	}
	if q.LastText {
		out.LastText = "the last word"
	}
	return out
}

// The agents' contexts are read through the wired transcript reader, one an
// agent in the order asked, with the ask's homes and time, for a fleet the
// engine does not own, with the mode and the last text where asked; an
// agent with none is unread, never 0, and with no
// reader wired the read is refused, so the asker says the contexts unread.
//
// What it costs when this fails: status shows no context for a fleet with
// no database, or 0 for one nobody read, or a figure while no reader read
// one.
func TestTheContextsAreReadThroughTheWiredReader(t *testing.T) { //nolint:paralleltest // serial: it wires the build's transcript reader
	h := Handler(&keeper{})
	at := time.Date(2026, 12, 9, 0, 30, 0, 0, time.UTC)
	ask := fmt.Sprintf(`{"contract":%d,"project":"tidy","at":"%s","homes":["/home/x/.claude"],"agents":[{"agent":"hub","dir":"/acme/hub","session":"s1","mode":true,"lastText":true},{"agent":"builder","dir":"/acme/builder"}]}`,
		spec.DoorVersion, at.Format(time.RFC3339))

	restore := spec.RegisterTranscripts(nil)
	if code, body := call(t, h, http.MethodPost, spec.EngineContextsPath, ask); code != http.StatusInternalServerError || !strings.Contains(body, "the transcript reader") {
		t.Errorf("with no reader wired: %d %s, want it refused", code, body)
	}
	restore()

	rd := &askedReader{}
	t.Cleanup(spec.RegisterTranscripts(rd))
	code, body := call(t, h, http.MethodPost, spec.EngineContextsPath, ask)
	if code != http.StatusOK {
		t.Fatalf("the read: %d %s", code, body)
	}
	var got spec.EngineContextRows
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if got.Contract != spec.DoorVersion || len(got.Contexts) != 2 {
		t.Fatalf("answer %+v", got)
	}
	if hub := got.Contexts[0]; hub.Agent != "hub" || hub.Context == nil || *hub.Context != len("/acme/hub") || hub.Mode != "acceptEdits" || hub.LastText != "the last word" {
		t.Errorf("hub: %+v", hub)
	}
	if b := got.Contexts[1]; b.Agent != "builder" || b.Context != nil || b.Unread == "" || b.Mode != "" || strings.Contains(body, `"context":0`) {
		t.Errorf("builder, with no transcript: %+v in %s", b, body)
	}
	if len(rd.homes) != 1 || rd.homes[0] != "/home/x/.claude" || !rd.at.Equal(at) {
		t.Errorf("the reader was asked under %v at %v", rd.homes, rd.at)
	}
}

// slowReader is a transcript reader whose ContextOf holds until it is let
// go, as a round over a large transcript does, and closes in as it starts.
type slowReader struct {
	spec.TranscriptReader
	once, gone sync.Once
	in, let    chan struct{}
}

// letGo ends the hold, once.
func (r *slowReader) letGo() { r.gone.Do(func() { close(r.let) }) }

func (r *slowReader) ContextOf(_ []string, q spec.ContextAsk, _ time.Time) spec.ContextReading {
	r.once.Do(func() { close(r.in) })
	<-r.let
	return spec.ContextReading{Agent: q.Agent, Context: new(1)}
}

// statusWaits is how long skein agent waits for the Engine's answer
// (statusread.EngineDeadline), past which it says the Engine unread.
const statusWaits = 2 * time.Second

// While a round's read of the contexts is slow, the door still answers the
// read skein agent asks (the fleet's agents) and "are you up", each
// within the time status waits; the slow read answers once its reader
// does. The Engine's worker asks for the contexts through this same
// socket, so its round holds no other caller.
//
// What it costs when this fails: a fleet with one large transcript leaves
// status saying the Engine did not answer, and the hooks that ask the
// socket wait, for as long as each round reads.
func TestASlowContextsReadHoldsNoOtherCall(t *testing.T) { //nolint:paralleltest // serial: it wires the build's transcript reader
	k := &keeper{}
	at := time.Date(2026, 12, 10, 6, 0, 0, 0, time.UTC)
	if err := k.rows.PutAgentState(t.Context(), spec.AgentState{Project: "acme", Agent: "hub", Machine: "box", State: spec.AgentRunning,
		Launcher: "tmux", Since: at, Seen: at}); err != nil {
		t.Fatal(err)
	}
	d, err := Open(t.Context(), filepath.Join(testkit.ShortDir(t), Folder), k)
	if errors.Is(err, ErrNotHere) {
		t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // tests.admission.5: Windows has no Unix socket; the refusal is what it gives
	}
	if err != nil {
		t.Fatal(err)
	}
	was := contextsWithin
	contextsWithin = time.Minute // the one read asked for is held for as long as this test looks
	t.Cleanup(func() { contextsWithin = was })
	rd := &slowReader{in: make(chan struct{}), let: make(chan struct{})}
	t.Cleanup(spec.RegisterTranscripts(rd))
	ctx, cancel := context.WithCancel(t.Context())
	served := make(chan error, 1)
	go func() { served <- d.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-served })
	t.Cleanup(rd.letGo)

	type answer struct {
		code int
		body string
		err  error
	}
	slow := make(chan answer, 1)
	go func() {
		code, body, err := post(t.Context(), d.Addr(), spec.EngineContextsPath, fmt.Sprintf(
			`{"contract":%d,"project":"acme","at":"%s","homes":["/home/x/.claude"],"agents":[{"agent":"hub","dir":"/acme/hub","session":"s1"}]}`,
			spec.DoorVersion, at.Format(time.RFC3339)))
		slow <- answer{code, body, err}
	}()
	select {
	case <-rd.in:
	case <-time.After(10 * time.Second):
		t.Fatal("the contexts read never reached the reader")
	}

	for _, c := range []struct{ name, path, body, want string }{
		{"the fleet's agents", AgentsPath, fmt.Sprintf(`{"contract":%d,"project":"acme"}`, spec.DoorVersion), `"agent":"hub"`},
		{"are you up", UpPath, "", fmt.Sprintf(`"contract":%d`, spec.DoorVersion)},
	} {
		ask, stop := context.WithTimeout(t.Context(), statusWaits)
		started := time.Now()
		code, body, err := post(ask, d.Addr(), c.path, c.body)
		stop()
		if err != nil || code != http.StatusOK || !strings.Contains(body, c.want) {
			t.Errorf("%s, asked while a contexts read was held: %d %s (%v) after %s, within %s", c.name, code, body, err, time.Since(started).Round(time.Millisecond), statusWaits)
		}
	}
	select {
	case a := <-slow:
		t.Fatalf("the contexts read answered while its reader still held: %d %s (%v)", a.code, a.body, a.err)
	default:
	}

	rd.letGo()
	select {
	case a := <-slow:
		if a.err != nil || a.code != http.StatusOK || !strings.Contains(a.body, `"agent":"hub"`) {
			t.Errorf("the slow read, once its reader answered: %d %s (%v)", a.code, a.body, a.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the slow read did not answer within 10 s of its reader")
	}
}

// oneSlow is a transcript reader that holds slow's transcript until let is
// closed, panics on broken's, and reads every other's.
type oneSlow struct {
	spec.TranscriptReader
	slow, broken string
	let          chan struct{}
}

func (r oneSlow) ContextOf(_ []string, q spec.ContextAsk, _ time.Time) spec.ContextReading {
	switch q.Agent {
	case r.slow:
		<-r.let
	case r.broken:
		panic("a line it did not expect")
	}
	return spec.ContextReading{Agent: q.Agent, Context: new(len(q.Agent))}
}

// One agent's transcript that is not read in time, or whose read panics, is
// unread and says why, and every other agent's context is answered, in the
// order asked, before status stops waiting.
//
// What it costs when this fails: on a full processor one large transcript
// takes the context of every agent of the fleet out of status, or the Engine
// down with it.
func TestOneSlowContextCostsNoOtherAgentItsOwn(t *testing.T) { //nolint:paralleltest // serial: it swaps contextsWithin
	if contextsWithin >= statusWaits {
		t.Fatalf("an ask is read for %s, and status waits %s for it", contextsWithin, statusWaits)
	}
	was := contextsWithin
	contextsWithin = 300 * time.Millisecond
	t.Cleanup(func() { contextsWithin = was })
	agents := []string{"hub", "builder", "builder-2", "e2e", "steward", "planner", "clerk"}
	rd := oneSlow{slow: "builder", broken: "e2e", let: make(chan struct{})}
	t.Cleanup(func() { close(rd.let) })
	m := spec.ContextsAsk{Project: "acme"}
	for _, a := range agents {
		m.Agents = append(m.Agents, spec.ContextAsk{Agent: a})
	}
	for i, got := range contextsOf(t.Context(), rd, m) {
		want := spec.ContextReading{Agent: agents[i], Context: new(len(agents[i]))}
		switch agents[i] {
		case rd.slow:
			want = contextUnread(rd.slow, "its transcript was not read within 300ms")
		case rd.broken:
			want = contextUnread(rd.broken, "the read of its transcript panicked: a line it did not expect")
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", agents[i], got, want)
		}
	}
}

// post sends body to path on the socket at addr, a GET where body is "",
// and is the answer's status and body.
func post(ctx context.Context, addr, path, body string) (int, string, error) {
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dial.Local(ctx, addr)
	}}}
	method := http.MethodPost
	if body == "" {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://engine"+path, strings.NewReader(body))
	if err != nil {
		return 0, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), err
}

// A fleet's ask of its contexts is answered at any size a roster makes:
// each agent names the sessions every other holds, so fifty agents ask with
// more than maxBody, and each is read.
//
// What it costs when this fails: every round's status of a large fleet has
// its contexts unread, its world is never kept, and the Engine's reading of
// it stays as old as the day the fleet grew past forty.
func TestALargeFleetsContextsAreRead(t *testing.T) { //nolint:paralleltest // serial: it wires the build's transcript reader
	h := Handler(&keeper{})
	t.Cleanup(spec.RegisterTranscripts(&askedReader{}))
	const agents = 50
	sessions := make([]string, agents)
	for i := range sessions {
		sessions[i] = fmt.Sprintf("%08d-0000-4000-8000-000000000000", i)
	}
	ask := spec.ContextsAsk{Contract: spec.DoorVersion, Project: "acme", Homes: []string{"/home/x/.claude"}}
	for i, s := range sessions {
		others := append(append([]string{}, sessions[:i]...), sessions[i+1:]...)
		ask.Agents = append(ask.Agents, spec.ContextAsk{Agent: fmt.Sprintf("builder-%d", i), Dir: "/acme/builder", Session: s, Others: others})
	}
	b, err := json.Marshal(ask)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) <= maxBody {
		t.Fatalf("the ask is %d bytes, not past maxBody's %d: the test proves nothing", len(b), maxBody)
	}
	code, body := call(t, h, http.MethodPost, spec.EngineContextsPath, string(b))
	if code != http.StatusOK {
		t.Fatalf("an ask of %d bytes: %d %s", len(b), code, body)
	}
	var got spec.EngineContextRows
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Contexts) != agents {
		t.Errorf("%d contexts read, want %d", len(got.Contexts), agents)
	}
}
