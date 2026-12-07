// Package receipts keeps each anchor's receipt in a folder, one file a
// receipt, written once, so a later check can read it back and verify it
// offline.
package receipts

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	fwrite "github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Folder is a receipts folder, made on the first receipt kept in it.
type Folder string

// Keep writes r as <seq>-<time>.json and answers that name, which is the
// pointer an anchors row holds. A receipt is never overwritten.
func (f Folder) Keep(ctx context.Context, r spec.Receipt) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	b, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(string(f), 0o700); err != nil {
		return "", fmt.Errorf("the receipts folder: %w", err)
	}
	name := strconv.FormatUint(r.Head.Seq, 10) + "-" + r.At.UTC().Format("20060102T150405.000000000Z") + ".json"
	if err := fwrite.File(filepath.Join(string(f), name), append(b, '\n'), fwrite.NoReplace()); err != nil {
		return "", fmt.Errorf("the receipt of line %d was not kept: %w", r.Head.Seq, err)
	}
	return name, nil
}

// Read is the receipt kept as name.
func (f Folder) Read(name string) (spec.Receipt, error) {
	var r spec.Receipt
	root, err := os.OpenRoot(string(f))
	if err != nil {
		return r, err
	}
	defer root.Close() //nolint:errcheck // a folder opened to read one name
	b, err := root.ReadFile(name)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return r, fmt.Errorf("the receipt %s: %w", name, err)
	}
	return r, nil
}
