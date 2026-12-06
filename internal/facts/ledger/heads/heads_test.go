package heads

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// TestMain keeps the run's environment out of the tests: only make's
// switches pass, and the tests have a HOME of their own.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m)
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// vectors is testdata/rfc6962.json: RFC 6962's reference leaves, the root
// of every size from 0 to 8, and audit paths, all as hex.
type vectors struct {
	Leaves    []string `json:"leaves"`
	Roots     []string `json:"roots"`
	Inclusion []struct {
		Index uint64   `json:"index"`
		Size  uint64   `json:"size"`
		Path  []string `json:"path"`
	} `json:"inclusion"`
}

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("testdata hex %q: %v", s, err)
	}
	return b
}

func readVectors(t *testing.T) (leaves [][]byte, v vectors) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "rfc6962.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	for _, l := range v.Leaves {
		leaves = append(leaves, unhex(t, l))
	}
	return leaves, v
}

// head is a made-up head of machine at seq, its hash seq's byte repeated.
func head(machine string, seq int64) Head {
	return Head{
		Machine: machine,
		Seq:     seq,
		Hash:    strings.Repeat(hex.EncodeToString([]byte{byte(seq)}), 32),
		At:      time.Date(2026, 12, 6, 3, 0, int(seq), 0, time.UTC),
	}
}

// appendAll appends hs to the log in d's state folder, in order.
func appendAll(t *testing.T, d paths.Dirs, hs ...Head) {
	t.Helper()
	for _, h := range hs {
		if err := Append(context.Background(), d, h); err != nil {
			t.Fatal(err)
		}
	}
}

// #2543: the heads log is RFC 6962's tree. Over the
// reference leaves it builds every reference root and audit path, the same
// leaves build the same root, each leaf of each size has a proof that
// holds, an older root's proof comes from the grown tree, and a proof for a
// changed leaf is refused. The plant: a leaf hashed without RFC 6962's
// 0x00 prefix, which reds the known-vector case.
//
// What it costs when this fails: a root that no other RFC 6962 verifier
// rebuilds, or a receipt that covers a head the log never held.
func TestHeadsLog(t *testing.T) {
	t.Parallel()
	leaves, v := readVectors(t)

	t.Run("known vectors", func(t *testing.T) {
		t.Parallel()
		tree := NewTree(leaves)
		for size, want := range v.Roots {
			got, err := tree.Root(uint64(size))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, unhex(t, want)) {
				t.Errorf("root at size %d is %x, RFC 6962's is %s", size, got, want)
			}
		}
		for _, c := range v.Inclusion {
			got, err := tree.Inclusion(c.Index, c.Size)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(c.Path) {
				t.Fatalf("leaf %d of %d: a path of %d hashes, RFC 6962's has %d", c.Index, c.Size, len(got), len(c.Path))
			}
			for i, h := range c.Path {
				if !bytes.Equal(got[i], unhex(t, h)) {
					t.Errorf("leaf %d of %d: path[%d] is %x, RFC 6962's is %s", c.Index, c.Size, i, got[i], h)
				}
			}
		}
	})

	t.Run("same leaves, same root", func(t *testing.T) {
		t.Parallel()
		d1, d2 := paths.Dirs{State: isolate.TempDir(t)}, paths.Dirs{State: isolate.TempDir(t)}
		hs := []Head{head("box", 1), head("box-2", 7), head("box", 2)}
		appendAll(t, d1, hs...)
		appendAll(t, d2, hs...)
		l1, err := Read(d1)
		if err != nil {
			t.Fatal(err)
		}
		l2, err := Read(d2)
		if err != nil {
			t.Fatal(err)
		}
		r1, _ := NewTree(l1).Root(3)
		r2, _ := NewTree(l2).Root(3)
		if len(l1) != 3 || !bytes.Equal(r1, r2) {
			t.Errorf("two logs of the same %d heads: %d leaves, roots %x and %x", len(hs), len(l1), r1, r2)
		}
		swapped := []Head{hs[1], hs[0], hs[2]}
		d3 := paths.Dirs{State: isolate.TempDir(t)}
		appendAll(t, d3, swapped...)
		l3, _ := Read(d3)
		if r3, _ := NewTree(l3).Root(3); bytes.Equal(r1, r3) {
			t.Error("the same heads in another order built the same root")
		}
	})

	t.Run("a proof for every leaf of every size", func(t *testing.T) {
		t.Parallel()
		grown := NewTree(leaves)
		for size := uint64(1); size <= grown.Size(); size++ {
			root, err := NewTree(leaves[:size]).Root(size)
			if err != nil {
				t.Fatal(err)
			}
			for i := range size {
				// the grown tree's proof at an older size: a receipt for
				// that root stays checkable after the log grows.
				path, err := grown.Inclusion(i, size)
				if err != nil {
					t.Fatal(err)
				}
				if err := VerifyInclusion(leaves[i], i, size, path, root); err != nil {
					t.Errorf("leaf %d of %d: %v", i, size, err)
				}
			}
		}
	})

	t.Run("a changed leaf is refused", func(t *testing.T) {
		t.Parallel()
		tree := NewTree(leaves)
		root, _ := tree.Root(tree.Size())
		path, err := tree.Inclusion(5, tree.Size())
		if err != nil {
			t.Fatal(err)
		}
		changed := bytes.Clone(leaves[5])
		changed[0] ^= 1
		if err := VerifyInclusion(changed, 5, tree.Size(), path, root); !errors.Is(err, ErrRoot) {
			t.Errorf("a proof for a leaf with one bit changed: %v, want ErrRoot", err)
		}
		if err := VerifyInclusion(leaves[4], 5, tree.Size(), path, root); !errors.Is(err, ErrRoot) {
			t.Errorf("leaf 5's proof for leaf 4: %v, want ErrRoot", err)
		}
		if _, err := tree.Root(tree.Size() + 1); err == nil {
			t.Error("a root past the log's size was given")
		}
	})
}

