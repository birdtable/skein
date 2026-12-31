package door

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/kernel/spec/fake"
)

// keeper is a Keeper of the test's own: it owns what it is told, refuses
// with fail when set, and counts the calls that reach it. Its fleet acme's
// rows are rows; any other fleet is not owned. The fleet tidy has a ledger
// to write and none to read yet.
type keeper struct {
	owned   []spec.EngineFleet
	fail    error
	calls   int
	rows    fleetRows
	reached []spec.Fleet // each fleet given a worker, in order
	// opened is each fleet opened by name to write, made where it had no
	// database.
	opened []string
	// taken is each fleet whose unsent events were taken in, in order.
	taken []string
}

func (*keeper) ShownOf(ctx context.Context, r Rows, project string) ([]spec.AgentShown, error) {
	return r.AgentsShown(ctx, project)
}

// TakeIn notes fleet as taken in.
func (k *keeper) TakeIn(_ context.Context, fleet string) { k.taken = append(k.taken, fleet) }

// Reach gives the fleet a worker, as Fleets does: refused with fail when set,
// and where the fleet is owned with another file.
func (k *keeper) Reach(name, file string, env map[string]string) error {
	k.calls++
	if k.fail != nil {
		return k.fail
	}
	for _, o := range k.owned {
		if o.Name == name && o.File != file {
			return fmt.Errorf("%s is %w, %s", name, ErrHeld, o.File)
		}
	}
	k.reached = append(k.reached, spec.Fleet{Name: name, File: file, Env: env})
	return nil
}

func (k *keeper) Own(f spec.Fleet) ([]spec.EngineFleet, error) {
	name, file := f.Name, f.File
	k.calls++
	if k.fail != nil {
		return nil, k.fail
	}
	k.owned = append(k.owned, spec.EngineFleet{Name: name, File: file, Since: time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)})
	return k.owned, nil
}

func (k *keeper) LetGo(name string) ([]spec.EngineFleet, error) {
	k.calls++
	if k.fail != nil {
		return nil, k.fail
	}
	k.owned = nil
	return nil, nil
}

func (k *keeper) Owned() []spec.EngineFleet { k.calls++; return k.owned }

func (k *keeper) Sends() (spec.SendLog, error) { return &k.rows, nil }

func (k *keeper) Rows(_ context.Context, fleet string) (Rows, error) {
	k.calls++
	switch {
	case k.fail != nil:
		return nil, k.fail
	case fleet != "acme":
		return nil, fmt.Errorf("%q is %w", fleet, ErrNotOwned)
	}
	return &k.rows, nil
}

func (k *keeper) Ledger(ctx context.Context, fleet string, write bool) (Rows, error) {
	if fleet == "tidy" && k.fail == nil {
		k.calls++
		if !write {
			return nil, nil
		}
		k.opened = append(k.opened, fleet)
		return &k.rows, nil
	}
	return k.Rows(ctx, fleet)
}

// fleetRows are a fleet's rows of the test's own: each row put, by agent,
// and each sign of life of an agent with one, in order.
type fleetRows struct {
	contract.Kept
	fake.Queue   // the fleet's queue and timers
	spec.Notices // the notices' calls are engineclient's test, end to end
	put          map[string]spec.AgentState
	seen         []string
	orch         []spec.Orchestrator // each Orchestrator recorded, in order
	held         []spec.HostQueued   // the starts held, in the order written
	said         []string            // each queue row held or done, in order
	fake.Given                       // what the fleet was last given
	// emptyKinds makes LastGiven give a kind with no rows as an empty
	// list, not nil, as another store might.
	emptyKinds bool
	// ledger is the chain's lines, each "<machine> <seq>"; after them,
	// fault is LedgerLines' error, once it has sent faultAfter of them.
	ledger     []string
	fault      error
	faultAfter int
	recorded   []string // each line recorded, "<project> <line>"
}

func (r *fleetRows) RecordLine(_ context.Context, project string, line []byte) error {
	r.recorded = append(r.recorded, project+" "+string(line))
	return nil
}

