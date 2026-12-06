package read

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// A Trace is how long a request spent on each source it read (#244): the
// session records, the process table, cswap's accounts, the transcripts,
// the index and git. A source read for several projects, or several times,
// is its times added, so a number is the work done and not the wall clock.
// It rides the request's context and the server says it in Server-Timing, a
// header, so the contract's shapes and the page are untouched.
type Trace struct {
	mu    sync.Mutex
	spans map[string]time.Duration
}

type traceKey struct{}

// WithTrace is ctx with t on it, for the reads under it to add to.
func WithTrace(ctx context.Context, t *Trace) context.Context {
	return context.WithValue(ctx, traceKey{}, t)
}

// span starts timing source for ctx's trace, and the func it returns ends
// it. A context with no trace costs a nil check.
func span(ctx context.Context, source string) func() {
	t, _ := ctx.Value(traceKey{}).(*Trace)
	if t == nil {
		return func() {}
	}
	start := time.Now()
	return func() { t.add(source, time.Since(start)) }
}

func (t *Trace) add(source string, d time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.spans == nil {
		t.spans = map[string]time.Duration{}
	}
	t.spans[source] += d
}

// Header is the trace as a Server-Timing value, a source to a metric in
// milliseconds, longest first: `transcripts;dur=4120.5, git;dur=212.0`.
// "" when nothing was timed.
func (t *Trace) Header() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	names := make([]string, 0, len(t.spans))
	for n := range t.spans {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if t.spans[names[i]] != t.spans[names[j]] {
			return t.spans[names[i]] > t.spans[names[j]]
		}
		return names[i] < names[j]
	})
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = fmt.Sprintf("%s;dur=%.1f", n, float64(t.spans[n])/float64(time.Millisecond))
	}
	return strings.Join(parts, ", ")
}
