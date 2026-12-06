// Package heads is the log of every machine's chain heads: each head a leaf
// of one append-only RFC 6962 Merkle tree, whose root is what an anchor
// holds (12.7, 13.3 the chain). One receipt for a root covers every head
// under it, the controller's and its remotes', and a receipt for an older
// root stays checkable against the grown log by an inclusion proof.
package heads

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	fwrite "github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// Dir is the anchors' folder, in the state folder, and FileName the heads
// log in it.
const (
	Dir      = "anchors"
	FileName = "heads.jsonl"
)

// appendWait is how long Append waits for another process's append to the
// log before its head is refused.
const appendWait = 2 * time.Second

// maxSeq is 2^53, the largest seq every float64 reader of the leaf's JSON
// holds exactly, as the ledger's chain holds its numbers.
const maxSeq = 1 << 53

// Head is one machine's chain head at a moment: the seq and hash of the
// last ledger line it had written, as a leaf of the heads log.
type Head struct {
	Machine string    `json:"machine"`
	Seq     int64     `json:"seq"`
	Hash    string    `json:"hash"`
	At      time.Time `json:"at"`
}

// Path is the log's path: <state>/anchors/heads.jsonl, under d's state folder.
func Path(d paths.Dirs) (string, error) {
	if d.State == "" {
		return "", errors.New("skein's state folder is not known")
	}
	return filepath.Join(d.State, Dir, FileName), nil
}

// Leaf is h as the tree hashes it: the head as a JSON object in RFC 8785's
// canonical form (jsontext's Canonicalize), its time in UTC. A head with no
// machine, a seq outside 1 to 2^53, a hash that is not 32 bytes of
// lowercase hex or no time is refused, naming the field.
func Leaf(h Head) ([]byte, error) {
	switch {
	case h.Machine == "":
		return nil, errors.New("a head with no machine")
	case h.Seq < 1 || h.Seq > maxSeq:
		return nil, fmt.Errorf("a head of %s with seq %d, outside 1 to 2^53", h.Machine, h.Seq)
	case !lowerHex32(h.Hash):
		return nil, fmt.Errorf("a head of %s whose hash %q is not 32 bytes of lowercase hex", h.Machine, h.Hash)
	case h.At.IsZero():
		return nil, fmt.Errorf("a head of %s with no time", h.Machine)
	}
	h.At = h.At.UTC()
	b, err := json.Marshal(h)
	if err != nil {
		return nil, err
	}
	v := jsontext.Value(b)
	if err := v.Canonicalize(); err != nil {
		return nil, err
	}
	return v, nil
}

// lowerHex32 is whether s is 32 bytes as 64 lowercase hex digits.
func lowerHex32(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == 32 && hex.EncodeToString(b) == s
}

// Parse is the head a leaf holds. A leaf that is not exactly Leaf of the
// head it decodes to, by a field, a space or a key out of order, is refused:
// the tree hashes the bytes, so two spellings of one head would be two leaves.
func Parse(leaf []byte) (Head, error) {
	var h Head
	if err := json.Unmarshal(leaf, &h); err != nil {
		return Head{}, fmt.Errorf("a heads log leaf that is not a head: %w", err)
	}
	want, err := Leaf(h)
	if err != nil {
		return Head{}, err
	}
	if !bytes.Equal(want, leaf) {
		return Head{}, fmt.Errorf("a heads log leaf of %s that is not in its canonical form", h.Machine)
	}
	return h, nil
}

// Append writes h's leaf at the end of the log, in one write, through
// go-files' write.Append under its hold across processes. The log is never
// moved aside (Unbounded): every leaf ever appended is in the tree.
func Append(ctx context.Context, d paths.Dirs, h Head) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	leaf, err := Leaf(h)
	if err != nil {
		return err
	}
	p, err := Path(d)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(filepath.Dir(p))
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck // a root opened to append through
	ctx, cancel := context.WithTimeout(ctx, appendWait)
	defer cancel()
	return fwrite.Append(ctx, root, FileName, leaf, 0, fwrite.Unbounded())
}

// Read is every leaf of the log, oldest first, as its bytes stand; no log
// is no leaves. Each line must Parse: a line that does not, a torn last
// line among them, is refused with its number, never skipped, since a
// leaf left out moves every leaf after it to another place in the tree.
func Read(d paths.Dirs) ([][]byte, error) {
	p, err := Path(d)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p) //nolint:gosec // skein's own state file
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return nil, nil
	}
	if b[len(b)-1] != '\n' {
		return nil, fmt.Errorf("%s: line %d is torn, with no newline", p, bytes.Count(b, []byte("\n"))+1)
	}
	var leaves [][]byte
	for i, line := range bytes.Split(b[:len(b)-1], []byte("\n")) {
		if _, err := Parse(line); err != nil {
			return nil, fmt.Errorf("%s: line %d: %w", p, i+1, err)
		}
		leaves = append(leaves, line)
	}
	return leaves, nil
}