func (r *fleetRows) AnchorState(context.Context, string) (spec.AnchorState, error) {
	return spec.AnchorState{}, nil
}
func (r *fleetRows) PutAnchor(context.Context, spec.AnchorRow) error           { return nil }
func (r *fleetRows) Anchors(context.Context, string) ([]spec.AnchorRow, error) { return nil, nil }

func (r *fleetRows) LedgerAfter(_ context.Context, machine string, _ uint64, w io.Writer) error {
	sent := 0
	for _, l := range r.ledger {
		if r.fault != nil && sent == r.faultAfter {
			return r.fault
		}
		if machine != "" && !strings.HasPrefix(l, machine+" ") {
			continue
		}
		if _, err := io.WriteString(w, l+"\n"); err != nil {
			return err
		}
		sent++
	}
	return r.fault
}

func (r *fleetRows) LastGiven(ctx context.Context, project string) (spec.Given, error) {
	g, err := r.Given.LastGiven(ctx, project)
	if r.emptyKinds {
		g.Config = nonNil(g.Config)
		g.Leases = nonNil(g.Leases)
		g.Limits = nonNil(g.Limits)
		g.Approvals = nonNil(g.Approvals)
		g.Scopes = nonNil(g.Scopes)
	}
	return g, err
}

// nonNil is rows, an empty list where it is nil.
func nonNil[R any](rows []R) []R {
	if rows == nil {
		return []R{}
	}
	return rows
}

func (r *fleetRows) PutAgentState(_ context.Context, a spec.AgentState) error {
	if r.put == nil {
		r.put = map[string]spec.AgentState{}
	}
	r.put[a.Agent] = a
	return nil
}

// PutAgentRound keeps a round's rows, a sign of life moving a held row's Seen.
func (r *fleetRows) PutAgentRound(ctx context.Context, a spec.AgentRound) error {
	for _, row := range a.Rows {
		if err := r.PutAgentState(ctx, row); err != nil {
			return err
		}
	}
	for _, row := range a.Seen {
		err := r.SeeAgent(ctx, a.Project, a.Machine, row.Agent, row.Seen)
		if errors.Is(err, spec.ErrNoAgentState) {
			err = r.PutAgentState(ctx, row)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *fleetRows) PutEvent(context.Context, spec.SpoolEvent, []byte) error { return nil }

func (r *fleetRows) SeeAgent(_ context.Context, project, machine, agent string, at time.Time) error {
	if a, ok := r.put[agent]; !ok || a.Machine != machine {
		return fmt.Errorf("see %s on %s: %w", agent, machine, spec.ErrNoAgentState)
	}
	r.seen = append(r.seen, project+" "+machine+" "+agent+" "+at.UTC().Format(time.RFC3339))
	return nil
}

func (r *fleetRows) AgentStates(_ context.Context, project string) ([]spec.AgentState, error) {
	out := []spec.AgentState{}
	for _, a := range r.put {
		if a.Project == project {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b spec.AgentState) int { return strings.Compare(a.Agent, b.Agent) })
	return out, nil
}

func (r *fleetRows) EventsOfKind(_ context.Context, _, _ string, _, _ time.Time) ([]spec.SpoolEvent, error) {
	return nil, nil
}

func (r *fleetRows) EventPage(_ context.Context, _, _ string, _, _ time.Time, _ *spec.EventCursor) ([]spec.SpoolEvent, bool, error) {
	return nil, false, nil
}

// call is h's answer to method on path with body: its status and its body.
func call(t *testing.T, h http.Handler, method, path, body string) (int, string) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, "http://engine"+path, strings.NewReader(body)))
	return w.Code, w.Body.String()
}

