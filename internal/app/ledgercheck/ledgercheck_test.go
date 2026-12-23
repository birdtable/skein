package ledgercheck

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// sent is a fleet's ledger as the Engine would send it, from lines.
type sent []byte

func (s sent) Ledger(_ context.Context, _, _ string, w io.Writer) error {
	_, err := w.Write(s)
	return err
}

// down is an Engine that is not there.
type down struct{}

func (down) Ledger(context.Context, string, string, io.Writer) error { return spec.ErrEngineDown }

// chainOf is n lines of machine's chain, each sealed onto the one before.
func chainOf(t *testing.T, machine string, n int) [][]byte {
	t.Helper()
	var lines [][]byte
	prev := ledger.Genesis
	for i := range n {
		l, err := ledger.Seal(prev, ledger.Line{Schema: ledger.Schema, At: time.Date(2026, 12, 7, 9, 0, i, 0, time.UTC),
			Project: "acme", Agent: "builder-2", Action: "start", Machine: machine, Seq: int64(i + 1)})
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(l)
		if err != nil {
			t.Fatal(err)
		}
		lines, prev = append(lines, append(b, '\n')), l.Hash
	}
	return lines
}

// Each machine's chain is checked on its own: a whole one whole, its head
// its last line's, and in a broken one the line that breaks it named. An
// Engine that is not there is its error, and an empty ledger no chain.
//
// What it costs when this fails: skein fleet history --check passes a fleet's changed
// ledger, or reads two machines' chains as one and fails a whole ledger.
func TestEachMachinesChainIsCheckedOnItsOwn(t *testing.T) {
	t.Parallel()
	box, box2 := chainOf(t, "box", 3), chainOf(t, "box-2", 2)
	box2[1] = bytes.Replace(box2[1], []byte(`"builder-2"`), []byte(`"hub"`), 1)
	chains, err := Check(t.Context(), sent(bytes.Join(append(box, box2...), nil)), "acme", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(chains) != 2 {
		t.Fatalf("%d chains, want box's and box-2's: %+v", len(chains), chains)
	}
	if b := chains[0]; b.Machine != "box" || b.Report.First != nil || b.Report.Lines != 3 || b.Report.Head == "" {
		t.Errorf("box's chain checks as %+v (first %+v), want 3 whole lines", b, b.Report.First)
	}
	if w := chains[1]; w.Machine != "box-2" || w.Report.First == nil || w.Report.First.Seq != 2 || w.Report.First.Kind != ledger.DigestKind {
		t.Errorf("box-2's chain checks as %+v (first %+v), want line 2 named by its digest", w, w.Report.First)
	}
	if _, err := Check(t.Context(), down{}, "acme", ""); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("no Engine: %v, want ErrEngineDown", err)
	}
	if chains, err := Check(t.Context(), sent(nil), "acme", ""); err != nil || len(chains) != 0 {
		t.Errorf("an empty ledger: %+v (%v), want no chain", chains, err)
	}
}

func (s sent) LedgerAfter(ctx context.Context, project, machine string, _ uint64, w io.Writer) error {
	return s.Ledger(ctx, project, machine, w)
}

func (d down) LedgerAfter(ctx context.Context, project, machine string, _ uint64, w io.Writer) error {
	return d.Ledger(ctx, project, machine, w)
}
