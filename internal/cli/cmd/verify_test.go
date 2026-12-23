package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/ledgercheck"
	"github.com/birdtable/skein/internal/engine/orchestrator/anchoring"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// engineLedger is an Engine that sends lines, or answers err.
type engineLedger struct {
	lines []byte
	err   error
}

func (e engineLedger) Ledger(_ context.Context, _, _ string, w io.Writer) error {
	if e.err != nil {
		return e.err
	}
	_, err := w.Write(e.lines)
	return err
}

// box3 is three lines of machine box's chain, as the file holds them.
func box3(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	prev := ledger.Genesis
	for i := range 3 {
		l, err := ledger.Seal(prev, ledger.Line{Schema: ledger.Schema, At: time.Date(2026, 12, 7, 9, 0, i, 0, time.UTC),
			Project: "acme", Agent: "builder-2", Action: "start", Machine: "box", Seq: int64(i + 1)})
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(l) //nolint:forbidigo // a ledger line for the fake Engine to send: no output of the command's
		if err != nil {
			t.Fatal(err)
		}
		out.Write(append(b, '\n'))
		prev = l.Hash
	}
	return out.Bytes()
}

// anchorsOf is an Engine that holds rows as one machine's anchors.
func anchorsOf(rows ...spec.AnchorRow) func(string) spec.EngineAnchors {
	return func(string) spec.EngineAnchors { return &anchorDoor{rows: rows} }
}

// skein fleet history --check lists each anchor and gap under its chain, and ends failed
// where the chain no longer holds a line it was anchored at.
//
// What it costs when this fails: a chain rewritten since it was anchored
// passes.
func TestVerifyListsAnchorsAndGaps(t *testing.T) { //nolint:paralleltest // serial: it sets EngineLedger and anchoring.Door and takes the process's streams
	roster := filepath.Join(isolate.TempDir(t), "skein.toml")
	if err := os.WriteFile(roster, []byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[runs]\nrepo = \"acme/hq\"\n[agents]\ne2e = { kind = \"e2e\", repo = \"acme/hq\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	was, wasAnchors := EngineLedger, anchoring.Door
	t.Cleanup(func() { EngineLedger, anchoring.Door = was, wasAnchors })
	whole := box3(t)
	EngineLedger = func(string) spec.EngineLedger { return engineLedger{lines: whole} }
	var last ledger.Line
	lines := bytes.Split(bytes.TrimSpace(whole), []byte("\n"))
	if err := json.Unmarshal(lines[2], &last); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	held := spec.AnchorRow{Machine: "box", At: at, Head: spec.Head{Seq: 3, Hash: last.Hash}, Kind: "tsa", Receipt: "3-first.json"}
	gap := held
	gap.Receipt, gap.Reason = "", "the service answered 503"
	lost := held
	lost.Head.Hash = strings.Repeat("0", 64)
	for _, c := range []struct {
		name string
		rows []spec.AnchorRow
		code int
		say  []string
	}{
		{"held", []spec.AnchorRow{held, gap}, 0, []string{"anchored line 3 (tsa), receipt 3-first.json", "gap at line 3 (tsa): the service answered 503"}},
		{"lost", []spec.AnchorRow{lost}, ending.Code(ending.Failed), []string{"anchored line 3 at ", "and the chain no longer holds it"}},
	} {
		anchoring.Door = anchorsOf(c.rows...)
		out, code := capture(t, func() int { return Verify(t.Context(), envDirs(t), VerifyOptions{File: roster}) })
		for _, say := range c.say {
			if strings.Contains(out, "would start the Engine") { // verify has no --apply, so it starts nothing and promises nothing
				t.Errorf("%s: promised a start:\n%s", c.name, out)
			}
			if code != c.code || !strings.Contains(out, say) {
				t.Errorf("%s: exit %d, said %q; want exit %d saying %q", c.name, code, out, c.code, say)
			}
		}
	}
}

// skein fleet history --check says each machine's chain whole with its head and ends 0,
// names the line that breaks one and ends failed, and ends not ready, in
// words, when the Engine is not there.
//
// What it costs when this fails: a changed ledger is passed, or a person
// is told nothing when the Engine could not be read.
func TestVerifySaysEachChainWholeOrWhereItBreaks(t *testing.T) { //nolint:paralleltest // serial: it sets EngineLedger and takes the process's streams
	roster := filepath.Join(isolate.TempDir(t), "skein.toml")
	if err := os.WriteFile(roster, []byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[runs]\nrepo = \"acme/hq\"\n[agents]\ne2e = { kind = \"e2e\", repo = \"acme/hq\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	was := EngineLedger
	t.Cleanup(func() { EngineLedger = was })
	whole := box3(t)
	lines := bytes.SplitAfter(whole, []byte("\n"))
	lines[1] = bytes.Replace(lines[1], []byte(`"builder-2"`), []byte(`"hub"`), 1)
	changed := bytes.Join(lines, nil)
	for _, c := range []struct {
		name string
		e    engineLedger
		code int
		say  string
	}{
		{"whole", engineLedger{lines: whole}, 0, "acme on box: 3 lines, the chain whole, head "},
		{"changed", engineLedger{lines: changed}, ending.Code(ending.Failed), "acme on box: the chain breaks at line 2, seq 2: its digest does not hold"},
		{"empty", engineLedger{}, 0, "acme's ledger in skein-engine holds no line"},
		{"down", engineLedger{err: spec.ErrEngineDown}, ending.Code(ending.NotReady), "skein-engine is not running, so acme's ledger can't be read: skein engine start starts it"},
	} {
		EngineLedger = func(string) spec.EngineLedger { return c.e }
		out, code := capture(t, func() int { return Verify(t.Context(), envDirs(t), VerifyOptions{File: roster}) })
		if code != c.code || !strings.Contains(out, c.say) {
			t.Errorf("%s: exit %d, said %q; want exit %d saying %q", c.name, code, out, c.code, c.say)
		}
	}
	EngineLedger = func(string) spec.EngineLedger { return engineLedger{lines: changed} }
	out, code := capture(t, func() int { return Verify(t.Context(), envDirs(t), VerifyOptions{File: roster, JSON: true}) })
	var rep ledgercheck.Report
	if err := json.Unmarshal([]byte(out), &rep); err != nil || code != ending.Code(ending.Failed) || len(rep.Chains) != 1 ||
		rep.Chains[0].Breaks == nil || *rep.Chains[0].Breaks != (ledgercheck.Break{Line: 2, Seq: 2, Kind: "digest"}) {
		t.Errorf("--json: exit %d, %+v (%v) from %q; want failed, box broken at line 2 by its digest", code, rep, err, out)
	}
}

func (e engineLedger) LedgerAfter(ctx context.Context, project, machine string, _ uint64, w io.Writer) error {
	return e.Ledger(ctx, project, machine, w)
}
