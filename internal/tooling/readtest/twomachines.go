package readtest

// The second made-up machine (#2445): box2 beside box, for the tests of
// replication, status, placement and verify that read two machines. Each
// has a state folder of its own holding its ledger and its spool, a
// launcher that answers List with its own sessions, a machine.toml and a
// clock: box2's runs seven minutes ahead of box's, so a reader that takes
// one machine's time for the other's is seen.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// A Box is one made-up machine.
type Box struct {
	// Name is the machine's name, on each of its ledger lines.
	Name string
	// State is its skein state folder: runs.jsonl, and <project>/events.
	State string
	// MachineFile is its machine.toml.
	MachineFile string
	// Now is its clock.
	Now func() time.Time
	// Launcher holds its sessions, labelled with Name.
	Launcher *fake.Launcher
	// Agents are the acme agents it runs, in its launcher and its ledger.
	Agents []string
}

// Ledger is the path of b's runs.jsonl.
func (b Box) Ledger() string { return filepath.Join(b.State, ledger.FileName) }

// Spool is the path of b's spool file for acme on its clock's day.
func (b Box) Spool() string {
	return spool.Day(filepath.Join(b.State, project, "events"), b.Now())
}

// project is the project both machines run agents of.
const project = "acme"

// Skew is how far box2's clock runs ahead of box's.
const Skew = 7 * time.Minute

// TwoMachines is box and box2, each built under the test's own folders, each
// with a launcher newLauncher builds: the test hands in fake.New, since an
// adapter is constructed only in cmd/skein or a test (7.7 rule 10).
func TwoMachines(t testing.TB, newLauncher func() *fake.Launcher) (Box, Box) {
	t.Helper()
	return TwoMachinesNamed(t, newLauncher, "box", "box2")
}

// TwoMachinesNamed is TwoMachines with the names given, so a test can give
// both one name and see what reads them go wrong.
func TwoMachinesNamed(t testing.TB, newLauncher func() *fake.Launcher, first, second string) (Box, Box) {
	t.Helper()
	a := build(t, newLauncher(), first, Now, "cap = 12\n\n[profiles.mini]\nram = \"64G\"\ncores = 10\n", []string{"hub", "builder-2"})
	b := build(t, newLauncher(), second, Now.Add(Skew), "cap = 4\n\n[profiles.small]\nram = \"16G\"\ncores = 4\n", []string{"builder-3", "reviewer"})
	return a, b
}

// build makes one machine: its machine.toml, its launcher holding agents'
// sessions, a ledger that starts each and sends the first a note, chained
// line to line, and a spool with each one's session start.
func build(t testing.TB, l *fake.Launcher, name string, now time.Time, toml string, agents []string) Box {
	t.Helper()
	home := t.TempDir()
	b := Box{Name: name, State: filepath.Join(home, "state", "skein"), MachineFile: filepath.Join(home, "config", "skein", "machine.toml"),
		Now: func() time.Time { return now }, Launcher: l, Agents: agents}
	b.Launcher.Label = name
	for _, dir := range []string{b.State, filepath.Dir(b.MachineFile)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(b.MachineFile, []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	var lines []ledger.Line
	var events []spool.Event
	for i, agent := range agents {
		b.Launcher.Hold(project, agent)
		at := now.Add(time.Duration(i-len(agents)) * 10 * time.Minute)
		lines = append(lines, ledger.Line{At: at, Project: project, Agent: agent, Action: ledger.Started,
			Reason: "declared and not running", By: "operator", Class: ledger.ClassFull})
		events = append(events, spool.Event{V: spool.Version, ID: name + "-" + agent, TS: at, Project: project, Agent: agent,
			Kind: spool.SessionStart, Src: "hook"})
	}
	lines = append(lines, ledger.Line{At: now.Add(-time.Minute), Project: project, Agent: agents[0], Action: ledger.Sent,
		Reason: "a note from the operator, 12 characters", By: "operator", Class: ledger.ClassFull})
	chained, err := Chain(name, lines)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range chained {
		if err := ledger.Append(paths.Dirs{State: b.State}, l); err != nil {
			t.Fatal(err)
		}
	}
	var sp bytes.Buffer
	for _, e := range events {
		line, err := spool.Encode(e)
		if err != nil {
			t.Fatal(err)
		}
		sp.Write(line)
	}
	if err := os.MkdirAll(filepath.Dir(b.Spool()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b.Spool(), sp.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return b
}

// Chain is lines as machine's ledger, schema 2: each given machine, its
// sequence from 1 and its place on the chain, as the ledger's test data
// says (internal/facts/ledger/testdata/README.md): the payload is the line
// as canonical JSON without its three chain fields, its digest that
// payload's sha256, and its hash the sha256 of the previous line's hash
// and its digest, as bytes. The made-up ledgers are chained here until
// skein writes the chain itself; the vectors hold this to jq's arithmetic.
func Chain(machine string, lines []ledger.Line) ([]ledger.Line, error) {
	out := make([]ledger.Line, 0, len(lines))
	prev := make([]byte, sha256.Size) // the first line's prev_hash: 32 zero bytes
	for i, l := range lines {
		l.Schema, l.Machine, l.Seq = ledger.Schema, machine, int64(i+1)
		l.At = l.At.UTC()
		l.PayloadDigest, l.PrevHash, l.Hash = "", "", ""
		payload, err := Canonical(l)
		if err != nil {
			return nil, err
		}
		digest := sha256.Sum256(payload)
		hash := sha256.Sum256(append(append([]byte{}, prev...), digest[:]...))
		l.PayloadDigest, l.PrevHash, l.Hash = hex.EncodeToString(digest[:]), hex.EncodeToString(prev), hex.EncodeToString(hash[:])
		prev = hash[:]
		out = append(out, l)
	}
	return out, nil
}

// Canonical is l as the chain's payload: its JSON with the keys sorted and
// no spaces, numbers as written.
func Canonical(l ledger.Line) ([]byte, error) {
	b, err := json.Marshal(l)
	if err != nil {
		return nil, err
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var m map[string]any
	if err := d.Decode(&m); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	if err := e.Encode(m); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}
