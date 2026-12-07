// Package engineclient is a client of skein-engine's socket, the door's: it
// asks "are you up", asks the engine to own a fleet and to let one go, and
// sends a fleet's rows, its Orchestrator, an agent's state and its sign of
// life, each one request of kernel/spec's messages, carrying the contract
// version, and waits for the socket after a start. It dials through a
// LocalDialer. The socket is where the engine recorded it in skein's state
// folder, never a place the client works out: the engine chose its folder
// from its own environment. No record, or a socket nothing listens on, is
// spec.ErrEngineDown; an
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
	"io/fs"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/go-files/trust"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Timeout is the longest one call may take: the engine answers from
// memory, so a call that takes longer has no engine behind it to wait for.
const Timeout = 3 * time.Second

// maxAnswer is the most bytes an answer may hold: the fleets, by name.
const maxAnswer = 1 << 20

// maxRecord is the most bytes the socket's record may hold: one path.
const maxRecord = 4 << 10

// A Client asks the socket that where names at each call, reached through
// its dial.
type Client struct {
	where   func() (string, error)
	dial    LocalDialer
	timeout time.Duration // Timeout where 0
}

var (
	_ spec.EngineDoor = Client{}
	_ spec.EngineRows = Client{}
)

// At is the client of the engine whose state folder is state.
func At(state string) spec.EngineDoor { return AtSocket(state) }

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
		return "", fmt.Errorf("%w: no socket is recorded at %s", spec.ErrEngineDown, record)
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
// socket to take a call, then asks Up.
func (c Client) Await(ctx context.Context, by time.Time) error {
	addr, err := c.where()
	for errors.Is(err, spec.ErrEngineDown) && time.Now().Before(by) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(poll):
		}
		addr, err = c.where()
	}
	if err != nil {
		return err
	}
	conn, err := c.dial.Until(ctx, addr, by)
	if err != nil {
		return dialErr(addr, err)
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
	addr, err := c.where()
	if err != nil {
		return err
	}
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) { return c.dial.Local(ctx, addr) }
	limit := c.timeout
	if limit == 0 {
		limit = Timeout
	}
	client := &http.Client{Transport: &http.Transport{DialContext: dial, DisableKeepAlives: true}, Timeout: limit}
	req, err := http.NewRequestWithContext(ctx, method, "http://engine"+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return dialErr(addr, err)
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // the answer is read; a close that fails loses nothing
	dec := json.NewDecoder(io.LimitReader(resp.Body, maxAnswer))
	if resp.StatusCode != http.StatusOK {
		var r spec.EngineRefusal
		if err := dec.Decode(&r); err != nil || r.Error == "" {
			return fmt.Errorf("skein-engine answered %s %s with %s", method, path, resp.Status)
		}
		switch {
		case path == spec.EngineLetGoPath && resp.StatusCode == http.StatusNotFound:
			return fmt.Errorf("%w: %s", spec.ErrEngineNotOwned, r.Error)
		case path == spec.EngineSeenPath && resp.StatusCode == http.StatusNotFound && strings.Contains(r.Error, spec.ErrNoAgentState.Error()):
			return fmt.Errorf("%w: %s", spec.ErrNoAgentState, r.Error)
		case resp.StatusCode == http.StatusBadRequest && strings.Contains(r.Error, spec.ErrRefusedRow.Error()):
			return fmt.Errorf("%w: %s", spec.ErrRefusedRow, r.Error)
		}
		return fmt.Errorf("skein-engine refused %s: %s", path, r.Error)
	}
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("skein-engine's answer to %s is not its message: %w", path, err)
	}
	return nil
}

// dialErr is err from the socket at addr: spec.ErrEngineDown where
// nothing listens on it, and otherwise err itself, a permission refused or
// the context's end among them, naming the socket.
func dialErr(addr string, err error) error {
	if errors.Is(err, ErrNotRunning) {
		return fmt.Errorf("%w: %s", spec.ErrEngineDown, addr)
	}
	return fmt.Errorf("skein-engine's socket %s: %w", addr, err)
}

// contract refuses an answer of another contract than this binary's.
func contract(got int) error {
	if got != spec.ContractVersion {
		return fmt.Errorf("skein-engine speaks contract %d, and this skein speaks %d: run the skein-engine beside this skein", got, spec.ContractVersion)
	}
	return nil
}
