package socket_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/database/socket"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Where the system names the process at the other end, the grant is asked of
// that one, whatever the request says, and a connection it named none for
// writes nothing. Where the system names none, the request's word is taken.
//
// What it costs when this fails: a program says it is the Engine and writes
// skein's rows.
func TestTheWriterIsTheProcessTheSystemNames(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		ctx  context.Context
		want int // 0: the grant is not asked
	}{
		"named":             {ctx: socket.WithPeer(t.Context(), 77), want: 77},
		"named none":        {ctx: socket.WithPeer(t.Context(), 0)},
		"a system unnaming": {ctx: t.Context(), want: 123},
	} {
		asked := 0
		h := socket.Writes(
			func(http.ResponseWriter, *http.Request, string) (any, bool) { return nil, true },
			func(_ context.Context, _ string, _ any, pid int) error {
				asked = pid
				return spec.ErrNotWriter
			})
		body := `{"name":"` + spec.DatabaseWrites()[0] + `","run":"a run","number":1}`
		r := httptest.NewRequestWithContext(c.ctx, http.MethodPost, spec.DatabaseWritePath+"machine", strings.NewReader(body))
		r.Header.Set(spec.DatabaseWriterHeader, "123")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if asked != c.want || !strings.Contains(w.Body.String(), spec.ErrNotWriter.Error()) {
			t.Errorf("%s: the grant was asked of %d, want %d, and the answer is %s", name, asked, c.want, w.Body)
		}
	}
}

// slow is a database whose write is not over when its time is.
type slow struct{}

func (slow) DoneQueued(ctx context.Context, _, _ string) error {
	<-ctx.Done()
	return ctx.Err()
}

// A write not over when its time is up is one to send again, not one refused:
// it waits its turn still, and may be stored after the answer.
//
// What it costs when this fails: the Engine drops the write as refused, so a
// row is lost where it was not stored, and a call is refused whose decision
// says it was let through where it was.
func TestAWriteOutOfTimeIsSentAgain(t *testing.T) {
	t.Parallel()
	h := socket.Writes(
		func(http.ResponseWriter, *http.Request, string) (any, bool) { return slow{}, true },
		func(context.Context, string, any, int) error { return nil })
	ctx, cancel := context.WithTimeout(socket.WithPeer(t.Context(), 77), 10*time.Millisecond)
	defer cancel()
	body := `{"name":"DoneQueued","version":` + strconv.Itoa(spec.DatabaseMessagesVersion) + `,"args":["acme","builder-2"],"run":"a run","number":1}`
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodPost, spec.DatabaseWritePath+"fleet-acme", strings.NewReader(body)))
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "send it again") {
		t.Errorf("it is answered %d, %s, want that it is sent again", w.Code, w.Body)
	}
}

// notOpen is a database that fails as it says.
type notOpen struct{ err error }

func (d notOpen) DoneQueued(context.Context, string, string) error { return d.err }

// A write that met a database whose file is not open is one to send again,
// not one refused.
//
// What it costs when this fails: the Engine drops the write as refused, and a
// row is lost for an opening that failed once.
func TestAWriteThatMetAFileNotOpenIsSentAgain(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		err  error
		code int
	}{
		{fmt.Errorf("queue: %w: the disk does not answer", spec.ErrNotReopened), http.StatusServiceUnavailable},
		{fmt.Errorf("queue: %w", spec.ErrNotClosed), http.StatusServiceUnavailable},
		{spec.ErrRefusedRow, http.StatusOK},
	} {
		h := socket.Writes(
			func(http.ResponseWriter, *http.Request, string) (any, bool) { return notOpen{c.err}, true },
			func(context.Context, string, any, int) error { return nil })
		body := `{"name":"DoneQueued","version":` + strconv.Itoa(spec.DatabaseMessagesVersion) + `,"args":["acme","builder-2"],"run":"a run","number":1}`
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(socket.WithPeer(t.Context(), 77), http.MethodPost, spec.DatabaseWritePath+"fleet-acme", strings.NewReader(body)))
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.err.Error()) {
			t.Errorf("%v: it is answered %d, %s, want %d and why", c.err, w.Code, w.Body, c.code)
		}
	}
}
