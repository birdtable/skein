//go:build cgo

package perf

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"time"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Project and Machine are the made-up fleet's and the machine its ledger
// lines name.
const (
	Project = "acme"
	Machine = "box"
)

// FleetDB is a fleet database to write. Every size is a count, per agent
// per day where it says so.
type FleetDB struct {
	Agents int
	Days   int
	// Events and Ledger are the hook events and ledger lines each agent
	// has each day.
	Events, Ledger int
	// One event in PayloadEvery is a tool's answer too large for its row,
	// PayloadBytes of it kept in content under its digest, as the Engine
	// keeps one.
	PayloadEvery, PayloadBytes int
	// Recent is each agent's events in the 24 h before the run, the day a
	// round's window holds (AppendRecentEvents). They are dated at the
	// run's own time, so no cached database holds them, and Key leaves
	// them out.
	Recent int
	Seed   uint64 // one seed, one database
}

// ScaleFleetDB is the epic's fleet: 40 agents over three weeks, with
// payloads enough to pass 200 MB on disk, as the live fleets' databases do.
func ScaleFleetDB(seed uint64) FleetDB {
	return FleetDB{Agents: 40, Days: 21, Events: 300, Ledger: 40, PayloadEvery: 18, PayloadBytes: 16 << 10, Seed: seed}
}

// PayloadTotal is the bytes the payloads come to: a floor of the file's
// size, known before anything is written.
func (s FleetDB) PayloadTotal() int64 {
	if s.PayloadEvery < 1 {
		return 0
	}
	return int64(s.Agents*s.Days*s.Events/s.PayloadEvery) * int64(s.PayloadBytes)
}

// DBCounts is what a WriteFleetDB wrote, as counted while writing it, and
// the file it made, its size and how long it took.
type DBCounts struct {
	Path     string
	Events   int // hook events
	Payloads int // of them, the ones with content
	Ledger   int // ledger lines, one chain
	Bytes    int64
	Took     time.Duration
}

// WriteFleetDB writes s as Project's fleet database under state, a skein
// state folder that holds none yet, through the store's own writer, so it
// follows the record's schema as the Engine writes it: each agent's day of
// events in one PutEvents, then its ledger lines, each sealed onto the one
// before it, in one AppendLines. The writes go one at a time, in one
// order, so one seed writes one file: the same bytes past DuckDB's main
// header (DBDigest). Nothing here reads the clock but Took.
func WriteFleetDB(ctx context.Context, state string, s FleetDB) (DBCounts, error) {
	if s.Agents < 1 || s.Days < 1 || s.Events < 1 || s.PayloadEvery < 1 || s.PayloadBytes < 1 {
		return DBCounts{}, fmt.Errorf("perf: %+v asks for no agent, day, event or payload", s)
	}
	began := time.Now()
	d := paths.Dirs{State: state}
	c := DBCounts{}
	var err error
	if c.Path, err = d.FleetDatabase(Project); err != nil {
		return c, err
	}
	if _, err := os.Stat(c.Path); err == nil {
		return c, fmt.Errorf("perf: %s is there already, and a fleet database is written whole", c.Path)
	}
	w, err := store.OpenFleetWriter(ctx, d, Project)
	if err != nil {
		return c, err
	}
	err = writeFleet(ctx, w, s, &c)
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return c, err
	}
	st, err := os.Stat(c.Path)
	if err != nil {
		return c, err
	}
	c.Bytes, c.Took = st.Size(), time.Since(began)
	return c, nil
}

// writeFleet writes s's days in order through w, counting into c: each
// agent's events, then its ledger lines, day after day.
func writeFleet(ctx context.Context, w *store.Writer, s FleetDB, c *DBCounts) error {
	g := gen{r: rand.New(rand.NewPCG(s.Seed, 4982)), s: s, c: c, prev: ledger.Genesis, machine: Machine} //nolint:gosec // a made-up fleet: one seed, one database
	// each agent has a session bound, as a fleet of started agents has, so
	// what a read does for each agent's session is in the run
	for a := range s.Agents {
		b := spec.Binding{Schema: 2, At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Project: Project, Agent: agentName(a), SessionID: fmt.Sprintf("00000000-0000-4000-8000-%012d", a), Source: "startup", Cwd: "/work/" + agentName(a)}
		if err := w.PutBinding(ctx, b); err != nil {
			return fmt.Errorf("perf: %s's binding: %w", agentName(a), err)
		}
	}
	for day := range s.Days {
		for a := range s.Agents {
			if err := w.PutEvents(ctx, g.events(day, a)); err != nil {
				return fmt.Errorf("perf: %s's events of day %d: %w", agentName(a), day, err)
			}
			lines, err := g.ledger(day, a)
			if err != nil {
				return err
			}
			if len(lines) > 0 {
				if _, err := w.AppendLines(ctx, lines); err != nil {
					return fmt.Errorf("perf: %s's ledger lines of day %d: %w", agentName(a), day, err)
				}
			}
		}
	}
	if c.Events == 0 {
		return errors.New("perf: no event written")
	}
	return nil
}