// #2543: a root once published is checked by building it
// again from the log. One flipped bit anywhere in an old leaf, under a log
// that has grown since, either makes the log unreadable or rebuilds another
// root; the untouched log rebuilds it. The plant: CheckRoot that skips
// the root recomputation, which reds the tamper case.
//
// What it costs when this fails: an old head rewritten under an anchor
// that still says the log is whole.
func TestOldLeafTamper(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	appendAll(t, d, head("box", 1), head("box-2", 1), head("box", 2), head("box-2", 2), head("box", 3))
	leaves, err := Read(d)
	if err != nil {
		t.Fatal(err)
	}
	published, err := NewTree(leaves).Root(5)
	if err != nil {
		t.Fatal(err)
	}
	appendAll(t, d, head("box", 4), head("box-2", 3))

	p, _ := Path(d)
	whole, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	grown, err := Read(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckRoot(grown, 5, published); err != nil {
		t.Fatalf("the untouched, grown log does not rebuild its published root: %v", err)
	}

	// leaf 2, an old one, starts after the first two lines.
	start := len(leaves[0]) + 1 + len(leaves[1]) + 1
	// tampered is the log read back with byte at flipped by flip.
	tampered := func(t *testing.T, at int, flip byte) ([][]byte, error) {
		t.Helper()
		b := bytes.Clone(whole)
		b[at] ^= flip
		dt := paths.Dirs{State: isolate.TempDir(t)}
		if err := os.MkdirAll(filepath.Join(dt.State, Dir), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dt.State, Dir, FileName), b, 0o600); err != nil {
			t.Fatal(err)
		}
		return Read(dt)
	}

	t.Run("a hash digit, still a head", func(t *testing.T) {
		t.Parallel()
		at := start + bytes.Index(leaves[2], []byte(`"hash":"`)) + len(`"hash":"`)
		got, err := tampered(t, at, 1) // '0' and '1', 'b' and 'c': another lowercase hex digit
		if err != nil {
			t.Fatalf("a log with one hash digit changed should still read: %v", err)
		}
		if err := CheckRoot(got, 5, published); !errors.Is(err, ErrRoot) {
			t.Errorf("a changed hash digit in leaf 2: %v, want ErrRoot", err)
		}
	})

	t.Run("every byte of the leaf", func(t *testing.T) {
		t.Parallel()
		for i := range leaves[2] {
			got, err := tampered(t, start+i, 1)
			if err != nil {
				continue // a log that no longer reads reproduces no root
			}
			if err := CheckRoot(got, 5, published); !errors.Is(err, ErrRoot) {
				t.Errorf("byte %d of leaf 2 flipped: %v, want ErrRoot", i, err)
			}
		}
	})
}

// #2543: a leaf is one spelling of one head. Leaf refuses a head missing a
// field or holding one out of range, and Parse refuses any other spelling.
func TestLeafIsOneSpelling(t *testing.T) {
	t.Parallel()
	good := head("box", 9)
	leaf, err := Leaf(good)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"at":"2026-12-06T03:00:09Z","hash":"` + good.Hash + `","machine":"box","seq":9}`; string(leaf) != want {
		t.Errorf("leaf\n%s\nwant\n%s", leaf, want)
	}
	if h, err := Parse(leaf); err != nil || h != good {
		t.Errorf("Parse(Leaf(h)) = %v, %v; want %v", h, err, good)
	}
	inZone := good
	inZone.At = good.At.In(time.FixedZone("CET", 3600))
	if l, _ := Leaf(inZone); !bytes.Equal(l, leaf) {
		t.Errorf("the same moment in another zone is another leaf: %s", l)
	}
	for name, h := range map[string]Head{
		"no machine":    {Seq: 1, Hash: good.Hash, At: good.At},
		"seq 0":         {Machine: "box", Hash: good.Hash, At: good.At},
		"seq past 2^53": {Machine: "box", Seq: 1<<53 + 1, Hash: good.Hash, At: good.At},
		"upper hex":     {Machine: "box", Seq: 1, Hash: strings.Repeat("AB", 32), At: good.At},
		"short hash":    {Machine: "box", Seq: 1, Hash: good.Hash[:62], At: good.At},
		"no time":       {Machine: "box", Seq: 1, Hash: good.Hash},
	} {
		if _, err := Leaf(h); err == nil {
			t.Errorf("%s: a leaf was made", name)
		}
	}
	for _, other := range []string{
		`{"machine":"box","seq":9,"hash":"` + good.Hash + `","at":"2026-12-06T03:00:09Z"}`,
		`{"at":"2026-12-06T03:00:09Z", "hash":"` + good.Hash + `","machine":"box","seq":9}`,
		`{"at":"2026-12-06T03:00:09Z","hash":"` + good.Hash + `","machine":"box","seq":9,"x":1}`,
	} {
		if _, err := Parse([]byte(other)); err == nil {
			t.Errorf("another spelling parsed: %s", other)
		}
	}
	d := paths.Dirs{State: isolate.TempDir(t)}
	appendAll(t, d, good)
	p, _ := Path(d)
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"at":`)
	_ = f.Close()
	if _, err := Read(d); err == nil || !strings.Contains(err.Error(), "line 2 is torn") {
		t.Errorf("a torn last line: %v, want it named", err)
	}
}
