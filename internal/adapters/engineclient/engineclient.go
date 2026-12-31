// Package engineclient is a client of skein-engine's socket, the door's: it
// asks "are you up", asks the engine to own a fleet and to let one go,
// sends a fleet's rows, its Orchestrator, an agent's state and its sign of
// life, sends its events (events.go), counts its agents' sends and keeps
// their CI waits (kept.go), each one request of kernel/spec's messages,
// carrying the contract version, and waits for the socket after a start.
// It dials through a LocalDialer. The socket is where the engine recorded
// it in skein's state folder, never a place the client works out: the
// engine chose its folder from its own environment. No record, or a socket
// nothing listens on, is spec.ErrEngineDown; an answer of another
// contract, or a refusal, is said in the engine's words; a let-go of a
// fleet not owned is spec.ErrEngineNotOwned, a sign of life of an agent
// with no row spec.ErrNoAgentState, and a row the record refuses
// spec.ErrRefusedRow.
package engineclient

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/go-files/trust"

	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// Timeout is the longest a call the engine answers from memory may take,
// so one that takes longer has no engine behind it to wait for. A write
// that waits for a fleet's writer to commit it takes OwnTimeout, and an
// event's payload payloadWait past this.
const Timeout = 3 * time.Second

// OwnTimeout is the longest an own, a let-go or a row's write may take
// (spec.EngineWriteWait): the engine opens or closes the fleet's database
// and commits a row of the machine's before it answers, so a loaded machine
// takes longer than a call from memory. An engine that is down is refused
// at once, not waited for.
const OwnTimeout = spec.EngineWriteWait

// maxAnswer is the most bytes an answer may hold: the configs of a fleet's
// agents, which the door takes up to 8 MiB of in one put.
const maxAnswer = 16 << 20

// maxRecord is the most bytes the socket's record may hold: one path.
const maxRecord = 4 << 10

// A Client asks the socket that where names at each call, reached through
// its dial.
type Client struct {
	where   func() (string, error)
	dial    LocalDialer
	timeout time.Duration // Timeout where 0
	speaks  int           // the door number it speaks, spec.DoorVersion where 0
}

var (
	_ spec.EngineDoor  = Client{}
	_ spec.EngineRows  = Client{}
	_ spec.EngineReads = Client{}
)

// At is the client of the engine whose state folder is state.
func At(state string) spec.EngineDoor { return AtSocket(state) }

// AtDoor is At speaking door number door, the running Engine's own where it
// is of another release, for a person's stop of it: Up, Fleets, Apply and
// Applied say one thing at every number since the first Engine took a stop.
// No other call is asked through it.
func AtDoor(state string, door int) spec.EngineDoor {
	c := AtSocket(state)
	c.speaks = door
	return c
}

// AtSocket is the Client of the engine whose state folder is state, for
// the calls of both its ports: each call reads the socket's path from the
// engine's record there (spec.EngineSocketRecord in its
// spec.EngineSocketFolder), so an engine started again, in another
// folder, is found.
func AtSocket(state string) Client {
	record := filepath.Join(state, spec.EngineSocketFolder, spec.EngineSocketRecord)
	return Client{where: func() (string, error) { return recorded(record) }, dial: Dial{}}
}

// New is the client of the socket at addr, reached through d.
func New(addr string, d LocalDialer) Client {
	return Client{where: func() (string, error) { return addr, nil }, dial: d}
}

// client is an HTTP client of the socket where names now, and its address;
// limit bounds a request where it is not 0, as the context does where it
// is. A client of the machine's own dial shares one connection a socket
// with every other call of the process, so a round's calls open one socket,
// not one each; any other dialer's calls each open their own.
func (c Client) client(limit time.Duration) (*http.Client, string, error) {
	addr, err := c.where()
	if err != nil {
		return nil, "", err
	}
	return &http.Client{Transport: asking{next: transportTo(addr, c.dial), who: self()}, Timeout: limit}, addr, nil
}

// kept holds the transport of each socket the machine's own dial reached,
// by its address, for the life of the process.
var kept sync.Map //nolint:gochecknoglobals // one connection a socket for the whole process is the point

