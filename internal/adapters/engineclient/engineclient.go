// Package engineclient is a client of skein-engine's socket, the door's: it
// asks "are you up", asks the engine to own a fleet and to let one go,
// sends a fleet's rows, its Orchestrator, an agent's state and its sign of
// life, counts its agents' sends and keeps their CI waits (kept.go), each
// one request of kernel/spec's messages, carrying the contract
// version, and waits for the socket after a start. It dials through a
// LocalDialer. A socket nothing listens on is spec.ErrEngineDown; an
// answer of another contract, or a refusal, is said in the engine's words;
// a let-go of a fleet not owned is spec.ErrEngineNotOwned, a sign of life
// of an agent with no row spec.ErrNoAgentState, and a row the record
// refuses spec.ErrRefusedRow.
package engineclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Timeout is the longest one call may take: the engine answers from
// memory, so a call that takes longer has no engine behind it to wait for.
const Timeout = 3 * time.Second

// maxAnswer is the most bytes an answer may hold: the fleets, by name.
const maxAnswer = 1 << 20

// A Client asks the socket at Addr, reached through its dial.
type Client struct {
	Addr string
	dial LocalDialer
	http *http.Client
}

var (
	_ spec.EngineDoor  = Client{}
	_ spec.EngineRows  = Client{}
	_ spec.EngineReads = Client{}
)

// At is the client of the engine whose state folder is state.
func At(state string) spec.EngineDoor { return AtSocket(state) }

// AtSocket is the Client of the engine whose state folder is state, for
// the calls of both its ports.
func AtSocket(state string) Client {
	return New(filepath.Join(state, spec.EngineSocketFolder, spec.EngineSocketName), Dial{})
}

// New is the client of the socket at addr, reached through d.
func New(addr string, d LocalDialer) Client {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) { return d.Local(ctx, addr) }
	return Client{Addr: addr, dial: d, http: &http.Client{Transport: &http.Transport{DialContext: dial, DisableKeepAlives: true}}}
}

// Await waits, until by, for the socket to take a call, then asks Up.
func (c Client) Await(ctx context.Context, by time.Time) error {
	conn, err := c.dial.Until(ctx, c.Addr, by)
	if err != nil {
		return c.dialErr(err)
	}
	_ = conn.Close() //nolint:errcheck // a probe's connection: nothing was sent on it
	return c.Up(ctx)
}

// Up asks the engine "are you up": nil when it answers with the contract
// this binary speaks.
func (c Client) Up(ctx context.Context) error {
	var up spec.EngineUp
	if err := c.call(ctx, http.MethodGet, spec.EngineUpPath, nil, &up); err != nil {
		return err
	}
	return contract(up.Contract)
}

// Own asks the engine to own the fleet name, its roster file, an absolute
// path.
func (c Client) Own(ctx context.Context, name, file string) (spec.EngineFleets, error) {
	return c.fleets(ctx, spec.EngineOwnPath, spec.EngineOwn{Contract: spec.ContractVersion, Name: name, File: file})
}

// LetGo asks the engine to let the fleet name go.
func (c Client) LetGo(ctx context.Context, name string) (spec.EngineFleets, error) {
	return c.fleets(ctx, spec.EngineLetGoPath, spec.EngineLetGo{Contract: spec.ContractVersion, Name: name})
}

// PutOrchestrator sends o, the one place that orchestrates the fleet
// o.Project, and returns once the engine has committed it:
// spec.ErrRefusedRow where the record refuses the row.
func (c Client) PutOrchestrator(ctx context.Context, o spec.Orchestrator) error {
	return c.write(ctx, spec.EngineOrchestratorPath, spec.EngineOrchestrator{Contract: spec.ContractVersion, Project: o.Project,
		Place: o.Place, Machine: o.Machine, Since: o.Since, HandedFrom: o.HandedFrom, Protocol: o.Protocol})
}

// PutAgentState sends a's agent_state row whole to the fleet a.Project,
// and returns once the engine has committed it.
func (c Client) PutAgentState(ctx context.Context, a spec.AgentState) error {
	return c.write(ctx, spec.EngineAgentStatePath, spec.EngineAgentState{Contract: spec.ContractVersion, Project: a.Project,
		Agent: a.Agent, Machine: a.Machine, State: a.State, Session: a.Session, Launcher: a.Launcher, Since: a.Since, Seen: a.Seen, Wake: a.Wake})
}

