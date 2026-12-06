package tsa

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	fwrite "github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Kind is the anchor_kind a manifest names.
const Kind = "tsa"

// Publication is what Publish stamps: the heads log's root, and the
// machine's own chain head the root covers, which the manifest records.
type Publication struct {
	// Machine names the machine, one path element.
	Machine string
	// Head is the machine's chain head, a leaf under Root.
	Head spec.Head
	// Root is the heads log's root: Seq its size, Hash the root.
	Root spec.Head
}

// Manifest is the file kept beside a token: what was stamped, by whom and
// when, and the token's file and digest. Its natural key is the machine
// and AnchoredAt, the token's own time.
type Manifest struct {
	V           int       `json:"v"`
	Machine     string    `json:"machine"`
	AnchoredAt  time.Time `json:"anchored_at"`
	Seq         uint64    `json:"seq"`
	Hash        string    `json:"hash"`
	Size        uint64    `json:"size"`
	Root        string    `json:"root"`
	Kind        string    `json:"anchor_kind"`
	Authority   string    `json:"authority"`
	Receipt     string    `json:"receipt_pointer"`
	TokenSHA256 string    `json:"token_sha256"`
}

// Publish stamps p's root and keeps the token as the receipt:
// <Dir>/<machine>/<seq>-<time>.tsr, and beside it the manifest, the same
// name with .json. Neither is ever overwritten. A stamp that fails is an
// *Error with its reason, and leaves no file.
func (a *Anchor) Publish(ctx context.Context, p Publication) (Manifest, error) {
	if a.dir == "" {
		return Manifest{}, errors.New("anchor/tsa: no receipts folder is set")
	}
	if p.Machine == "" || p.Machine == "." || p.Machine == ".." || strings.ContainsAny(p.Machine, `/\`) {
		return Manifest{}, fmt.Errorf("anchor/tsa: the machine %q is not one path element", p.Machine)
	}
	ts, err := a.stamp(ctx, p.Root.Hash)
	if err != nil {
		return Manifest{}, err
	}
	at := ts.Time.UTC()
	name := strconv.FormatUint(p.Head.Seq, 10) + "-" + at.Format("20060102T150405.000000000Z")
	sum := sha256.Sum256(ts.RawToken)
	m := Manifest{
		V: 1, Machine: p.Machine, AnchoredAt: at, Seq: p.Head.Seq, Hash: p.Head.Hash,
		Size: p.Root.Seq, Root: p.Root.Hash, Kind: Kind, Authority: a.host,
		Receipt: name + ".tsr", TokenSHA256: hex.EncodeToString(sum[:]),
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return Manifest{}, err
	}
	dir := filepath.Join(a.dir, p.Machine)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Manifest{}, fmt.Errorf("anchor/tsa: the receipts folder: %w", err)
	}
	token := filepath.Join(dir, m.Receipt)
	if err := fwrite.File(token, ts.RawToken, fwrite.NoReplace()); err != nil {
		return Manifest{}, fmt.Errorf("anchor/tsa: the token was not kept: %w", err)
	}
	if err := fwrite.File(filepath.Join(dir, name+".json"), append(b, '\n'), fwrite.NoReplace()); err != nil {
		return Manifest{}, errors.Join(fmt.Errorf("anchor/tsa: the manifest was not kept: %w", err), os.Remove(token))
	}
	return m, nil
}