// The socket's four calls: "are you up" and the read of what it owns
// answer the door number; own and let-go reach the keeper and answer
// every fleet owned after them, an empty list where none is; each carries
// the door number.
//
// What it costs when this fails: a caller can't tell which fleets the
// engine owns, or reads a version it does not speak.
func TestTheCallsAnswerWithTheDoorNumber(t *testing.T) {
	t.Parallel()
	k := &keeper{}
	h := Handler(k)
	c := spec.DoorVersion
	for _, tc := range []struct{ method, path, body, want string }{
		{http.MethodGet, UpPath, "", fmt.Sprintf(`{"contract":%d}`, c)},
		{http.MethodGet, FleetsPath, "", fmt.Sprintf(`{"contract":%d,"fleets":[]}`, c)},
		{http.MethodPost, OwnPath, fmt.Sprintf(`{"contract":%d,"name":"acme","file":"/w/acme/skein.toml"}`, c),
			fmt.Sprintf(`{"contract":%d,"fleets":[{"name":"acme","file":"/w/acme/skein.toml","since":"2026-12-07T01:00:00Z"}]}`, c)},
		{http.MethodGet, FleetsPath, "", fmt.Sprintf(`{"contract":%d,"fleets":[{"name":"acme","file":"/w/acme/skein.toml","since":"2026-12-07T01:00:00Z"}]}`, c)},
		{http.MethodPost, LetGoPath, fmt.Sprintf(`{"contract":%d,"name":"acme"}`, c), fmt.Sprintf(`{"contract":%d,"fleets":[]}`, c)},
	} {
		code, body := call(t, h, tc.method, tc.path, tc.body)
		if code != http.StatusOK || strings.TrimSpace(body) != tc.want {
			t.Errorf("%s %s: %d %s, want %s", tc.method, tc.path, code, body, tc.want)
		}
	}
	if k.calls != 4 {
		t.Errorf("the keeper was reached %d times, want 4", k.calls)
	}
}

// A request of another contract, a body that is not the call's message,
// one with a field the message has not, and two messages in one body are
// refused before the keeper is reached, each a refusal that says why with
// the contract version; a call the socket has not is refused too.
//
// What it costs when this fails: an engine acts on a request it reads
// another way than its caller wrote it.
func TestARequestTheEngineCannotReadIsRefusedBeforeTheKeeper(t *testing.T) {
	t.Parallel()
	k := &keeper{}
	h := Handler(k)
	c := spec.DoorVersion
	for name, tc := range map[string]struct {
		method, path, body string
		status             int
		says               string
	}{
		"another contract": {http.MethodPost, OwnPath, fmt.Sprintf(`{"contract":%d,"name":"acme","file":"/w/s.toml"}`, c+1), http.StatusConflict,
			reasons.DoorMismatch(strconv.Itoa(c), strconv.Itoa(c+1))},
		"no contract":  {http.MethodPost, LetGoPath, `{"name":"acme"}`, http.StatusConflict, reasons.DoorMismatch(strconv.Itoa(c), "0")},
		"not JSON":     {http.MethodPost, OwnPath, `own acme`, http.StatusBadRequest, "not the message /own takes"},
		"a field more": {http.MethodPost, LetGoPath, fmt.Sprintf(`{"contract":%d,"name":"acme","file":"/w/s.toml"}`, c), http.StatusBadRequest, `unknown field "file"`},
		"two messages": {http.MethodPost, LetGoPath, fmt.Sprintf(`{"contract":%d,"name":"a"}{"contract":%d,"name":"b"}`, c, c), http.StatusBadRequest, "more than one message"},
		"too big":      {http.MethodPost, OwnPath, fmt.Sprintf(`{"contract":%d,"name":"%s"}`, c, strings.Repeat("a", maxBody)), http.StatusBadRequest, "not the message"},
		"a GET of own": {http.MethodGet, OwnPath, "", http.StatusMethodNotAllowed, ""},
		"no such call": {http.MethodGet, "/stop", "", http.StatusNotFound, ""},
		"a POST of up": {http.MethodPost, UpPath, "", http.StatusMethodNotAllowed, ""},
	} {
		code, body := call(t, h, tc.method, tc.path, tc.body)
		if code != tc.status {
			t.Errorf("%s: %d %s, want %d", name, code, body, tc.status)
			continue
		}
		if tc.says == "" {
			continue
		}
		var r spec.EngineRefusal
		if err := json.Unmarshal([]byte(body), &r); err != nil || r.Contract != c || !strings.Contains(r.Error, tc.says) {
			t.Errorf("%s: %s (%v), want contract %d and %q", name, body, err, c, tc.says)
		}
	}
	if k.calls != 0 {
		t.Errorf("the keeper was reached %d times", k.calls)
	}
}