// SeeAgent sends agent's sign of life at at, on machine, to the fleet
// project: spec.ErrNoAgentState when the engine holds no row for it there.
func (c Client) SeeAgent(ctx context.Context, project, machine, agent string, at time.Time) error {
	return c.write(ctx, spec.EngineSeenPath, spec.EngineSeen{Contract: spec.ContractVersion, Project: project, Machine: machine, Agent: agent, At: at})
}

// AgentStates are the fleet project's agent_state rows, by agent, as the
// engine has committed them: spec.ErrEngineNotOwned when it does not own
// the fleet.
func (c Client) AgentStates(ctx context.Context, project string) ([]spec.AgentState, error) {
	body, err := json.Marshal(spec.EngineAgentsAsk{Contract: spec.ContractVersion, Project: project})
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
// oldest first: spec.ErrEngineNotOwned when it does not own the fleet.
func (c Client) EventsOfKind(ctx context.Context, project, kind string, from, to time.Time) ([]spec.SpoolEvent, error) {
	body, err := json.Marshal(spec.EngineEventsAsk{Contract: spec.ContractVersion, Project: project, Kind: kind, From: from, To: to})
	if err != nil {
		return nil, err
	}
	var got spec.EngineEventRows
	if err := c.call(ctx, http.MethodPost, spec.EngineEventsOfKindPath, body, &got); err != nil {
		return nil, err
	}
	if err := contract(got.Contract); err != nil {
		return nil, err
	}
	return got.Events, nil
}

// write posts m to path and reads the engine's word that it committed.
func (c Client) write(ctx context.Context, path string, m any) error {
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

// fleets posts m to path and reads the fleets the engine owns after it.
func (c Client) fleets(ctx context.Context, path string, m any) (spec.EngineFleets, error) {
	body, err := json.Marshal(m)
	if err != nil {
		return spec.EngineFleets{}, err
	}
	var out spec.EngineFleets
	if err := c.call(ctx, http.MethodPost, path, body, &out); err != nil {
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

// exchange sends one request, held open up to wait past Timeout, and
// decodes the answer into outs' value for its status, which it returns; a
// status outs does not name is the engine's refusal. A status whose value
// is nil carries no message.
func (c Client) exchange(ctx context.Context, method, path string, body []byte, wait time.Duration, outs map[int]any) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout+wait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, "http://engine"+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, c.dialErr(err)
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
	case namesAFleet(path) && resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("%w: %s", spec.ErrEngineNotOwned, r.Error)
	case path == spec.EngineSeenPath && resp.StatusCode == http.StatusNotFound && strings.Contains(r.Error, spec.ErrNoAgentState.Error()):
		return fmt.Errorf("%w: %s", spec.ErrNoAgentState, r.Error)
	case resp.StatusCode == http.StatusBadRequest && strings.Contains(r.Error, spec.ErrRefusedRow.Error()):
		return fmt.Errorf("%w: %s", spec.ErrRefusedRow, r.Error)
	case path == spec.EngineApplyPath && resp.StatusCode != http.StatusBadRequest:
		return fmt.Errorf("%w: %s", spec.ErrEngineNoWorker, r.Error)
	}
	return fmt.Errorf("skein-engine refused %s: %s", path, r.Error)
}

// namesAFleet is whether a 404 at path can only mean the engine does not
// own the fleet the request names.
func namesAFleet(path string) bool {
	switch path {
	case spec.EngineLetGoPath, spec.EngineAgentsPath, spec.EngineEventsOfKindPath, spec.EngineWaitPath, spec.EngineWaitDonePath, spec.EngineWaitsPath:
		return true
	}
	return false
}

// dialErr is err from the socket: spec.ErrEngineDown where nothing
// listens on it, and otherwise err itself, a permission refused or the
// context's end among them, naming the socket. A socket not shown to be
// the engine's is spec.ErrEngineDown too, with why.
func (c Client) dialErr(err error) error {
	if errors.Is(err, ErrNotTheEngine) {
		return fmt.Errorf("%w: %s: %w", spec.ErrEngineDown, c.Addr, err)
	}
	if errors.Is(err, ErrNotRunning) {
		return fmt.Errorf("%w: %s", spec.ErrEngineDown, c.Addr)
	}
	return fmt.Errorf("skein-engine's socket %s: %w", c.Addr, err)
}

// contract refuses an answer of another contract than this binary's.
func contract(got int) error {
	if got != spec.ContractVersion {
		return fmt.Errorf("skein-engine speaks contract %d, and this skein speaks %d: run the skein-engine beside this skein", got, spec.ContractVersion)
	}
	return nil
}
