package hooks

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// refusing is a transcript reader whose transcript ends as last says.
type refusing struct {
	spec.TranscriptReader
	last func() (spec.RefusedCall, bool, error)
}

func (refusing) ReadTail(string, bool) (spec.TranscriptTail, error) {
	return spec.TranscriptTail{}, nil
}

func (r refusing) LastRefusal(string) (spec.RefusedCall, bool, error) { return r.last() }

// A Stop whose turn ended on a refused call says the tool, the rule and the
// time under "refused". One that did not, or whose transcript cannot be read,
// is written without the key, and Record returns no error (R9).
//
// What it costs when this fails: nobody learns that a seat stopped on a
// refused call, or a Stop is lost because its transcript could not be read.
func TestStopSaysARefusedLastCall(t *testing.T) { //nolint:paralleltest // serial: it wires the build's transcript reader, which spec holds for the process
	at := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	call := spec.RefusedCall{Tool: "Bash", Rule: "acme-rule", At: at}
	for _, c := range []struct { //nolint:paralleltest // serial: each case wires the build's transcript reader in turn
		name string
		last func() (spec.RefusedCall, bool, error)
		want any
	}{
		{"refused", func() (spec.RefusedCall, bool, error) { return call, true, nil },
			map[string]any{"tool": "Bash", "rule": "acme-rule", "at": at}},
		{"not refused", func() (spec.RefusedCall, bool, error) { return spec.RefusedCall{}, false, nil }, nil},
		{"unread", func() (spec.RefusedCall, bool, error) { return call, true, errors.New("unread") }, nil},
		{"a reader that panics", func() (spec.RefusedCall, bool, error) { panic("a read that panics") }, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			defer spec.RegisterTranscripts(refusing{last: c.last})()
			l, err := stopLine(t, "transcript.jsonl")
			if err != nil {
				t.Errorf("Record returned %v: a hook that only records exits 0", err)
			}
			if got := l.Data[refusedKey]; !reflect.DeepEqual(got, c.want) {
				t.Errorf("the Stop line's refused is %#v, want %#v", got, c.want)
			}
		})
	}
}
