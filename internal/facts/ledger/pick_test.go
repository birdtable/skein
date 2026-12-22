package ledger

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A pick read through an Engine that picks nothing, an older one, is the
// whole read picked here: an old line, without a time, included.
//
// What it costs when this fails: a reader of a few lines answers otherwise
// than a reader of all of them, so a note is sent twice or a count is wrong.
func TestAPickOfAnEngineThatPicksNothingIsTheWholeReadPicked(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	f := &fakeEngine{chains: "a", lines: []Line{
		{Schema: Schema, Machine: "box", Seq: 1, Action: Sent, Reason: "timeless"},
		{Schema: Schema, Machine: "box", Seq: 2, At: at, Action: Sent, Reason: "early"},
		{Schema: Schema, Machine: "box", Seq: 3, At: at.Add(time.Hour), Action: Started, Reason: "late"},
	}}
	e, _ := engineBook(f)
	for name, c := range map[string]struct {
		pick spec.LedgerPick
		want string
	}{
		"nothing": {spec.LedgerPick{}, "timeless early late"},
		"since":   {spec.LedgerPick{Since: at}, "early late"},
		"actions": {spec.LedgerPick{Actions: []string{Sent}}, "timeless early"},
		"both":    {spec.LedgerPick{Since: at.Add(time.Minute), Actions: []string{Started}}, "late"},
	} {
		lines, bad, err := readPick(e, paths.Dirs{State: "state"}, "acme", c.pick)
		if err != nil || bad != 0 || reasonsOf(lines) != c.want {
			t.Errorf("%s: %q, %d bad, %v; want %q", name, reasonsOf(lines), bad, err, c.want)
		}
	}
}
