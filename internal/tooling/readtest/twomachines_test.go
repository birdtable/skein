package readtest

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
)

// verifyLedger is what is wrong with b's ledger as a chain: each line b's,
// its sequence from 1 with no gap, its prev_hash the line before's hash,
// its digest its payload's and its hash the two's. It reads the hex as
// written and never calls Chain, which wrote it.
func verifyLedger(b Box) []string {
	lines, bad, err := ledger.Read(paths.Dirs{State: b.State}, "acme")
	if err != nil {
		return []string{fmt.Sprintf("%s: the ledger is not read: %v", b.Name, err)}
	}
	var out []string
	if bad != 0 || len(lines) == 0 {
		out = append(out, fmt.Sprintf("%s: %d lines read, %d not", b.Name, len(lines), bad))
	}
	prev := strings.Repeat("0", 64)
	for i, l := range lines {
		where := fmt.Sprintf("%s: line %d", b.Name, i+1)
		if l.Machine != b.Name || l.Seq != int64(i+1) {
			out = append(out, fmt.Sprintf("%s is machine %q seq %d", where, l.Machine, l.Seq))
		}
		if l.PrevHash != prev {
			out = append(out, where+"'s prev_hash is not the line before's hash")
		}
		bare := l
		bare.PayloadDigest, bare.PrevHash, bare.Hash = "", "", ""
		payload, err := Canonical(bare)
		if err != nil {
			out = append(out, fmt.Sprintf("%s: %v", where, err))
			continue
		}
		if d := sha256.Sum256(payload); hex.EncodeToString(d[:]) != l.PayloadDigest {
			out = append(out, where+"'s payload_digest is not its payload's")
		}
		pb, perr := hex.DecodeString(l.PrevHash)
		db, derr := hex.DecodeString(l.PayloadDigest)
		if h := sha256.Sum256(append(pb, db...)); perr != nil || derr != nil || hex.EncodeToString(h[:]) != l.Hash {
			out = append(out, where+"'s hash is not sha256(prev_hash, payload_digest)")
		}
		prev = l.Hash
	}
	return out
}

// twoMachineFaults is what makes a and b not two machines: a name, a state
// folder, a machine.toml or a clock they share, a ledger that does not
// verify on its own, a launcher that does not list its own sessions, or a
// spool that does not hold its own agents.
func twoMachineFaults(t *testing.T, a, b Box) []string {
	t.Helper()
	var out []string
	if a.Name == "" || a.Name == b.Name {
		out = append(out, fmt.Sprintf("both machines are named %q", a.Name))
	}
	if a.State == b.State || a.MachineFile == b.MachineFile {
		out = append(out, "the two machines share a state folder or a machine.toml")
	}
	if a.Now().Equal(b.Now()) {
		out = append(out, "the two machines share a clock")
	}
	for _, m := range []Box{a, b} {
		out = append(out, verifyLedger(m)...)
		if _, err := machine.ReadConfig(m.MachineFile); err != nil {
			out = append(out, fmt.Sprintf("%s: machine.toml: %v", m.Name, err))
		}
		hs, err := m.Launcher.List(context.Background(), "acme")
		if err != nil {
			out = append(out, fmt.Sprintf("%s: List: %v", m.Name, err))
		}
		var listed []string
		for _, h := range hs {
			listed = append(listed, h.Agent)
			if h.Launcher != m.Name {
				out = append(out, fmt.Sprintf("%s: %s is held by launcher %q", m.Name, h.Agent, h.Launcher))
			}
		}
		if !sameSet(listed, m.Agents) {
			out = append(out, fmt.Sprintf("%s: its launcher lists %v, not %v", m.Name, listed, m.Agents))
		}
		if got := spooled(t, m); !sameSet(got, m.Agents) {
			out = append(out, fmt.Sprintf("%s: its spool holds %v, not %v", m.Name, got, m.Agents))
		}
	}
	return out
}

