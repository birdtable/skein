package door

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// streamKeeper is inboxKeeper with a stream of commits, which the test
// writes to as a fleet's writer does.
type streamKeeper struct {
	inboxKeeper
	mu      sync.Mutex
	readers []chan spec.Moved
}

func (k *streamKeeper) Follow(context.Context, spec.StreamCursor) (<-chan spec.Moved, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	ch := make(chan spec.Moved, 8)
	k.readers = append(k.readers, ch)
	return ch, nil
}

// commit puts n in the inbox, where it names one, and tells every reader m.
func (k *streamKeeper) commit(n *spec.HeldNote, m spec.Moved) {
	if n != nil {
		k.rows.mu.Lock()
		k.rows.notes = append(k.rows.notes, *n)
		k.rows.mu.Unlock()
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, ch := range k.readers {
		ch <- m
	}
}

// stop ends every reader, as a stopping Engine does.
func (k *streamKeeper) stop() {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, ch := range k.readers {
		close(ch)
	}
}

func (k *streamKeeper) reads() int {
	k.rows.mu.Lock()
	defer k.rows.mu.Unlock()
	return k.rows.reads
}

// A read of an agent's inbox held for a note stays open while nothing comes,
// reading the table once, whatever else the fleet commits; it answers at
// once with a note for its agent, and not with a quiet one, nor one its
// caller has seen (After); a nudge of the inbox answers it with none.
//
// What it costs when this fails: the wait at an idle session's prompt asks
// the Engine over and over and keeps the fleet's database open, or a note
// waits for the session's next stop.
func TestAReadHeldForANoteIsOneReadUntilOneComes(t *testing.T) {
	t.Parallel()
	const agent = "builder-2"
	inbox := func(who string) spec.Moved { return spec.Moved{Project: "acme", Table: spec.MovedInbox, Agent: who} }
	head := `{"contract":` + strconv.Itoa(spec.DoorVersion) + `,"project":"acme","machine":"box","agent":"` + agent + `"`
	note := func(seq int64, quiet bool) *spec.HeldNote {
		return &spec.HeldNote{Agent: agent, ID: "send-" + strconv.FormatInt(seq, 10), Seq: seq, Quiet: quiet}
	}
	for name, c := range map[string]struct {
		wake func(t *testing.T, h http.Handler, k *streamKeeper)
		want string
	}{
		"a note": {func(_ *testing.T, _ http.Handler, k *streamKeeper) { k.commit(note(8, false), inbox(agent)) }, `"id":"send-8"`},
		"a nudge": {func(t *testing.T, h http.Handler, _ *streamKeeper) {
			t.Helper()
			if code, body := call(t, h, http.MethodPost, InboxHandPath, head+`,"at":"2026-12-22T08:00:00Z"}`); code != http.StatusOK {
				t.Errorf("the nudge: %d %s", code, body)
			}
		}, `"notes":[]`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				k := &streamKeeper{keeper: &keeper{}, rows: &notesRows{notes: []spec.HeldNote{*note(7, false)}}}
				h := Handler(k)
				done := make(chan string, 1)
				go func() {
					_, body := call(t, h, http.MethodPost, InboxHeldPath+"?until=note&wait=1h", head+`,"after":7}`)
					done <- body
				}()
				time.Sleep(10 * time.Minute) //nolint:forbidigo // the synctest bubble's clock: no real time passes
				k.commit(nil, spec.Moved{Project: "acme", Table: spec.MovedLedger, Agent: agent})
				k.commit(nil, inbox("builder-1"))
				time.Sleep(time.Second) //nolint:forbidigo // the synctest bubble's clock: no real time passes
				if n := k.reads(); n != 1 {
					t.Errorf("a read held 10 minutes with no note read the table %d times, want once", n)
				}
				k.commit(note(3, true), inbox(agent))
				time.Sleep(time.Second) //nolint:forbidigo // the synctest bubble's clock: no real time passes
				select {
				case body := <-done:
					t.Fatalf("the held read answered with no note to wake for: %s", body)
				default:
				}
				start := time.Now()
				c.wake(t, h, k)
				if body := <-done; !strings.Contains(body, c.want) {
					t.Errorf("the held read answered %s, want %s", body, c.want)
				}
				if took := time.Since(start); took != 0 { // the bubble's clock, which moves only while all in it wait
					t.Errorf("the held read answered %v after its wake, want at once", took)
				}
			})
		})
	}
}

// A read held for a note ends when its wait passes and when the Engine
// stops, and an Engine that follows no commits answers it at once.
//
// What it costs when this fails: a held read keeps a stopping Engine open
// for its whole grace, or hangs where nothing can wake it.
func TestAReadHeldForANoteEndsWithItsWaitAndItsEngine(t *testing.T) {
	t.Parallel()
	body := `{"contract":` + strconv.Itoa(spec.DoorVersion) + `,"project":"acme","machine":"box","agent":"builder-2"}`
	synctest.Test(t, func(t *testing.T) {
		held := func(h http.Handler, after time.Duration, then func()) time.Duration {
			start := time.Now()
			if then != nil {
				time.AfterFunc(after, then)
			}
			if code, got := call(t, h, http.MethodPost, InboxHeldPath+"?until=note&wait=1h", body); code != http.StatusOK || !strings.Contains(got, `"notes":[]`) {
				t.Errorf("the held read: %d %s, want no notes", code, got)
			}
			return time.Since(start)
		}
		k := &streamKeeper{keeper: &keeper{}, rows: &notesRows{}}
		if took := held(Handler(k), 0, nil); took != time.Hour {
			t.Errorf("a wait of 1h with no note took %v", took)
		}
		k = &streamKeeper{keeper: &keeper{}, rows: &notesRows{}}
		if took := held(Handler(k), time.Minute, k.stop); took != time.Minute {
			t.Errorf("a read held as its Engine stopped at 1m took %v", took)
		}
		if took := held(Handler(inboxKeeper{keeper: &keeper{}, rows: &notesRows{}}), 0, nil); took != 0 {
			t.Errorf("an Engine with no stream held the read %v, want an answer at once", took)
		}
	})
}
