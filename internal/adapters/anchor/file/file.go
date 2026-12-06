// Package file is an Anchor that writes each receipt once to a file in a
// folder a person names, for a person with no time stamp service (13.4).
// It is local: it dials nothing, and Verify rereads the file.
//
// The limit (12.7): this is append-only at the application level and not
// immutable. A file is created once and never opened for writing again,
// mode 0444, but whoever owns the folder can still remove it or change its
// mode and rewrite it. Every receipt says so in its Anchor field.
package file

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Limit is what a receipt says about this anchor's guarantee.
const Limit = "file: append-only at the application level, not immutable"

// Anchor writes <Dir>/<Machine>-<seq>.receipt.json for each head it fixes.
// Dir must exist; Machine names this machine in the file name and may hold
// no path separator. Now is the clock, time.Now when nil.
type Anchor struct {
	Dir     string
	Machine string
	Now     func() time.Time
}

// ErrExists is a second publish for a seq that already has a receipt.
var ErrExists = errors.New("a receipt for this seq already exists and is never overwritten")

// body is the file's content: the head's root and size (its seq) and the
// time the receipt was written.
type body struct {
	Root string    `json:"root"`
	Size uint64    `json:"size"`
	Time time.Time `json:"time"`
}

var _ spec.Anchor = Anchor{}

func (a Anchor) name(seq uint64) (string, error) {
	if a.Machine == "" || strings.ContainsAny(a.Machine, `/\`) || a.Machine == "." || a.Machine == ".." {
		return "", fmt.Errorf("the machine name %q cannot be part of a file name", a.Machine)
	}
	return fmt.Sprintf("%s-%d.receipt.json", a.Machine, seq), nil
}

// Anchor writes head's receipt with O_EXCL and mode 0444 and returns it. A
// receipt that is already there for head's seq is ErrExists, and its file is
// left as it was.
func (a Anchor) Anchor(ctx context.Context, head spec.Head) (spec.Receipt, error) {
	if err := ctx.Err(); err != nil {
		return spec.Receipt{}, err
	}
	name, err := a.name(head.Seq)
	if err != nil {
		return spec.Receipt{}, err
	}
	now := time.Now
	if a.Now != nil {
		now = a.Now
	}
	at := now().UTC()
	proof, err := json.Marshal(body{Root: head.Hash, Size: head.Seq, Time: at})
	if err != nil {
		return spec.Receipt{}, err
	}
	root, err := os.OpenRoot(a.Dir)
	if err != nil {
		return spec.Receipt{}, err
	}
	defer root.Close() //nolint:errcheck // a folder opened to write one name
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o444)
	if errors.Is(err, os.ErrExist) {
		return spec.Receipt{}, fmt.Errorf("%s: %w", name, ErrExists)
	}
	if err != nil {
		return spec.Receipt{}, err
	}
	_, werr := f.Write(proof)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = root.Remove(name) //nolint:errcheck // the half file this call made, so a retry can write the seq
		return spec.Receipt{}, werr
	}
	return spec.Receipt{Head: head, Anchor: Limit + ": " + name, At: at, Proof: proof}, nil
}

// Verify is nil when r is the receipt this anchor wrote for head: r names
// head, r's proof is what the file holds now, and it says head's root and
// size. It reads the file and nothing else, and never waits on ctx.
func (a Anchor) Verify(_ context.Context, head spec.Head, r spec.Receipt) error {
	if r.Head != head {
		return fmt.Errorf("the receipt is for %+v, not %+v", r.Head, head)
	}
	name, err := a.name(head.Seq)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(a.Dir)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck // a folder opened to read one name
	held, err := root.ReadFile(name)
	if err != nil {
		return fmt.Errorf("the receipt's file: %w", err)
	}
	if !bytes.Equal(held, r.Proof) {
		return fmt.Errorf("%s is not what the receipt holds: the file or the receipt has been changed", name)
	}
	var b body
	if err := json.Unmarshal(held, &b); err != nil {
		return fmt.Errorf("%s is not a receipt: %w", name, err)
	}
	if b.Root != head.Hash || b.Size != head.Seq {
		return fmt.Errorf("%s says root %q and size %d, not head %+v", name, b.Root, b.Size, head)
	}
	return nil
}