// spooled is the agents whose sessions m's spool holds.
func spooled(t *testing.T, m Box) []string {
	t.Helper()
	f, err := os.Open(m.Spool())
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []string
	s := bufio.NewScanner(f)
	for s.Scan() {
		e, err := spool.Parse(s.Bytes())
		if err != nil {
			t.Fatalf("%s: %v", m.Spool(), err)
		}
		out = append(out, e.Agent)
	}
	return out
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// What it costs when this fails: the two-machine tests (replication,
// status, placement, verify) read two machines that are one in disguise,
// or a ledger whose chain is broken before the code under test reads it,
// and pass or fail for the fixture's sake.
func TestTwoMachines(t *testing.T) {
	t.Parallel()
	t.Run("box and box2 are two machines", func(t *testing.T) {
		t.Parallel()
		a, b := TwoMachines(t, fake.New)
		for _, f := range twoMachineFaults(t, a, b) {
			t.Error(f)
		}
		if a.Name != "box" || b.Name != "box2" || !b.Now().Equal(a.Now().Add(Skew)) {
			t.Errorf("the machines are %s at %s and %s at %s", a.Name, a.Now(), b.Name, b.Now())
		}
	})
	t.Run("control: one name for both is refused", func(t *testing.T) {
		t.Parallel()
		a, b := TwoMachinesNamed(t, fake.New, "box", "box")
		if got := twoMachineFaults(t, a, b); !slices.Contains(got, `both machines are named "box"`) {
			t.Errorf("one name for both was not seen: %q", got)
		}
	})
	t.Run("control: a line changed after it was chained does not verify", func(t *testing.T) {
		t.Parallel()
		a, _ := TwoMachines(t, fake.New)
		raw, err := os.ReadFile(a.Ledger())
		if err != nil {
			t.Fatal(err)
		}
		tampered := bytes.Replace(raw, []byte("declared and not running"), []byte("declared and not runnin"), 1)
		if err := os.WriteFile(a.Ledger(), tampered, 0o600); err != nil {
			t.Fatal(err)
		}
		if len(verifyLedger(a)) == 0 {
			t.Error("a changed reason verified")
		}
	})
	t.Run("the chain is the ledger vectors' arithmetic", func(t *testing.T) {
		t.Parallel()
		vectorsHoldChain(t)
	})
}

// vectorsHoldChain chains the ledger vectors' lines again and compares
// each field with what jq and sha256sum made (internal/facts/ledger/
// testdata), so Chain is not the only word on what a hash is.
func vectorsHoldChain(t *testing.T) {
	t.Helper()
	f, err := os.Open(filepath.Join(Root(), "..", "..", "..", "facts", "ledger", "testdata", "chain-vectors.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	type vector struct {
		Payload, PayloadDigest, PrevHash, Hash string
	}
	var vs []vector
	var lines []ledger.Line
	s := bufio.NewScanner(f)
	for s.Scan() {
		var v struct {
			Payload       string `json:"payload"`
			PayloadDigest string `json:"payload_digest"`
			PrevHash      string `json:"prev_hash"`
			Hash          string `json:"hash"`
		}
		if err := json.Unmarshal(s.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		var l ledger.Line
		if err := json.Unmarshal([]byte(v.Payload), &l); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, l)
		vs = append(vs, vector{v.Payload, v.PayloadDigest, v.PrevHash, v.Hash})
	}
	if len(vs) == 0 {
		t.Fatal("no vectors read")
	}
	got, err := Chain("box", lines)
	if err != nil {
		t.Fatal(err)
	}
	for i, l := range got {
		bare := l
		bare.PayloadDigest, bare.PrevHash, bare.Hash = "", "", ""
		payload, err := Canonical(bare)
		if err != nil {
			t.Fatal(err)
		}
		if string(payload) != vs[i].Payload || l.PayloadDigest != vs[i].PayloadDigest || l.PrevHash != vs[i].PrevHash || l.Hash != vs[i].Hash {
			t.Errorf("link %d: Chain made %s %s %s from\n%s\nwhere the vectors hold %s %s %s from\n%s", i+1,
				l.PayloadDigest, l.PrevHash, l.Hash, payload, vs[i].PayloadDigest, vs[i].PrevHash, vs[i].Hash, vs[i].Payload)
		}
	}
}