// gen draws a fleet's rows from one seed, in one order, counting into c;
// prev is the ledger's head so far, and machine the one its lines name.
type gen struct {
	r       *rand.Rand
	s       FleetDB
	c       *DBCounts
	prev    string
	machine string
}

// events is agent a's hook events of day, each stamped with its run as the
// Engine stamps a hook's from its binding, every PayloadEvery-th one a
// PostToolUse whose payload goes to content.
func (g *gen) events(day, a int) []store.EventPut {
	start := Epoch().AddDate(0, 0, day)
	session := fmt.Sprintf("00000000-0000-4000-8000-%06d%06d", day, a)
	run := fmt.Sprintf("run-%03d-%03d", day, a)
	puts := make([]store.EventPut, 0, g.s.Events)
	for i := range g.s.Events {
		e := spec.SpoolEvent{V: 1, ID: fmt.Sprintf("ev-%03d-%03d-%05d", day, a, i), Project: Project, Machine: Machine,
			Agent: agentName(a), Session: session, RunID: run, Kind: pick(g.r, events()), Src: "hook",
			TS:   start.Add(time.Duration(i*86400/g.s.Events+g.r.IntN(60)) * time.Second),
			Data: map[string]any{toolKey: pick(g.r, tools()), "n": g.r.IntN(1000)}}
		var payload []byte
		if g.c.Events%g.s.PayloadEvery == 0 {
			payload = text(g.r, g.s.PayloadBytes)
			sum := sha256.Sum256(payload)
			e.Kind, e.Data, e.DataBlob, e.DataBytes = "PostToolUse", nil, hex.EncodeToString(sum[:]), len(payload)
			g.c.Payloads++
		}
		puts = append(puts, store.EventPut{Event: e, Payload: payload})
		g.c.Events++
	}
	return puts
}

// ledger is agent a's ledger lines of day, each sealed onto the one before.
func (g *gen) ledger(day, a int) ([][]byte, error) {
	start := Epoch().AddDate(0, 0, day)
	lines := make([][]byte, 0, g.s.Ledger)
	for i := range g.s.Ledger {
		g.c.Ledger++
		l, err := ledger.Seal(g.prev, ledger.Line{Schema: 1, Machine: g.machine, Seq: int64(g.c.Ledger), Project: Project, Agent: agentName(a),
			At:     start.Add(time.Duration(i*86400/g.s.Ledger+g.r.IntN(60)) * time.Second),
			Action: pick(g.r, actions()), Reason: fmt.Sprintf("round %d of day %d", i, day), By: "skein"})
		if err != nil {
			return nil, fmt.Errorf("perf: seal ledger line %d: %w", g.c.Ledger, err)
		}
		b, err := json.Marshal(l)
		if err != nil {
			return nil, err
		}
		lines, g.prev = append(lines, b), l.Hash
	}
	return lines, nil
}

func tools() []string   { return []string{"Bash", "Read", "Edit", "Grep", "Write"} }
func actions() []string { return []string{"start", "stop", "watch", "queued", "park"} }

// text is n bytes of made-up tool output from r: printable, and as hard to
// compress as random letters, so the payloads hold their size on disk.
func text(r *rand.Rand, n int) []byte {
	const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 \n"
	b := make([]byte, n)
	for i := range b {
		b[i] = letters[r.IntN(len(letters))]
	}
	return b
}

// mainHeader is the size of DuckDB's main header, the file's first block:
// it holds an identifier DuckDB draws at random for each new file, and a
// checksum over it, so two files of the same rows differ there and
// nowhere else.
const mainHeader = 4096

// DBDigest is the sha256 of the database file at path past DuckDB's main
// header: two files written from one seed have the same DBDigest.
func DBDigest(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // a database this package wrote
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck // only read
	if _, err := f.Seek(mainHeader, io.SeekStart); err != nil {
		return "", err
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// AppendFleetLedger appends s's ledger lines to the fleet's database at
// path, as WriteFleetDB writes them but naming machine, a chain of its own
// from the first line: a round reads its own machine's chain, and a host's
// name is not known before the run. It answers how many it appended.
func AppendFleetLedger(ctx context.Context, path string, s FleetDB, machine string) (int, error) {
	w, err := store.OpenWriter(ctx, path)
	if err != nil {
		return 0, err
	}
	var c DBCounts
	g := gen{r: rand.New(rand.NewPCG(s.Seed, 4983)), s: s, c: &c, prev: ledger.Genesis, machine: machine} //nolint:gosec // a made-up fleet: one seed, one chain
	for day := range s.Days {
		for a := range s.Agents {
			lines, err := g.ledger(day, a)
			if err == nil && len(lines) > 0 {
				_, err = w.AppendLines(ctx, lines)
			}
			if err != nil {
				return c.Ledger, errors.Join(fmt.Errorf("perf: %s's ledger lines of day %d: %w", agentName(a), day, err), w.Close())
			}
		}
	}
	return c.Ledger, w.Close()
}
