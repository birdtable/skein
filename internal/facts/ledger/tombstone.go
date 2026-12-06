package ledger

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// Tombstoned is the action of a tombstone line (words.LedgerKinds).
const Tombstoned = "tombstone"

// Kept is what a tombstone keeps of what it removed (12.2 tombstones).
type Kept string

// What a tombstone keeps.
const (
	// KeptDigest is the removed content's sha256, as removed_digest.
	KeptDigest Kept = "digest"
	// KeptPointer is where the content lives now, outside skein, as
	// pointer.
	KeptPointer Kept = "pointer"
	// KeptNothing is the fact that something was there, and no more.
	KeptNothing Kept = "nothing"
)

// A Tombstone is one erasure or redaction, recorded (12.2 tombstones,
// 12.7 option A): which entity's field, why (a code), by whom (a person's
// role) and what is kept. Removed is the content taken out: it is never
// written, only its digest where Kept is KeptDigest, so the chain verifies
// after the content is gone.
type Tombstone struct {
	Project    string
	EntityKind string
	EntityID   string
	Field      string
	Why        string
	By         string
	Kept       Kept
	Pointer    string
	Removed    []byte
	At         time.Time
}

// ErrHoldsRemoved is a tombstone line that would carry the bytes it
// records as removed.
var ErrHoldsRemoved = errors.New("a tombstone line that holds the content it removes")

// minChecked is the shortest removed content the line is searched for:
// shorter content cannot be told apart from the line's own words.
const minChecked = 8

// Line is t as a ledger line, before Append chains it: the tombstone's
// fields after the line's own, and the removed content's digest where
// Kept is KeptDigest. A missing field, a Kept the list does not name, a
// pointer without KeptPointer, and a line that would hold the removed
// content are refused.
func (t Tombstone) Line() (Line, error) {
	if err := t.check(); err != nil {
		return Line{}, err
	}
	l := Line{Schema: Schema, At: t.At, Project: t.Project, Action: Tombstoned, By: t.By,
		Reason: fmt.Sprintf("%s %s's %s removed: %s; kept: %s", t.EntityKind, t.EntityID, t.Field, t.Why, t.Kept)}
	for _, k := range []string{"schema", "at", "project", "action", "reason", "by"} {
		l.keys = append(l.keys, key{name: k})
	}
	extra := [][2]string{{"entity_kind", t.EntityKind}, {"entity_id", t.EntityID}, {"field", t.Field}, {"why", t.Why}, {"kept", string(t.Kept)}}
	switch t.Kept {
	case KeptDigest:
		d := sha256.Sum256(t.Removed)
		extra = append(extra, [2]string{"removed_digest", hex.EncodeToString(d[:])})
	case KeptPointer:
		extra = append(extra, [2]string{"pointer", t.Pointer})
	case KeptNothing:
	}
	for _, e := range extra {
		raw, err := json.Marshal(e[1])
		if err != nil {
			return Line{}, err
		}
		l.keys = append(l.keys, key{name: e[0], raw: raw})
	}
	b, err := json.Marshal(l)
	if err != nil {
		return Line{}, err
	}
	if holds(b, t.Removed) {
		return Line{}, ErrHoldsRemoved
	}
	return l, nil
}

// check is the first field t lacks or holds wrong.
func (t Tombstone) check() error {
	for _, f := range [][2]string{{"project", t.Project}, {"entity kind", t.EntityKind}, {"entity id", t.EntityID}, {"field", t.Field}, {"why", t.Why}, {"by", t.By}} {
		if f[1] == "" {
			return fmt.Errorf("a tombstone names no %s", f[0])
		}
	}
	switch {
	case t.Kept != KeptDigest && t.Kept != KeptPointer && t.Kept != KeptNothing:
		return fmt.Errorf("a tombstone keeps %q: digest, pointer or nothing", t.Kept)
	case (t.Kept == KeptPointer) != (t.Pointer != ""):
		return errors.New("a tombstone has a pointer exactly when it keeps one")
	}
	return nil
}

// holds is whether line carries removed, as it is or as a JSON string
// spells it, where removed is long enough to tell.
func holds(line, removed []byte) bool {
	if len(removed) < minChecked {
		return false
	}
	quoted, err := json.Marshal(string(removed))
	if err != nil {
		return true
	}
	return bytes.Contains(line, removed) || bytes.Contains(line, quoted[1:len(quoted)-1])
}

// AppendTombstone chains t's line onto the log in d, as Append does: the
// removed content is never written, and the chain verifies after it.
func AppendTombstone(d paths.Dirs, t Tombstone) error {
	l, err := t.Line()
	if err != nil {
		return err
	}
	return Append(d, l)
}
