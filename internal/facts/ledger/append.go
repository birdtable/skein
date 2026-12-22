package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/step"
)

var errNoState = errors.New("skein's state folder is not known")

// MaxLine is the longest line kept: a reason is a sentence.
const MaxLine = 8 << 10

// appendWait is how long Append waits for another process's append to the
// log before its line is dropped and the error returned: a hook's whole
// budget is a few seconds (R9).
const appendWait = 2 * time.Second

// Append records l in the wired Book, which chains it onto the last line
// it holds: l's seq is the head's plus one and its prev_hash the head's
// hash, sealed by Seal (12.7), and a chain that holds no line, or whose
// last carries no hash, starts again at seq 1 onto Genesis. A line longer
// than MaxLine is refused and nothing is recorded.
//
// Append is AppendContext for a caller with no context in hand.
func Append(d paths.Dirs, l Line) error {
	return AppendContext(context.Background(), d, l) //nolint:forbidigo // go.concurrency.1: bounded by appendWait; the callers of Append hand in no context
}

// AppendContext is Append bounded by ctx: a ctx done before the line is
// written writes nothing and returns its error. It checks the line's kind,
// gives it its schema and its time, and adds it to the wired Book, as an act
// of ctx's step: a step that was left records nothing more, but the line of
// an act of it that was let in, recorded under that act's context.
func AppendContext(ctx context.Context, d paths.Dirs, l Line) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b, err := book()
	if err != nil {
		return err
	}
	if err := CheckKind(l.Action); err != nil {
		return err
	}
	l.Schema = Schema
	if l.At.IsZero() {
		l.At = time.Now()
	}
	l.At = l.At.UTC()
	return step.Act(ctx, func(ctx context.Context) error { return b.Add(ctx, d, l) })
}

// AppendDone is AppendContext for the line of what was done already: ctx's
// end does not stop it, as it does not undo what was done, and only its step
// being left does.
func AppendDone(ctx context.Context, d paths.Dirs, l Line) error {
	return AppendContext(context.WithoutCancel(ctx), d, l)
}

// chained is l sealed onto last, the chain's last whole line or nil, as
// the line a Book records.
func chained(last []byte, l Line) ([]byte, error) {
	l.Seq, l.PrevHash = 1, Genesis
	var head Line
	if last != nil && json.Unmarshal(last, &head) == nil && head.Hash != "" && head.Seq > 0 {
		l.Seq, l.PrevHash = head.Seq+1, head.Hash
	}
	s, err := Seal(l.PrevHash, l)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	if len(b) > MaxLine {
		return nil, fmt.Errorf("a run log line of %d bytes, more than %d", len(b), MaxLine)
	}
	return b, nil
}