// The keeper's refusals answer with their status: a fleet it can't own
// 400, a name owned with another file 409, a let-go of a fleet not owned
// 404, and any other failure 500, each in words.
//
// What it costs when this fails: a caller can't tell a mistake of its own
// from a fleet already owned, and retries what will never pass.
func TestTheKeepersRefusalsAnswerWithTheirStatus(t *testing.T) {
	t.Parallel()
	c := spec.DoorVersion
	own := fmt.Sprintf(`{"contract":%d,"name":"acme","file":"/w/s.toml"}`, c)
	letGo := fmt.Sprintf(`{"contract":%d,"name":"acme"}`, c)
	for _, tc := range []struct {
		fail   error
		path   string
		body   string
		status int
	}{
		{fmt.Errorf("%w: a name", ErrInvalid), OwnPath, own, http.StatusBadRequest},
		{fmt.Errorf("acme is %w, /w/t.toml", ErrHeld), OwnPath, own, http.StatusConflict},
		{fmt.Errorf("acme is %w", ErrNotOwned), LetGoPath, letGo, http.StatusNotFound},
		{errors.New("the disk is gone"), LetGoPath, letGo, http.StatusInternalServerError},
	} {
		code, body := call(t, Handler(&keeper{fail: tc.fail}), http.MethodPost, tc.path, tc.body)
		var r spec.EngineRefusal
		if code != tc.status || json.Unmarshal([]byte(body), &r) != nil || r.Error != tc.fail.Error() {
			t.Errorf("%v: %d %s, want %d", tc.fail, code, body, tc.status)
		}
	}
}

func (r *fleetRows) LastHooks(context.Context, spec.LastHooksAsk) ([]spec.LastHook, error) {
	return nil, nil
}

func (r *fleetRows) Usage(context.Context, spec.UsageAsk) (spec.FleetUsage, error) {
	return spec.FleetUsage{}, nil
}

func (r *fleetRows) Report(context.Context, spec.ReportAsk) ([]spec.ReportAgent, error) {
	return nil, nil
}

func (k *keeper) MachineEvents() (spec.MachineEvents, error) { return &k.rows, nil }

func (k *keeper) MachineEventSums() (spec.MachineEventSums, error) { return &k.rows, nil }

func (*fleetRows) MachineEventSums(context.Context, string, time.Time, time.Time) ([]spec.EventSum, error) {
	return nil, nil
}

func (f *fleetRows) PutMachineEvents(_ context.Context, events []spec.SpoolEvent) error {
	for _, e := range events {
		if e.Project != "" {
			return spec.ErrRefusedRow
		}
	}
	return nil
}

// refusing is a keeper whose list names a fleet it can't own.
type refusing struct{ *keeper }

func (refusing) Refused() map[string]string { return map[string]string{"acme": "the disk is away"} }

// The read of the fleets names each one on the list that is not owned, and
// why.
//
// What it costs when this fails: status says a fleet lost at a restart was
// never handed over (B-727).
func TestTheFleetsAnswerSaysWhyOneIsNotOwned(t *testing.T) {
	t.Parallel()
	w := httptest.NewRecorder()
	Handler(refusing{&keeper{}}).ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, FleetsPath, nil))
	var got spec.EngineFleets
	if err := json.NewDecoder(w.Body).Decode(&got); err != nil || got.Refused["acme"] != "the disk is away" {
		t.Errorf("the answer %+v, %v; want acme's refusal", got, err)
	}
}