// transportTo is the transport that reaches addr through d: the process's
// one for addr where d is the machine's own Dial, which keeps its
// connection idle for keptIdle, and a transport of its own call, closing
// its connection, where it is any other.
func transportTo(addr string, d LocalDialer) *http.Transport {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) { return d.Local(ctx, addr) }
	if _, own := d.(Dial); !own {
		return &http.Transport{DialContext: dial, DisableKeepAlives: true}
	}
	fresh := &http.Transport{DialContext: dial, MaxIdleConnsPerHost: 4, IdleConnTimeout: keptIdle}
	if t, _ := kept.LoadOrStore(addr, fresh); t == any(fresh) {
		return fresh
	} else if tr, ok := t.(*http.Transport); ok {
		return tr
	}
	return fresh
}

// keptIdle is how long a kept connection waits for the process's next call.
const keptIdle = 30 * time.Second

// recorded is the socket's path in the engine's record: a file this
// account owns, which no other account may write or read, holding one
// absolute path. No record is spec.ErrEngineDown: no engine has listened.
func recorded(record string) (string, error) {
	me, err := trust.Account()
	if err != nil {
		return "", fmt.Errorf("skein-engine's socket record %s: the account this runs as can't be read: %w", record, err)
	}
	b, err := trust.ReadOwned(record, me, true, maxRecord)
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%w: no socket is recorded at %s", spec.ErrEngineNeverRan, record)
	}
	if err != nil {
		return "", fmt.Errorf("skein-engine's socket record %s: %w", record, err)
	}
	addr := strings.TrimSpace(string(b))
	if !filepath.IsAbs(addr) {
		return "", fmt.Errorf("skein-engine's socket record %s holds %q, which is no socket's path", record, addr)
	}
	return addr, nil
}

// Await waits, until by, for the engine to record its socket and for the
// socket to take a call, then asks Up. The record is read again at each
// try, so an engine started in another folder than the one recorded, as a
// login unit is from an environment (TMPDIR) the command's shell need not
// share, is found once it records its own socket, where the record a
// stopped engine left behind names a socket nothing listens on.
func (c Client) Await(ctx context.Context, by time.Time) error {
	for {
		addr, err := c.where()
		if err == nil {
			conn, derr := c.dial.Until(ctx, addr, earliest(by, time.Now().Add(poll)))
			if derr == nil {
				_ = conn.Close() //nolint:errcheck // a probe's connection: nothing was sent on it
				return c.Up(ctx)
			}
			if err = dialErr(addr, derr); !errors.Is(derr, ErrNotRunning) {
				return err
			}
		}
		if !errors.Is(err, spec.ErrEngineDown) || !time.Now().Before(by) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(poll):
		}
	}
}

