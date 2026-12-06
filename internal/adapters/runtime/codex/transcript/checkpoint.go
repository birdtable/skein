package transcript

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// CheckpointVersion is the checkpoint's own format: one written by another
// is not read, and the file is read again from its start.
const CheckpointVersion = 1

// A checkpoint is what a reader needs to go on from End and what the
// index's rows do not hold: the session, model and prompt the next lines
// fall under, the call count and running total a token_count is told
// against, and the tool calls whose output has not come. It holds no text
// Codex wrote, as the facts hold none: an open call is its ids, its time,
// its tool's name and the digest of its arguments.
type checkpoint struct {
	Version int
	End     int64
	C       continuation
}

// continuation is a reader's state between two lines.
type continuation struct {
	Session, Model, Prompt string
	Seq                    int64
	Total                  usage
	Open                   []fact.Action `json:",omitempty"` // oldest first
}

// continuation is rd's state after the line it read last.
func (rd *reader) continuation() continuation {
	c := continuation{Session: rd.session, Model: rd.model, Prompt: rd.prompt, Seq: rd.seq, Total: rd.total}
	for _, i := range rd.actions {
		c.Open = append(c.Open, rd.out.Facts.Actions[i])
	}
	for _, a := range rd.carried {
		c.Open = append(c.Open, a)
	}
	sort.Slice(c.Open, func(i, j int) bool { return c.Open[i].Offset < c.Open[j].Offset })
	return c
}

// Checkpoint is r's state and End, the offset Resume reads on from: the
// start of the first line r did not read whole, so a line still being
// written is read once, when it is done, and counted then. A state over
// fact.StateMax is fact.ErrState: the file is read again from its start.
func (r Rollout) Checkpoint() ([]byte, int64, error) {
	b, err := json.Marshal(checkpoint{Version: CheckpointVersion, End: r.End, C: r.next})
	if err != nil {
		return nil, 0, err
	}
	if len(b) > fact.StateMax {
		return nil, 0, fmt.Errorf("%w: the reader's state is %d bytes", fact.ErrState, len(b))
	}
	return b, r.End, nil
}

// Resume reads the rollout in r on from the offset a checkpoint names, in
// the state it holds: its facts are those of the lines from there, and an
// output whose call came before the offset ends that call, the action told
// again with its end, as a later fact of an action fills it. Offsets are
// the file's own. A state no Checkpoint wrote is an error, and the file is
// read from its start.
func Resume(r io.ReaderAt, state []byte) (Rollout, error) {
	var k checkpoint
	if err := json.Unmarshal(state, &k); err != nil {
		return Rollout{}, err
	}
	if k.Version != CheckpointVersion {
		return Rollout{}, errors.New("a checkpoint of another version")
	}
	if err := check(k); err != nil {
		return Rollout{}, err
	}
	c := k.C
	rd := &reader{actions: map[string]int{}, carried: map[string]fact.Action{},
		session: c.Session, model: c.Model, prompt: c.Prompt, seq: c.Seq, total: c.Total}
	for _, a := range c.Open {
		rd.carried[a.ID] = a
	}
	return rd.read(io.NewSectionReader(r, k.End, math.MaxInt64-k.End), k.End)
}

// check is whether k is one a reader could have written: a torn or
// foreign one is refused, never read on from.
func check(k checkpoint) error {
	bad := errors.New("a checkpoint no reader wrote")
	if k.End < 0 || k.C.Seq < 0 {
		return bad
	}
	ids := make(map[string]bool, len(k.C.Open))
	for _, a := range k.C.Open {
		if a.Offset < 0 || a.Offset >= k.End || a.ResultOffset != nil || ids[a.ID] {
			return bad
		}
		ids[a.ID] = true
	}
	return nil
}
