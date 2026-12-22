package door

// What the door's callers ask of it: each route's calls by the command that
// made them, over the last minute and since the Engine started, and the
// Go memory its workers say of themselves. The engine-run answer carries
// both (ownrun.go).

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// maxAskers bounds the askers one route is told apart by; the rest are
// "other", so a caller that names itself afresh each call fills no memory.
const maxAskers = 32

// unnamed is the asker of a call that names none.
const unnamed = "unnamed"

// window is how far back CallsMinute counts.
const window = time.Minute

// stat is one route's calls by one asker: the counts of the last minute in
// one bucket a second, and the totals since the start.
type stat struct {
	calls    int
	total    time.Duration
	max      time.Duration
	recent   [60]int
	recentAt [60]int64
	took     [sampleKept]time.Duration // the last sampleKept calls' times, a ring
}

// sampleKept is how many of a route's latest calls' times each asker keeps,
// for the p99 of a route.
const sampleKept = 256

// routeStats is every route's and asker's stat, and each worker's memory.
type routeStats struct {
	now     func() time.Time
	mu      sync.Mutex
	by      map[[2]string]*stat
	askers  map[string]map[string]bool
	workers map[int]spec.EngineWorkerMemory
}

func newRouteStats(now func() time.Time) *routeStats {
	return &routeStats{now: now, by: map[[2]string]*stat{}, askers: map[string]map[string]bool{}, workers: map[int]spec.EngineWorkerMemory{}}
}

// middleware times each call of next and counts it under the route that
// answered it and the asker's name.
func (s *routeStats) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := s.now()
		name := asker(r.Header.Get(spec.EngineAskerHeader))
		asked := r.WithContext(WithAsker(r.Context(), name)) // the mux names the route on the request it is given
		next.ServeHTTP(w, asked)
		route := asked.Pattern
		if route == "" {
			return // no route answered: the mux's own refusal is no route's
		}
		s.add(route, name, s.now().Sub(start))
	})
}

// asker is the name a call gives itself: a few short words of lower-case
// letters, digits, hyphens and dots, "unnamed" where there is none or it
// holds anything else.
func asker(name string) string {
	var words []string
	for w := range strings.FieldsSeq(name) {
		if len(words) == 4 || len(w) > 24 || !plain(w) {
			return unnamed // text that is no command's words is not kept
		}
		words = append(words, w)
	}
	if len(words) == 0 {
		return unnamed
	}
	return strings.Join(words, " ")
}

// plain is whether w is lower-case letters, digits, hyphens and dots.
func plain(w string) bool {
	for _, c := range w {
		if c < 'a' || c > 'z' {
			if c < '0' || c > '9' {
				if c != '-' && c != '.' {
					return false
				}
			}
		}
	}
	return w != ""
}

// add counts one call.
func (s *routeStats) add(route, who string, took time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	known := s.askers[route]
	if known == nil {
		known = map[string]bool{}
		s.askers[route] = known
	}
	if !known[who] {
		if len(known) >= maxAskers {
			who = "other"
		}
		known[who] = true
	}
	k := [2]string{route, who}
	st := s.by[k]
	if st == nil {
		st = &stat{}
		s.by[k] = st
	}
	st.calls++
	st.total += took
	st.max = max(st.max, took)
	st.took[(st.calls-1)%sampleKept] = took
	sec := s.now().Unix()
	i := int(sec % int64(len(st.recent)))
	if st.recentAt[i] != sec {
		st.recent[i], st.recentAt[i] = 0, sec
	}
	st.recent[i]++
}

// snapshot is every route's stat, the busiest of the last minute first.
func (s *routeStats) snapshot() []spec.EngineRoute {
	s.mu.Lock()
	defer s.mu.Unlock()
	since := s.now().Add(-window).Unix()
	out := make([]spec.EngineRoute, 0, len(s.by))
	for k, st := range s.by {
		latest := slices.Clone(st.took[:min(st.calls, sampleKept)])
		slices.Sort(latest)
		r := spec.EngineRoute{Route: k[0], Asker: k[1], Calls: st.calls,
			MeanMS: ms(st.total) / float64(st.calls), MaxMS: ms(st.max),
			P50MS: ms(quantile(latest, 50)), P99MS: ms(quantile(latest, 99))}
		for i, at := range st.recentAt {
			if at > since {
				r.CallsMinute += st.recent[i]
			}
		}
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b spec.EngineRoute) int {
		switch {
		case a.CallsMinute != b.CallsMinute:
			return b.CallsMinute - a.CallsMinute
		case a.Calls != b.Calls:
			return b.Calls - a.Calls
		case a.Route != b.Route:
			return strings.Compare(a.Route, b.Route)
		}
		return strings.Compare(a.Asker, b.Asker)
	})
	return out
}

// ms is d in milliseconds.
func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// tell keeps what a worker said of its memory, the newest for its pid.
func (s *routeStats) tell(m spec.EngineWorkerMemory) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.workers[m.PID] = m
}

// told is what the process pid said of its Go memory, if it did.
func (s *routeStats) told(pid int) (spec.EngineWorkerMemory, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.workers[pid]
	return m, ok
}

// lastRound is the newest round a worker of fleet told, false for none.
func (s *routeStats) lastRound(fleet string) (last spec.EngineRound, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.workers {
		if n := len(m.Rounds); m.Fleet == fleet && n > 0 && (!ok || m.Rounds[n-1].At.After(last.At)) {
			last, ok = m.Rounds[n-1], true
		}
	}
	return last, ok
}

// WorkerAsker is the name the Engine's own worker gives itself.
const WorkerAsker = "skein engine worker"

type askerKey struct{}

// AskerFrom is the asker's name the call carrying ctx gave itself, "" for a
// ctx no call made.
func AskerFrom(ctx context.Context) string {
	if name, ok := ctx.Value(askerKey{}).(string); ok {
		return name
	}
	return ""
}

// WithAsker is ctx as a call by the asker name makes it.
func WithAsker(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, askerKey{}, name)
}

// p99 is the 99th percentile of the latest calls' times, in whole
// milliseconds, of the route whose pattern is "POST path" over every asker,
// and whether the door holds a call of it.
func (s *routeStats) p99(path string) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var took []time.Duration
	for k, st := range s.by {
		if k[0] == path || strings.HasSuffix(k[0], " "+path) {
			took = append(took, st.took[:min(st.calls, sampleKept)]...)
		}
	}
	if len(took) == 0 {
		return 0, false
	}
	slices.Sort(took)
	return int(quantile(took, 99).Milliseconds()), true
}

// quantile is the pct-th percentile of sorted, by rank (the smallest time
// at least pct percent of the calls took no longer than), 0 for none.
func quantile(sorted []time.Duration, pct int) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[(len(sorted)*pct+99)/100-1]
}
