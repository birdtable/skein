package hooks

import (
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/marks"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// says is a runtime's stand-down words.
type says struct{}

func (says) StandDownWords() string     { return "stand down now" }
func (says) StandDownBlock() spec.Reply { return spec.Reply{StopBlock: "stand down now"} }

// A stand-down request is told once per nonce, by the wake or by the Stop's
// block, never both: the first to tell it records the delivery, and the
// other then tells nothing. A wake carries the words and who asked, exit 2;
// a second wake for the same request is the zero Reply. A wake cut off
// before its write is never acked, so the request stays to be told by the
// next wake.
//
// What it costs when this fails: a session is told to stand down twice, by
// its wake and again at its next stop, and a stop already refused over
// unsaved work reads the second telling as a new ask (B-117).
func TestAStandDownIsToldOnce(t *testing.T) {
	t.Parallel()
	dirs := paths.Dirs{State: isolate.TempDir(t)}
	for _, row := range []struct {
		name, agent string
		stopFirst   bool
		cutOff      bool // the first wake's write fails, so it is not acked
	}{
		{"the wake tells, the stop does not", "builder-2", false, false},
		{"the stop tells, the wake does not", "builder-3", true, false},
		{"a cut-off wake leaves it to be told again", "builder-4", false, true},
	} {
		e := Env{Project: "acme", Agent: row.agent}
		in := spec.Event{Session: "s-1"}
		var told []string
		sd := StandDown{Dirs: dirs, Says: says{}, Told: func(_ spec.Event, d map[string]any) { told = append(told, d["via"].(string)) }}
		r, err := marks.Ask(t.Context(), dirs, "acme", row.agent, marks.Request{Session: "s-1", By: "hub", Asked: time.Date(2026, 12, 6, 7, 30, 0, 0, time.UTC)})
		if err != nil {
			t.Fatal(err)
		}
		tells := 0
		stop := func() {
			if _, ok := TellAtStop(dirs, e, "s-1"); ok {
				tells++
			}
		}
		wake := func(written bool) {
			w := Wake(e, in, []Watcher{sd})
			if w.Reply.Exit == 0 {
				return
			}
			if w.Reply.Exit != WakeExit || !strings.Contains(w.Reply.Wake, "stand down now\nskein: asked by hub at 2026-12-06 07:30Z (request "+r.Nonce+").") {
				t.Errorf("%s: the wake %+v", row.name, w.Reply)
			}
			if written {
				w.Ack(e)
				tells++
			}
		}
		if row.stopFirst {
			stop()
		}
		wake(!row.cutOff)
		wake(true)
		stop()
		if tells != 1 {
			t.Errorf("%s: told %d times, want once", row.name, tells)
		}
		if want, ok := map[string]int{"builder-2": 1, "builder-3": 0}[row.agent]; ok && len(told) != want {
			t.Errorf("%s: the wake recorded %d tellings %v, want %d", row.name, len(told), told, want)
		}
		if !marks.Delivered(dirs, "acme", row.agent, r) {
			t.Errorf("%s: not marked delivered", row.name)
		}
	}
}
