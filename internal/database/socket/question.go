package socket

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/birdtable/skein/internal/database/queries"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Asked gives the databases a shared question is read from.
type Asked func(ctx context.Context) (queries.Databases, error)

// Questions answers one shared question (database/queries). It writes nothing.
func Questions(asked Asked) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q spec.Question
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMessage)).Decode(&q); err != nil {
			say(w, http.StatusBadRequest, spec.DatabaseProgramRefusal{Error: fmt.Sprintf("this question can't be read: %v", err)})
			return
		}
		db, err := asked(r.Context())
		if err != nil {
			say(w, http.StatusServiceUnavailable, spec.DatabaseProgramRefusal{Error: err.Error()})
			return
		}
		a, err := queries.Answered(r.Context(), db, q)
		if err != nil {
			a = spec.QuestionAnswer{Refused: strings.ToValidUTF8(err.Error(), "?"), Unknown: errors.Is(err, spec.ErrUnknownName)}
		}
		say(w, http.StatusOK, a)
	})
}
