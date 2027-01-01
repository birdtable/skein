package socket

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Grant is nil where the process pid may write to the database name, open
// as db, and spec.ErrNotWriter where it may not. Any other error is one to
// ask again.
type Grant func(ctx context.Context, name string, db any, pid int) error

type peerKey struct{}

// WithPeer is ctx for a connection on a system that names the process at its
// other end: pid, or 0 where it gave none.
func WithPeer(ctx context.Context, pid int) context.Context {
	return context.WithValue(ctx, peerKey{}, pid)
}

// WriterOf is the process that asks: the one the system named, and on a system
// that names none the one the request says it is, taken on its word.
func WriterOf(r *http.Request) (int, error) {
	if pid, ok := r.Context().Value(peerKey{}).(int); ok {
		if pid <= 0 {
			return 0, fmt.Errorf("%w: the system names no process for this connection", spec.ErrNotWriter)
		}
		return pid, nil
	}
	pid, err := strconv.Atoi(r.Header.Get(spec.DatabaseWriterHeader))
	if err != nil || pid <= 0 {
		return 0, fmt.Errorf("%w: the message does not say which process sends it", spec.ErrNotWriter)
	}
	return pid, nil
}

// Writes stores one message of the database its path names, from a process
// grant lets write, and answers once it is committed. A message that names
// no run and number is refused: sent twice, it would be stored twice. So is
// one that does not name the copy of the database that is open: it may have
// been stored in the one a restore replaced. No restore begins until the
// message is answered. One not over in its time is not refused, nor is one
// that met a database whose file is not open: it is to be sent again, which
// stores it once.
func Writes(open Open, grant Grant) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m spec.DatabaseMessage
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxWrite)).Decode(&m); err != nil {
			say(w, http.StatusBadRequest, spec.DatabaseProgramRefusal{Error: fmt.Sprintf("this message can't be read: %v", err)})
			return
		}
		switch {
		case !slices.Contains(spec.DatabaseWrites(), m.Name):
			refused(w, fmt.Sprintf("%q is no write of skein-database's socket", m.Name))
			return
		case m.Run == "" || m.Number == 0:
			refused(w, fmt.Sprintf("%s: the message has no run and number", m.Name))
			return
		}
		if db, ok := granted(w, r, r.PathValue(spec.DatabaseAskName), open, grant); ok {
			ctx, cancel := context.WithTimeout(r.Context(), questionWait)
			defer cancel()
			if name := copyName(db); m.Copy != name {
				say(w, http.StatusOK, spec.DatabaseAnswer{Copy: name, Refused: spec.RefusalOf(fmt.Errorf("%s: %w", m.Name, spec.ErrDatabaseReplaced))})
				return
			}
			a := message(ctx, db, m)
			// One out of time may still wait its turn, and be stored yet: to
			// refuse it would have its sender drop it.
			if a.Refused != nil && ctx.Err() != nil {
				say(w, http.StatusServiceUnavailable, spec.DatabaseProgramRefusal{
					Error: fmt.Sprintf("%s was not over in time and may be stored yet, so send it again: %v", m.Name, ctx.Err())})
				return
			}
			if fileNotOpen(a.Refused) {
				say(w, http.StatusServiceUnavailable, spec.DatabaseProgramRefusal{
					Kind: a.Refused.Kind, Error: fmt.Sprintf("%s is not stored yet, so send it again: %s", m.Name, a.Refused.Text)})
				return
			}
			say(w, http.StatusOK, a)
		}
	})
}

// fileNotOpen is whether r refuses a message for its database's file alone,
// which a later message finds open again: here, or in the next
// skein-database where this one's close never returned.
func fileNotOpen(r *spec.DatabaseRefusal) bool {
	return r != nil && (errors.Is(r, spec.ErrNotReopened) || errors.Is(r, spec.ErrNotClosed))
}

// Settled hands a DatabaseSettled to tell, from a process grant lets write to
// the machine's database.
func Settled(open Open, grant Grant, tell func(databases []string)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var said spec.DatabaseSettled
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMessage)).Decode(&said); err != nil {
			say(w, http.StatusBadRequest, spec.DatabaseProgramRefusal{Error: fmt.Sprintf("this word on the settings can't be read: %v", err)})
			return
		}
		if _, ok := granted(w, r, spec.MachineDatabaseName, open, grant); ok {
			tell(said.Databases)
			say(w, http.StatusOK, spec.DatabaseAnswer{})
		}
	})
}

// granted is the database name, open, where grant lets the process that asks
// write to it; where not, it has answered why.
func granted(w http.ResponseWriter, r *http.Request, name string, open Open, grant Grant) (any, bool) {
	pid, err := WriterOf(r)
	if err != nil {
		say(w, http.StatusOK, spec.DatabaseAnswer{Refused: spec.RefusalOf(err)})
		return nil, false
	}
	db, ok := open(w, r, name)
	if !ok {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), questionWait)
	defer cancel()
	if err := grant(ctx, name, db, pid); errors.Is(err, spec.ErrNotWriter) {
		say(w, http.StatusOK, spec.DatabaseAnswer{Refused: spec.RefusalOf(err)})
		return nil, false
	} else if err != nil {
		say(w, http.StatusServiceUnavailable, spec.DatabaseProgramRefusal{Error: err.Error()})
		return nil, false
	}
	return db, true
}

func refused(w http.ResponseWriter, why string) {
	say(w, http.StatusOK, spec.DatabaseAnswer{Refused: &spec.DatabaseRefusal{Text: why}})
}
