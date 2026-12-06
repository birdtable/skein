package socket

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// callerKey keys the caller's principal in a call's context.
type callerKey struct{}

// caller puts the account that made c in the context of its calls, read
// before a byte of c is. A caller whose account can't be read is closed
// there, and its calls carry none, so guard answers them with a refusal
// should one be read.
func (s *Socket) caller(ctx context.Context, c net.Conn) context.Context {
	who, err := s.peer(c)
	if err == nil && who.ID != "" {
		return context.WithValue(ctx, callerKey{}, who)
	}
	if err == nil {
		err = errors.New("the caller's account is no account")
	}
	if s.refused != nil {
		s.refused(fmt.Errorf("a caller on the approvals socket was refused: %w", err))
	}
	_ = c.Close() //nolint:errcheck // a refused caller's connection: nothing of it was read
	return ctx
}

// Caller is the account that made the call ctx is of, as the kernel
// recorded it, and false where none was read.
func Caller(ctx context.Context) (spec.Principal, bool) {
	p, ok := ctx.Value(callerKey{}).(spec.Principal)
	return p, ok && p.ID != ""
}

// guard answers a call whose caller was not read with a refusal, never the
// handler: gate closes such a caller first, and this holds where it didn't.
func guard(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := Caller(r.Context()); !ok {
			http.Error(w, "who called can't be read, so nothing was done", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}
