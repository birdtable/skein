package door

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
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
	return nil
}

// inboxKeeper hands every fleet the one inbox.
type inboxKeeper struct {
	*keeper
	rows *notesRows
}

func (k inboxKeeper) Ledger(context.Context, string, bool) (Rows, error) { return k.rows, nil }

// A read of an agent's held notes that asks to wait (wait) is held open
// while a note waits, answers the moment the note is let go, and is one read
// of the table and a few rechecks, not one every 100 ms; a read that asks
// nothing answers at once with the note still there.
//
// What it costs when this fails: skein send asks the Engine every 100 ms
// while it waits, which is most of the door's calls on a quiet machine.
func TestAHeldReadOfTheInboxAnswersWhenTheNoteIsLetGo(t *testing.T) {
	t.Parallel()
	rows := &notesRows{notes: []spec.HeldNote{{Agent: "builder-2"}}}
	h := Handler(inboxKeeper{keeper: &keeper{}, rows: rows})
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
	rows.mu.Lock()
	during := rows.reads
	rows.mu.Unlock()
	if during > 3 {
		t.Errorf("a read held 300 ms read the table %d times, want about 2", during)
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
