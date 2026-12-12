package door

import (
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// maxContexts is the most an ask of the contexts may carry: a fleet's
// agents, each naming the sessions every other holds, so it grows as the
// square of the roster and a fleet of forty passes maxBody.
const maxContexts = 16 << 20

// contextsRoute answers a POST of the agents' contexts, read from their
// transcripts through the wired reader, a list even where it has none. It
// reads no database, so a fleet with none, owned or not, still answers;
// with no reader wired the read is refused, which the asker says unread.
func contextsRoute(mux *http.ServeMux) {
	mux.HandleFunc("POST "+spec.EngineContextsPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.ContextsAsk
		if !readUpTo(w, r, maxContexts, &m, &m.Contract) {
			return
		}
		rd, err := spec.WiredTranscripts()
		if err != nil {
			refused(w, err)
			return
		}
		got := make([]spec.ContextReading, 0, len(m.Agents))
		for _, a := range m.Agents {
			got = append(got, rd.ContextOf(m.Homes, a, m.At))
		}
		answer(w, http.StatusOK, spec.EngineContextRows{Contract: spec.DoorVersion, Contexts: got})
	})
}
