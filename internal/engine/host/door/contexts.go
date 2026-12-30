package door

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// maxContexts is the most an ask of the contexts may carry: a fleet's
// agents, each naming the sessions every other holds, so it grows as the
// square of the roster and a fleet of forty passes maxBody.
const maxContexts = 16 << 20

// contextsWithin is how long one ask of the contexts is read for: under the
// 2 s its askers wait (statusread.EngineDeadline), past which they have none
// of them. contextsAtOnce is how many transcripts of it are read side by side.
var contextsWithin = 1500 * time.Millisecond //nolint:gochecknoglobals // a test's bound

const contextsAtOnce = 4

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
		answer(w, http.StatusOK, spec.EngineContextRows{Contract: spec.DoorVersion, Contexts: contextsOf(r.Context(), rd, m)})
	})
}

// contextsOf is m's agents' contexts through rd, in m's order, within
// contextsWithin. An agent whose transcript is not read by then is unread,
// saying so, and costs no other agent its own. A read can't be ended: one
// left behind ends by itself, and begins no other.
func contextsOf(ctx context.Context, rd spec.TranscriptReader, m spec.ContextsAsk) []spec.ContextReading {
	within := contextsWithin
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	got := make([]spec.ContextReading, len(m.Agents))
	next := make(chan int, len(m.Agents))
	for i, a := range m.Agents {
		got[i] = contextUnread(a.Agent, "its transcript was not read within "+within.String())
		next <- i
	}
	close(next)
	var mu sync.Mutex // got, which a reader left behind still writes
	var readers sync.WaitGroup
	for range min(contextsAtOnce, len(m.Agents)) {
		readers.Go(func() {
			for i := range next {
				if ctx.Err() != nil {
					return
				}
				read := contextOf(rd, m, m.Agents[i])
				mu.Lock()
				got[i] = read
				mu.Unlock()
			}
		})
	}
	done := make(chan struct{})
	go func() { readers.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
	mu.Lock()
	defer mu.Unlock()
	return slices.Clone(got)
}

// contextOf is a's context through rd. A panic in it is a's own, unread, and
// not the Engine's end.
func contextOf(rd spec.TranscriptReader, m spec.ContextsAsk, a spec.ContextAsk) (got spec.ContextReading) {
	defer func() {
		if v := recover(); v != nil {
			got = contextUnread(a.Agent, fmt.Sprintf("the read of its transcript panicked: %v", v))
		}
	}()
	return rd.ContextOf(m.Homes, a, m.At)
}

// contextUnread is agent's reading where nothing of its transcript was read.
func contextUnread(agent, why string) spec.ContextReading {
	return spec.ContextReading{Agent: agent, Unread: why, ModeUnread: why, LastUnread: why}
}
