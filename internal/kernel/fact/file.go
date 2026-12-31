package fact

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"strings"
)

// HeadMax is how much of a file's start keys it with its device and inode:
// a file deleted and another written under the same inode is not read on
// from the first one's offset.
const HeadMax = 1024

// StateMax caps a parser's checkpoint, as the index's CHECK
// does. The checkpoint holds the view's File beside the
// continuation, so a long session's can pass it: that file is parsed from
// its start by each process.
const StateMax = 256 << 10

// ErrState is a parser's state over StateMax: the source is parsed from its
// start next time.
var ErrState = errors.New("the parser's state is over its cap")

// The kinds of file a FileID names, as the index's sources.kind holds them.
const (
	SourceTranscript = "transcript"
	SourceSpool      = "spool"
	SourceRunLog     = "runlog" // a project's run log of NOW lines
)

// A FileID is a file as the index keys it: its device and inode, so a file
// reached by two paths is one file, and a digest of its head, on Machine,
// the machine that read it, since a device and an inode name a file on one
// machine only. It is here, in the leaf, so a feeder names the file it read
// without importing the index (an adapter imports the kernel alone).
type FileID struct {
	Machine  string
	Dev, Ino uint64
	Size     int64
	HeadLen  int
	HeadSum  [32]byte
	Kind     string // a Source kind; SourceTranscript when empty
	head     []byte
}

// Identify is the only place a file's head is digested: it
// takes the file's bytes, its size, and dev and ino, the system's identity
// of the open file, which the caller reads through go-files' fileid.Of: the
// kernel holds to the standard library.
func Identify(dev, ino uint64, f io.ReaderAt, size int64) (FileID, error) {
	id := FileID{Dev: dev, Ino: ino, Size: size}
	n := min(size, HeadMax)
	b := make([]byte, n)
	if got, err := f.ReadAt(b, 0); int64(got) < n {
		return FileID{}, fmt.Errorf("the file is shorter than its size says: %w", err)
	}
	id.HeadLen, id.HeadSum, id.head = int(n), sha256.Sum256(b), b
	return id, nil
}

// Named is a file the index keys by a name, not by its inode: one read
// from git, or a day of the spool, which is one source whether it is plain
// or closed into another file. head is its first bytes, at most HeadMax,
// and its digest keys it as Identify's does, so a file that grew still
// matches.
func Named(kind, name string, size int64, head []byte) FileID {
	h := fnv.New64a()
	_, _ = h.Write([]byte(name))
	head = head[:min(len(head), HeadMax)]
	return FileID{Ino: h.Sum64() >> 1, Size: size, HeadLen: len(head), HeadSum: sha256.Sum256(head), Kind: kind, head: head}
}

// Matches is whether a head kept as n bytes digesting to sum is this file's
// start. A head kept shorter than this file's is checked against this
// file's first n bytes, so a file that grew still matches.
func (id FileID) Matches(n int, sum []byte) bool {
	if id.head == nil {
		return n == id.HeadLen && bytes.Equal(sum, id.HeadSum[:])
	}
	if n > len(id.head) {
		return false
	}
	s := sha256.Sum256(id.head[:n])
	return bytes.Equal(sum, s[:])
}

// ErrNoMachine is a FileID that names no machine: its device and inode
// could be any machine's file.
var ErrNoMachine = errors.New("the file names no machine")

// Validate is nil when id names the machine that read it, a machine of
// spaces alone being none, and ErrNoMachine otherwise.
func (id FileID) Validate() error {
	if strings.TrimSpace(id.Machine) == "" {
		return ErrNoMachine
	}
	return nil
}

// FirstBytes are the file's first bytes as this FileID read them, nil where
// it holds only their digest. JSON leaves them out, so a sender that needs
// them to arrive sends them beside the FileID.
func (id FileID) FirstBytes() []byte { return id.head }

// WithFirstBytes is id holding b as its first bytes, where b is what its
// digest names, and id as it is otherwise.
func (id FileID) WithFirstBytes(b []byte) FileID {
	if b != nil && len(b) == id.HeadLen && sha256.Sum256(b) == id.HeadSum {
		id.head = b
	}
	return id
}
