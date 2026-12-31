// Package socket answers what is asked and written over skein-database's
// socket. The process listens, to this account alone, and hands each database in.
package socket

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/database/answer"
	"github.com/birdtable/skein/internal/kernel/spec"
)

const (
	maxMessage = 1 << 20
	// maxWrite is the most bytes of a message that writes. An event carries up
	// to 64 MiB of content, a third more as JSON, and the Engine's own door
	// takes the same of one.
	maxWrite = 96 << 20
	// questionWait is how long one question may run.
	questionWait = time.Minute
)

// An Open gives the database the request's ask names, open. Where it can't,
// it has answered the request itself and says false.
type Open func(w http.ResponseWriter, r *http.Request, name string) (db any, ok bool)

// Asks answers one question of the database its path names. A message that is
// no question is refused, in its answer: Asks writes nothing.
func Asks(open Open) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m spec.DatabaseMessage
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMessage)).Decode(&m); err != nil {
			say(w, http.StatusBadRequest, spec.DatabaseProgramRefusal{Error: fmt.Sprintf("this question can't be read: %v", err)})
			return
		}
		if !slices.Contains(spec.DatabaseReads(), m.Name) {
			say(w, http.StatusOK, spec.DatabaseAnswer{Refused: &spec.DatabaseRefusal{
				Text: fmt.Sprintf("%q is no question of skein-database's socket, which writes nothing", m.Name),
			}})
			return
		}
		db, ok := open(w, r, r.PathValue(spec.DatabaseAskName))
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), questionWait)
		defer cancel()
		say(w, http.StatusOK, message(ctx, db, m))
	})
}

// message is what m comes to on db, with the name of the copy db is.
func message(ctx context.Context, db any, m spec.DatabaseMessage) spec.DatabaseAnswer {
	a := answer.Message(ctx, db, m)
	a.Copy = copyName(db)
	return a
}

// copyName names the copy db is, "" for one that has no name.
func copyName(db any) string {
	if named, ok := db.(interface{ CopyName() string }); ok {
		return named.CopyName()
	}
	return ""
}

func say(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v) //nolint:errcheck // a caller that went away has no one left to tell
}
