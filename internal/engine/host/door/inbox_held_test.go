package door

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// notesRows is a fleet's rows that keep an inbox: the notes it holds, each
// read counted.
type notesRows struct {
	Rows
	mu    sync.Mutex
	notes []spec.HeldNote
	reads int
	moved chan spec.Moved // told each note let go, as the fleet's writer tells the stream
}

// count is how many times the notes were read.
func (n *notesRows) count() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.reads
}

func (n *notesRows) HoldNote(context.Context, spec.HeldNote) error { return nil }
func (n *notesRows) HeldNotes(context.Context, string, string, string) ([]spec.HeldNote, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.reads++
	return append([]spec.HeldNote(nil), n.notes...), nil
}
func (n *notesRows) HandNotes(context.Context, string, string, string, []string, time.Time) error {
	return nil
}
func (n *notesRows) DropNotes(context.Context, string, string, string, spec.LetGo) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.notes = nil
	if n.moved != nil {
		n.moved <- spec.Moved{Project: "acme", Table: spec.MovedInbox}
	}
	return nil
}

// inboxKeeper hands every fleet the one inbox, and its stream of commits is
// moved.
type inboxKeeper struct {
	*keeper
	rows  *notesRows
	moved chan spec.Moved
}

func (k inboxKeeper) Follow(context.Context, spec.StreamCursor) (<-chan spec.Moved, error) {
	return k.moved, nil
}

func (k inboxKeeper) Ledger(context.Context, string, bool) (Rows, error) { return k.rows, nil }

// A read of an agent's held notes that asks to wait (wait) is held open
// while a note waits, answers the moment the note is let go, and is one read
// of the table, not one every 100 ms; a read that asks
// nothing answers at once with the note still there.
//
// What it costs when this fails: skein agent send asks the Engine every 100 ms
// while it waits, which is most of the door's calls on a quiet machine.
func TestAHeldReadOfTheInboxAnswersWhenTheNoteIsLetGo(t *testing.T) {
	t.Parallel()
	moved := make(chan spec.Moved, 4)
	rows := &notesRows{notes: []spec.HeldNote{{Agent: "builder-2"}}, moved: moved}
	h := Handler(inboxKeeper{keeper: &keeper{}, rows: rows, moved: moved})
	c := strconv.Itoa(spec.DoorVersion)
	ask := `{"contract":` + c + `,"project":"acme","machine":"box","agent":"builder-2"`
	if code, body := call(t, h, http.MethodPost, InboxHeldPath, ask+`}`); code != http.StatusOK || !strings.Contains(body, `"notes":[{`) {
		t.Fatalf("a read with no wait: %d %s, want the note at once", code, body)
	}
	done := make(chan string)
	go func() {
		_, body := call(t, h, http.MethodPost, InboxHeldPath+"?wait=30s", ask+`}`)
		done <- body
	}()
	select {
	case body := <-done:
		t.Fatalf("a held read answered with the note still held: %s", body)
	case <-time.After(300 * time.Millisecond):
	}
	if during := rows.count(); during > 2 { // the read before it and its own
		t.Errorf("a read held 300 ms read the table %d times, want once", during-1)
	}
	if code, _ := call(t, h, http.MethodPost, InboxDropPath, ask+`,"ids":["n"]}`); code != http.StatusOK {
		t.Fatalf("the drop: %d", code)
	}
	select {
	case body := <-done:
		if !strings.Contains(body, `"notes":[]`) {
			t.Errorf("the held read answered %s, want no notes", body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the held read did not answer after the note was let go")
	}
}

// A hook's read of an agent's held notes carries no ?wait and a 2 s budget
// (R9): with the note still held it answers at once, and a read that does
// ask a long wait under a shorter budget gives up with its budget, never
// holding the caller past it.
//
// What it costs when this fails: a hook's own call is held for as long as
// a note waits, and the session it runs for stalls on it.
func TestAHooksReadOfTheInboxIsNeverHeldPastItsBudget(t *testing.T) {
	t.Parallel()
	rows := &notesRows{notes: []spec.HeldNote{{Agent: "builder-2"}}}
	h := Handler(inboxKeeper{keeper: &keeper{}, rows: rows})
	ask := `{"contract":` + strconv.Itoa(spec.DoorVersion) + `,"project":"acme","machine":"box","agent":"builder-2"}`
	read := func(path string, budget time.Duration) time.Duration {
		ctx, cancel := context.WithTimeout(t.Context(), budget)
		defer cancel()
		start := time.Now()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodPost, "http://engine"+path, strings.NewReader(ask)))
		return time.Since(start)
	}
	if took := read(InboxHeldPath, 2*time.Second); took > 500*time.Millisecond {
		t.Errorf("a read with no wait took %v with the note held, want at once", took)
	}
	if took := read(InboxHeldPath+"?wait=30s", 300*time.Millisecond); took > 1500*time.Millisecond {
		t.Errorf("a read asking 30 s under a 300 ms budget took %v, want its budget", took)
	}
}

// A held read of the inbox sleeps until its fleet's inbox moves: it reads
// the table once however long the note waits, another fleet's or table's
// commit wakes it to nothing, a note let go by any path, the door's or not,
// answers it at once, and one never let go is read once more as the wait
// ends.
//
// What it costs when this fails: every send that waits reads the fleet's
// database each second, or a note withdrawn inside the engine leaves its
// sender waiting the wait out.
func TestAHeldReadOfTheInboxSleepsUntilTheInboxMoves(t *testing.T) {
	t.Parallel()
	ask := `{"contract":` + strconv.Itoa(spec.DoorVersion) + `,"project":"acme","machine":"box","agent":"builder-2"}`
	for name, tc := range map[string]struct {
		letGo bool
		after time.Duration
		notes string
	}{
		"let go inside the engine": {true, 15 * time.Second, `"notes":[]`},
		"never let go":             {false, 20 * time.Second, `"notes":[{`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				moved := make(chan spec.Moved, 4)
				rows := &notesRows{notes: []spec.HeldNote{{Agent: "builder-2"}}, moved: moved}
				h := Handler(inboxKeeper{keeper: &keeper{}, rows: rows, moved: moved})
				start := time.Now()
				var body string
				var took time.Duration
				done := make(chan struct{})
				go func() {
					defer close(done)
					_, body = call(t, h, http.MethodPost, InboxHeldPath+"?wait=20s", ask)
					took = time.Since(start)
				}()
				time.Sleep(10 * time.Second) //nolint:forbidigo // the synctest bubble's clock: no real time passes
				moved <- spec.Moved{Project: "tidy", Table: spec.MovedInbox}
				synctest.Wait()
				moved <- spec.Moved{Project: "acme", Table: spec.MovedEvents}
				time.Sleep(5 * time.Second) //nolint:forbidigo // the synctest bubble's clock: no real time passes
				if n := rows.count(); n != 1 {
					t.Errorf("held 15 s, it read the table %d times, want once", n)
				}
				if tc.letGo {
					if err := rows.DropNotes(t.Context(), "", "", "", spec.LetGo{}); err != nil {
						t.Error(err)
					}
				}
				<-done
				if took != tc.after || !strings.Contains(body, tc.notes) || rows.count() != 2 {
					t.Errorf("answered %s after %s and %d reads, want %s after %s and 2", body, took, rows.count(), tc.notes, tc.after)
				}
			})
		})
	}
}