// earliest is the earlier of a and b.
func earliest(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// Up asks the engine "are you up": nil when it answers with the contract
// this binary speaks.
func (c Client) Up(ctx context.Context) error {
	var up spec.EngineUp
	if err := c.call(ctx, http.MethodGet, spec.EngineUpPath, nil, &up); err != nil {
		return err
	}
	return c.contract(up.Contract)
}

// Fleets is every fleet the engine owns.
func (c Client) Fleets(ctx context.Context) (spec.EngineFleets, error) {
	var out spec.EngineFleets
	if err := c.call(ctx, http.MethodGet, spec.EngineFleetsPath, nil, &out); err != nil {
		return spec.EngineFleets{}, err
	}
	return out, c.contract(out.Contract)
}

// OwnRun is the Engine's own run: since when it runs, who started it and
// its last downtime.
func (c Client) OwnRun(ctx context.Context) (spec.EngineOwnRun, error) { //nolint:dupl // one Read per route, each its own answer's type
	var out spec.EngineOwnRun
	if err := c.call(ctx, http.MethodGet, spec.EngineOwnRunPath, nil, &out); err != nil {
		return spec.EngineOwnRun{}, err
	}
	return out, contract(out.Contract)
}

var _ spec.OwnRunRead = Client{}

// Own asks the engine to own the fleet f: its name, its roster file, an
// absolute path, and its worker's environment.
func (c Client) Own(ctx context.Context, f spec.Fleet) (spec.EngineFleets, error) {
	c.timeout = OwnTimeout
	return c.fleets(ctx, spec.EngineOwnPath, spec.EngineOwn{Contract: spec.DoorVersion, Name: f.Name, File: f.File, Env: f.Env})
}

// LetGo asks the engine to let the fleet name go.
func (c Client) LetGo(ctx context.Context, name string) (spec.EngineFleets, error) {
	c.timeout = OwnTimeout
	return c.fleets(ctx, spec.EngineLetGoPath, spec.EngineLetGo{Contract: spec.DoorVersion, Name: name})
}

// PutOrchestrator sends o, the one place that orchestrates the fleet
// o.Project, and returns once the engine has committed it:
// spec.ErrRefusedRow where the record refuses the row.
func (c Client) PutOrchestrator(ctx context.Context, o spec.Orchestrator) error {
	return c.write(ctx, spec.EngineOrchestratorPath, spec.EngineOrchestrator{Contract: spec.DoorVersion, Project: o.Project,
		Place: o.Place, Machine: o.Machine, Since: o.Since, HandedFrom: o.HandedFrom, Protocol: o.Protocol})
}

// PutAgentState sends a's agent_state row whole to the fleet a.Project,
// and returns once the engine has committed it.
func (c Client) PutAgentState(ctx context.Context, a spec.AgentState) error {
	return c.write(ctx, spec.EngineAgentStatePath, agentState(a))
}

// agentState is a as the socket carries it.
func agentState(a spec.AgentState) spec.EngineAgentState {
	return spec.EngineAgentState{Contract: spec.DoorVersion, Project: a.Project, Agent: a.Agent, Machine: a.Machine, State: a.State,
		Session: a.Session, Launcher: a.Launcher, Since: a.Since, Seen: a.Seen, Wake: a.Wake}
}

// PutAgentRound sends r, a round's agent_state rows, in one call.
func (c Client) PutAgentRound(ctx context.Context, r spec.AgentRound) error {
	of := func(in []spec.AgentState) (out []spec.EngineAgentState) {
		for _, a := range in {
			out = append(out, agentState(a))
		}
		return out
	}
	return c.write(ctx, spec.EngineAgentRoundPath, spec.EngineAgentRound{Contract: spec.DoorVersion, Project: r.Project,
		Machine: r.Machine, Rows: of(r.Rows), Seen: of(r.Seen)})
}

// SeeAgent sends agent's sign of life at at, on machine, to the fleet
// project: spec.ErrNoAgentState when the engine holds no row for it there.
func (c Client) SeeAgent(ctx context.Context, project, machine, agent string, at time.Time) error {
	return c.write(ctx, spec.EngineSeenPath, spec.EngineSeen{Contract: spec.DoorVersion, Project: project, Machine: machine, Agent: agent, At: at})
}

// AgentStates are the fleet project's agent_state rows, by agent, as the
// engine has committed them: spec.ErrEngineNotOwned when it does not own
// the fleet.
func (c Client) AgentStates(ctx context.Context, project string) ([]spec.AgentState, error) {
	body, err := json.Marshal(spec.EngineAgentsAsk{Contract: spec.DoorVersion, Project: project})
	if err != nil {
		return nil, err
	}
	var got spec.EngineAgents
	if err := c.call(ctx, http.MethodPost, spec.EngineAgentsPath, body, &got); err != nil {
		return nil, err
	}
	if err := contract(got.Contract); err != nil {
		return nil, err
	}
	out := make([]spec.AgentState, 0, len(got.Rows))
	for _, r := range got.Rows {
		out = append(out, r.Row())
	}
	return out, nil
}

// EventsOfKind are the fleet project's event rows of kind from from to to,
// oldest first, every page of them: spec.ErrEngineNotOwned when it does not
// own the fleet.
func (c Client) EventsOfKind(ctx context.Context, project, kind string, from, to time.Time) ([]spec.SpoolEvent, error) {
	var out []spec.SpoolEvent
	err := c.EventsEach(ctx, project, kind, from, to, func(page []spec.SpoolEvent) error {
		out = append(out, page...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// EventsEach is EventsOfKind a page at a time: each is handed every page in
// order, and the page is not kept by the client, so a reader that puts each
// row where it keeps it holds one copy of the window and not three.
func (c Client) EventsEach(ctx context.Context, project, kind string, from, to time.Time, each func(page []spec.SpoolEvent) error) error {
	ask := spec.EngineEventsAsk{Contract: spec.DoorVersion, Project: project, Kind: kind, From: from, To: to}
	for {
		body, err := json.Marshal(ask)
		if err != nil {
			return err
		}
		var got spec.EngineEventRows
		if err := c.call(ctx, http.MethodPost, spec.EngineEventsOfKindPath, body, &got); err != nil {
			return err
		}
		if err := contract(got.Contract); err != nil {
			return err
		}
		if err := each(got.Events); err != nil {
			return err
		}
		if !got.More {
			return nil
		}
		if len(got.Events) == 0 {
			return fmt.Errorf("skein-engine says more of %s's events follow an empty page", project)
		}
		last := got.Events[len(got.Events)-1]
		ask.After = &spec.EventCursor{At: last.TS, ID: last.ID}
	}
}

var _ spec.EngineEventPages = Client{}

// EventsAfter are the fleet project's event rows of kind from from to to
// after after, every page of them, and how many rows from from to after the
// fleet holds; counted is false where the Engine answered no count.
func (c Client) EventsAfter(ctx context.Context, project, kind string, from, to time.Time, after spec.EventCursor) (rows []spec.SpoolEvent, held int, counted bool, err error) {
	ask := spec.EngineEventsAsk{Contract: spec.DoorVersion, Project: project, Kind: kind, From: from, To: to, After: &after, Held: true}
	for {
		body, err := json.Marshal(ask)
		if err != nil {
			return nil, 0, false, err
		}
		var got spec.EngineEventRows
		if err := c.call(ctx, http.MethodPost, spec.EngineEventsOfKindPath, body, &got); err != nil {
			return nil, 0, false, err
		}
		if err := contract(got.Contract); err != nil {
			return nil, 0, false, err
		}
		if ask.Held {
			held, counted = 0, got.Held != nil
			if counted {
				held = *got.Held
			}
			ask.Held = false
		}
		rows = append(rows, got.Events...)
		if !got.More {
			return rows, held, counted, nil
		}
		if len(got.Events) == 0 {
			return nil, 0, false, fmt.Errorf("skein-engine says more of %s's events follow an empty page", project)
		}
		last := got.Events[len(got.Events)-1]
		ask.After = &spec.EventCursor{At: last.TS, ID: last.ID}
	}
}

var _ spec.EngineEventIncrements = Client{}

// MachineEventSums are the sums of the machine's events, those no fleet
// holds, of kind as spec.KindAsked reads it, from from to to, latest first.
func (c Client) MachineEventSums(ctx context.Context, kind string, from, to time.Time) ([]spec.EventSum, error) {
	body, err := json.Marshal(spec.EngineMachineEventSumsAsk{Contract: spec.DoorVersion, Kind: kind, From: from, To: to})
	if err != nil {
		return nil, err
	}
	var got spec.EngineEventSums
	if err := c.call(ctx, http.MethodPost, spec.EngineMachineEventSumsPath, body, &got); err != nil {
		return nil, err
	}
	if err := contract(got.Contract); err != nil {
		return nil, err
	}
	return got.Sums, nil
}

var _ spec.MachineEventSums = Client{}

// write posts m to path, as an act of ctx's step, and reads the engine's
// word that it committed: a step that was left writes no row.
func (c Client) write(ctx context.Context, path string, m any) error {
	return step.Act(ctx, func(ctx context.Context) error { return c.commit(ctx, path, m) })
}

// commit is write for a row a step owes also once it was left: a place it
// claimed, let go.
func (c Client) commit(ctx context.Context, path string, m any) error {
	c.timeout = max(c.timeout, OwnTimeout) // the first write to a fleet makes its database
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	var done spec.EngineDone
	if err := c.call(ctx, http.MethodPost, path, body, &done); err != nil {
		return err
	}
	return contract(done.Contract)
}

// act posts body to path as an act of ctx's step and decodes the answer into
// out, for a write that answers more than that it committed.
func (c Client) act(ctx context.Context, path string, body []byte, out any) error {
	return step.Act(ctx, func(ctx context.Context) error { return c.call(ctx, http.MethodPost, path, body, out) })
}

// fleets posts m to path, as an act of ctx's step, and reads the fleets the engine owns after it.
func (c Client) fleets(ctx context.Context, path string, m any) (spec.EngineFleets, error) {
	body, err := json.Marshal(m)
	if err != nil {
		return spec.EngineFleets{}, err
	}
	var out spec.EngineFleets
	if err := c.act(ctx, path, body, &out); err != nil {
		return spec.EngineFleets{}, err
	}
	return out, contract(out.Contract)
}

// call sends one request and decodes a 200's answer into out; any other
// status is the engine's refusal.
func (c Client) call(ctx context.Context, method, path string, body []byte, out any) error {
	_, err := c.exchange(ctx, method, path, body, 0, map[int]any{http.StatusOK: out})
	return err
}

// exchange sends one request, held open up to wait past the client's
// limit, and decodes the answer into outs' value for its status, which it
// returns; a status outs does not name is the engine's refusal. A status
// whose value is nil carries no message.
func (c Client) exchange(ctx context.Context, method, path string, body []byte, wait time.Duration, outs map[int]any) (int, error) {
	defer runcost.Trace("engine " + method + " " + path)()
	limit := c.timeout
	if limit == 0 {
		limit = Timeout
	}
	ctx, cancel := context.WithTimeout(ctx, limit+wait)
	defer cancel()
	ctx = context.WithValue(ctx, callBound{}, limit+wait)
	client, addr, err := c.client(0)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://engine"+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	given := time.Now()
	resp, err := client.Do(req)
	if errors.Is(err, context.DeadlineExceeded) {
		dl, _ := ctx.Deadline()
		return 0, fmt.Errorf("skein-engine's socket %s gave no answer to %s within %s: %w", addr, path, dl.Sub(given).Round(100*time.Millisecond), err)
	}
	if err != nil {
		return 0, dialErr(addr, err)
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // the answer is read; a close that fails loses nothing
	dec := json.NewDecoder(io.LimitReader(resp.Body, maxAnswer))
	out, ok := outs[resp.StatusCode]
	switch {
	case !ok:
		return resp.StatusCode, refusal(resp, method, path)
	case out == nil:
		return resp.StatusCode, nil
	}
	if err := dec.Decode(out); err != nil {
		return resp.StatusCode, fmt.Errorf("skein-engine's answer to %s is not its message: %w", path, err)
	}
	return resp.StatusCode, nil
}

// refusal is the engine's refusal of path, in its words, as the error the
// caller tells apart where it names one.
func refusal(resp *http.Response, method, path string) error {
	var r spec.EngineRefusal
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(&r); err != nil || r.Error == "" {
		r.Error = fmt.Sprintf("it answered %s %s with %s", method, path, resp.Status)
		if path != spec.EngineApplyPath {
			return fmt.Errorf("skein-engine answered %s %s with %s", method, path, resp.Status)
		}
	}
	switch {
	case resp.StatusCode == http.StatusServiceUnavailable && strings.HasPrefix(r.Error, spec.ErrEngineDown.Error()):
		return fmt.Errorf("%w%s", spec.ErrEngineDown, strings.TrimPrefix(r.Error, spec.ErrEngineDown.Error()))
	case namesAFleet(path) && resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("%w: %s", spec.ErrEngineNotOwned, r.Error)
	case path == spec.EngineSeenPath && resp.StatusCode == http.StatusNotFound && strings.Contains(r.Error, spec.ErrNoAgentState.Error()):
		return fmt.Errorf("%w: %s", spec.ErrNoAgentState, r.Error)
	case path == spec.HookAskPath && strings.Contains(r.Error, spec.ErrFleetNotSetUp.Error()):
		return fmt.Errorf("%w: %s", spec.ErrFleetNotSetUp, r.Error)
	case path == spec.HookAskPath && strings.HasPrefix(r.Error, spec.ErrEngineSlow.Error()):
		return fmt.Errorf("%w%s", spec.ErrEngineSlow, strings.TrimPrefix(r.Error, spec.ErrEngineSlow.Error()))
	case (path == spec.EngineFactsHeldPath || path == spec.EngineFactsPutPath) && strings.Contains(r.Error, spec.ErrNoFacts.Error()):
		return fmt.Errorf("%w: %s", spec.ErrNoFacts, r.Error)
	case path == spec.EngineNoticeAddPath && resp.StatusCode == http.StatusConflict && strings.Contains(r.Error, spec.ErrNoticeExists.Error()):
		return fmt.Errorf("%w: %s", spec.ErrNoticeExists, r.Error)
	case resp.StatusCode == http.StatusBadRequest && strings.Contains(r.Error, spec.ErrRefusedRow.Error()):
		return fmt.Errorf("%w: %s", spec.ErrRefusedRow, r.Error)
	case path == spec.EngineApplyPath && resp.StatusCode < http.StatusInternalServerError:
		// refused, so not taken: no worker, a fleet not owned, another
		// door, a Command it could not read
		if mismatched(resp, r) {
			return fmt.Errorf("%w: %w", spec.ErrEngineNoWorker, doorMismatch(r.Error))
		}
		// the engine's own words open with the error's: said once
		return fmt.Errorf("%w: %s", spec.ErrEngineNoWorker, strings.TrimPrefix(r.Error, spec.ErrEngineNoWorker.Error()+": "))
	case mismatched(resp, r):
		return doorMismatch(r.Error)
	}
	return fmt.Errorf("skein-engine refused %s: %s", path, r.Error)
}

// namesAFleet is whether a 404 at path can only mean the engine does not
// own the fleet the request names.
func namesAFleet(path string) bool {
	switch path {
	case spec.EngineLetGoPath, spec.EngineEventPath, spec.EngineAgentsPath, spec.EngineEventsOfKindPath, spec.EngineLastHooksPath, spec.EngineUsagePath, spec.EngineReportPath, spec.EngineWaitPath, spec.EngineWaitDonePath, spec.EngineWaitsPath,
		spec.EngineAppLookPath, spec.EngineAppLookedPath, spec.EngineShowAgentsPath, spec.EngineAgentsShownPath, spec.EngineDropShownPath,
		spec.EngineHoldStartPath, spec.EngineHeldStartsPath, spec.EngineDropStartPath, spec.EngineHoldQueuedPath, spec.EngineDoneQueuedPath, spec.EngineLedgerPath,
		spec.EngineFactsHeldPath, spec.EngineFactsPutPath:
		return true
	}
	return false
}

// dialErr is err from the socket at addr: spec.ErrEngineDown where
// nothing listens on it, and otherwise err itself, a permission refused or
// the context's end among them, naming the socket. A socket not shown to be
// the engine's is spec.ErrEngineDown too, with why.
func dialErr(addr string, err error) error {
	if errors.Is(err, ErrNotTheEngine) {
		return fmt.Errorf("%w: %s: %w", spec.ErrEngineDown, addr, err)
	}
	if errors.Is(err, ErrNotRunning) {
		return fmt.Errorf("%w: %s", spec.ErrEngineDown, addr)
	}
	return fmt.Errorf("skein-engine's socket %s: %w", addr, err)
}

// contract refuses an answer of another door number than this binary's, as
// the engine refuses a request of one: this binary is the caller.
func contract(got int) error { return Client{}.contract(got) }

// door is the door number c speaks.
func (c Client) door() int { return cmp.Or(c.speaks, spec.DoorVersion) }

// contract refuses an answer of another door number than c speaks.
func (c Client) contract(got int) error {
	if got != c.door() {
		return anotherDoor{doorMismatch: doorMismatch(reasons.DoorMismatch(strconv.Itoa(got), strconv.Itoa(c.door()))), engine: got}
	}
	return nil
}

// anotherDoor is a doorMismatch by the Engine's own answer, which gave its
// number (spec.EngineSpeaks).
type anotherDoor struct {
	doorMismatch
	engine int
}

func (a anotherDoor) EngineSpeaks() int { return a.engine }

// mismatched is whether the engine refused a message for its door number.
func mismatched(resp *http.Response, r spec.EngineRefusal) bool {
	return resp.StatusCode == http.StatusConflict && strings.HasPrefix(r.Error, spec.ErrDoorMismatch.Error()+":")
}

// doorMismatch is spec.ErrDoorMismatch whose text is the refusal's sentence
// alone, so that what says it says the sentence as it is.
type doorMismatch string

func (m doorMismatch) Error() string      { return string(m) }
func (doorMismatch) Is(target error) bool { return target == spec.ErrDoorMismatch }
