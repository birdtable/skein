package heads

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/transparency-dev/merkle/compact"
	"github.com/transparency-dev/merkle/proof"
	"github.com/transparency-dev/merkle/rfc6962"
)

// hasher is RFC 6962's: SHA-256, a leaf hashed after a 0x00 byte and an
// inner node after a 0x01, so no leaf can pass for a node (12.7).
var hasher = rfc6962.DefaultHasher //nolint:gochecknoglobals // the library's own stateless hasher

// leafHash is a leaf's hash in the tree, RFC 6962's 0x00-prefixed SHA-256.
func leafHash(leaf []byte) []byte { return hasher.HashLeaf(leaf) }

// ErrRoot is a root, an inclusion proof or a leaf that does not hold
// against the root it is checked against, found by errors.Is.
var ErrRoot = errors.New("the heads log does not reproduce the root")

// Tree is the RFC 6962 Merkle tree over a log's leaves, in the order they
// were appended. It keeps the hash of every whole subtree, so a root or an
// inclusion proof of any earlier size comes from the same Tree: a receipt
// for an older root stays checkable against a newer log.
type Tree struct {
	// levels[0] is each leaf's hash; levels[l][i] is the hash of the whole
	// subtree over leaves i<<l to (i+1)<<l, present only where all of them are.
	levels [][][]byte
}

// NewTree is the tree over leaves, oldest first. The leaves are hashed as
// they are, byte for byte: a leaf changed by one byte is another tree.
func NewTree(leaves [][]byte) *Tree {
	hs := make([][]byte, len(leaves))
	for i, l := range leaves {
		hs[i] = leafHash(l)
	}
	t := &Tree{levels: [][][]byte{hs}}
	for below := hs; len(below) > 1; {
		up := make([][]byte, len(below)/2)
		for i := range up {
			up[i] = hasher.HashChildren(below[2*i], below[2*i+1])
		}
		t.levels = append(t.levels, up)
		below = up
	}
	return t
}

// Size is the number of leaves in the tree.
func (t *Tree) Size() uint64 { return uint64(len(t.levels[0])) }

// Root is the root of the tree over its first size leaves: RFC 6962's
// MTH, SHA-256 of nothing for no leaves. A size past the tree's is refused.
func (t *Tree) Root(size uint64) ([]byte, error) {
	if size > t.Size() {
		return nil, fmt.Errorf("a heads log root at size %d, past the log's %d leaves", size, t.Size())
	}
	if size == 0 {
		return hasher.EmptyRoot(), nil
	}
	rf := compact.RangeFactory{Hash: hasher.HashChildren}
	r := rf.NewEmptyRange(0)
	for _, h := range t.levels[0][:size] {
		if err := r.Append(h, nil); err != nil {
			return nil, err
		}
	}
	return r.GetRootHash(nil)
}

// Inclusion is the RFC 6962 audit path of leaf index, counted from 0, in
// the tree over the first size leaves: the hashes that, with the leaf's
// own, rebuild that tree's root.
func (t *Tree) Inclusion(index, size uint64) ([][]byte, error) {
	if size > t.Size() {
		return nil, fmt.Errorf("an inclusion proof at size %d, past the log's %d leaves", size, t.Size())
	}
	nodes, err := proof.Inclusion(index, size)
	if err != nil {
		return nil, fmt.Errorf("an inclusion proof of leaf %d: %w", index, err)
	}
	hs := make([][]byte, len(nodes.IDs))
	for i, id := range nodes.IDs {
		hs[i] = t.levels[id.Level][id.Index]
	}
	return nodes.Rehash(hs, hasher.HashChildren)
}

// VerifyInclusion checks that leaf, as its bytes stand, is leaf index of
// the tree of size leaves whose root is root, by path, an Inclusion proof.
// A changed leaf, a wrong index or size, a changed path or another root
// fails with ErrRoot.
func VerifyInclusion(leaf []byte, index, size uint64, path [][]byte, root []byte) error {
	if err := proof.VerifyInclusion(hasher, index, size, leafHash(leaf), path, root); err != nil {
		return fmt.Errorf("%w: leaf %d of %d: %w", ErrRoot, index, size, err)
	}
	return nil
}

// CheckRoot rebuilds the root of the first size leaves and checks it is
// root, the one that was published: a leaf changed since, by one byte,
// fails with ErrRoot, as does a log shorter than size.
func CheckRoot(leaves [][]byte, size uint64, root []byte) error {
	got, err := NewTree(leaves).Root(size)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRoot, err)
	}
	if !bytes.Equal(got, root) {
		return fmt.Errorf("%w published at size %d: %x, rebuilt %x", ErrRoot, size, root, got)
	}
	return nil
}
