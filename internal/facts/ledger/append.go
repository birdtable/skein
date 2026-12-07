package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	fwrite "github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// FileName is the log, in the state folder.
const FileName = "runs.jsonl"

// Path is the log's path: <state>/runs.jsonl, under d's state folder.
func Path(d paths.Dirs) (string, error) {
	if d.State == "" {
		return "", errNoState
	}
	return filepath.Join(d.State, FileName), nil
}

var errNoState = errors.New("skein's state folder is not known")

// MaxLine is the longest line kept: a reason is a sentence.
const MaxLine = 8 << 10

// appendWait is how long Append waits for another process's append to the
// log before its line is dropped and the error returned: a hook's whole
// budget is a few seconds (R9).
const appendWait = 2 * time.Second

// Append records l in the wired Book. File, the Book that is the log,
// chains l onto the log's last line and writes it at the end, in one
// write, through go-files' write.AppendAfter: under Append's own hold
// across processes it reads the log's last whole line back from its end,
// so two skeins never take the same head, and a torn last line is ended
// first and never chained to. l's seq is the head's plus one and its
// prev_hash the head's hash, sealed by Seal (12.7). A log whose last whole
// line carries no hash, a schema 1 line or one an older skein wrote, or
// that holds none, starts the chain again: seq 1 onto Genesis. The log is
// never moved aside (Unbounded), as a move would break the chain, and a
// line longer than MaxLine is refused and nothing is written.
//
// Append is AppendContext for a caller with no context in hand.
func Append(d paths.Dirs, l Line) error {
	return AppendContext(context.Background(), d, l) //nolint:forbidigo // go.concurrency.1: bounded by appendWait; the callers of Append hand in no context
}

// AppendContext is Append bounded by ctx: a ctx done before the line is
// written writes nothing and returns its error. It checks the line's kind,
// gives it its schema and its time, and adds it to the wired Book.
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
	return b.Add(ctx, d, l)
}

// File is the Book that is runs.jsonl in the state folder.
type File struct{}

// Add chains l onto the file's last line and writes it, waiting up to
// appendWait for another process's append. go-files' AppendAfter reads ctx
// only while it waits for the hold, so it is read again under the hold
// before the line is sealed.
func (File) Add(ctx context.Context, d paths.Dirs, l Line) error {
	if _, err := Path(d); err != nil {
		return err
	}
	if err := os.MkdirAll(d.State, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(d.State)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck // a root opened to append through
	ctx, cancel := context.WithTimeout(ctx, appendWait)
	defer cancel()
	return fwrite.AppendAfter(ctx, root, FileName, func(last []byte) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return chained(last, l)
	}, 0, fwrite.Unbounded())
}

// chained is l sealed onto last, the log's last whole line or nil, as the
// line Append writes.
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
