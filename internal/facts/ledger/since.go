package ledger

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/birdtable/skein/internal/kernel/lines"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// BreakError is Since's refusal of a range whose chain does not continue:
// the line at Seq does not chain onto the hash before it, the caller's for
// the first line served, or its own hash is not its seal.
type BreakError struct {
	Seq int64
	Why string
}

func (e *BreakError) Error() string {
	return fmt.Sprintf("the ledger's chain breaks at seq %d: %s", e.Seq, e.Why)
}

// ErrUnserved is Since's refusal of a range the log does not hold: a seq
// past the head, or a line of the range missing from the log.
var ErrUnserved = errors.New("the ledger does not hold the range asked for")

// Since is at most n lines of the log's chain after seq after, oldest
// first, and the head, the chain's last line, so a caller tailing by cursor
// (the Stream API) or pulling a range from a remote (replication) reads one
// reader. held is the hash the caller holds for the line at after, Genesis
// for after 0. Every line served is checked: its prev_hash must be the hash
// before it, held for the first, and its hash its own seal, or Since returns
// a BreakError naming its seq and serves nothing. A range past the head or
// with a line missing is refused with ErrUnserved. Since only reads the log;
// a log whose chain starts again (Append's seq 1 onto Genesis) is served
// from its last chain, and a missing log is an empty one.
func Since(d paths.Dirs, after int64, held string, n int) (out []Line, head Line, err error) {
	if n < 1 || after < 0 {
		return nil, Line{}, fmt.Errorf("a ledger range of %d lines after seq %d: %w", n, after, ErrUnserved)
	}
	p, err := Path(d)
	if err != nil {
		return nil, Line{}, err
	}
	f, err := os.Open(p) //nolint:gosec // skein's own state file
	if errors.Is(err, fs.ErrNotExist) {
		return sinceOf(nil, Line{}, after, held)
	}
	if err != nil {
		return nil, Line{}, err
	}
	defer f.Close() //nolint:errcheck // a file opened only to read
	st, err := f.Stat()
	if err != nil {
		return nil, Line{}, err
	}
	_, _, err = lines.From(io.NewSectionReader(f, 0, st.Size()), 0, MaxLine, func(b []byte, _ int64) {
		var l Line
		if json.Unmarshal(b, &l) != nil || l.Hash == "" || l.Seq < 1 {
			return
		}
		if l.Seq == 1 && l.PrevHash == Genesis {
			out = out[:0] // the chain starts again
		}
		head = l
		if l.Seq > after && l.Seq <= after+int64(n) {
			out = append(out, l)
		}
	})
	if err != nil {
		return nil, Line{}, err
	}
	return sinceOf(out, head, after, held)
}

// sinceOf checks got, the lines after seq after that the read kept, against
// the head and held, and is Since's answer.
func sinceOf(got []Line, head Line, after int64, held string) ([]Line, Line, error) {
	if after > head.Seq {
		return nil, Line{}, fmt.Errorf("seq %d is past the head at %d: %w", after, head.Seq, ErrUnserved)
	}
	prev := held
	for i, l := range got {
		if want := after + int64(i) + 1; l.Seq != want {
			return nil, Line{}, fmt.Errorf("seq %d is missing: %w", want, ErrUnserved)
		}
		if l.PrevHash != prev {
			return nil, Line{}, &BreakError{Seq: l.Seq, Why: "its prev_hash is not the hash before it"}
		}
		s, err := Seal(l.PrevHash, l)
		if err != nil || s.Hash != l.Hash {
			return nil, Line{}, &BreakError{Seq: l.Seq, Why: "its hash is not its seal"}
		}
		prev = l.Hash
	}
	if len(got) == 0 && after < head.Seq {
		return nil, Line{}, fmt.Errorf("seq %d is missing: %w", after+1, ErrUnserved)
	}
	return got, head, nil
}
