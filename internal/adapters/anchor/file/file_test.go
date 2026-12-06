package file

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

const hash = "9f2c4e1a7b3d5f60819a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f70"

func madeHead() spec.Head { return spec.Head{Seq: 41, Hash: hash} }

func madeTime() time.Time { return time.Date(2026, 12, 6, 7, 0, 0, 0, time.UTC) }

func anchor(t *testing.T) Anchor {
	t.Helper()
	return Anchor{Dir: isolate.TempDir(t), Machine: "box", Now: madeTime}
}

// The file anchor keeps the Anchor slot's promises.
//
// What it costs when this fails: a receipt verifies for a head it was not
// made for, or an edited one verifies, and the chain's anchoring proves
// nothing.
func TestFileKeepsTheAnchorContract(t *testing.T) {
	t.Parallel()
	contract.Anchor(t, func(t *testing.T) contract.AnchorCase {
		t.Helper()
		return contract.AnchorCase{Anchor: anchor(t)}
	})
}

// A receipt is written once, to <machine>-<seq>.receipt.json, mode 0444; a
// second publish for the same seq is refused and leaves the file as it was;
// Verify passes on the written file and fails on an edited one.
//
// What it costs when this fails: a receipt is replaced after it was given
// out, so a head that was anchored can be anchored again as another.
func TestAReceiptIsWrittenOnceAndNeverOverwritten(t *testing.T) {
	t.Parallel()
	a := anchor(t)
	head, at := madeHead(), madeTime()
	r, err := a.Anchor(t.Context(), head)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a.Dir, "box-41.receipt.json")
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0o444 {
		t.Fatalf("the receipt file: %v, %v: want mode 0444", st, err)
	}
	before, _ := os.ReadFile(path)
	if !r.At.Equal(at) || string(before) != string(r.Proof) {
		t.Errorf("the receipt %+v and the file %q differ", r, before)
	}
	if err := a.Verify(t.Context(), head, r); err != nil {
		t.Errorf("Verify on the written file: %v", err)
	}

	other := head
	other.Hash = "1e0d2c3b4a5968778695a4b3c2d1e0f1f2e3d4c5b6a79881726354453627180"
	if _, err := a.Anchor(t.Context(), other); !errors.Is(err, ErrExists) {
		t.Errorf("a second publish for seq 41: %v, want ErrExists", err)
	}
	if _, err := a.Anchor(t.Context(), head); !errors.Is(err, ErrExists) {
		t.Errorf("the same head again: %v, want ErrExists", err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("the refused publish changed the file: %q", after)
	}

	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"root":"edited","size":41}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if a.Verify(t.Context(), head, r) == nil {
		t.Error("Verify passes on an edited file")
	}
}

func TestAMachineNameCannotLeaveTheFolder(t *testing.T) {
	t.Parallel()
	for _, m := range []string{"", "..", "a/b", `a\b`} {
		a := anchor(t)
		a.Machine = m
		if _, err := a.Anchor(t.Context(), madeHead()); err == nil {
			t.Errorf("machine %q was taken", m)
		}
	}
}
