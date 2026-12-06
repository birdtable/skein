package watch

import (
	"path/filepath"
	"time"
)

// A failed notice waits retryFirst before it is sent again, twice as long
// after each further failure, and never more than retryMost.
const (
	retryFirst = time.Minute
	retryMost  = 30 * time.Minute
)

// A retry is one notice that failed: how often, and when it is due again.
type retry struct {
	Failed int       `json:"failed"`
	Next   time.Time `json:"next"`
}

// retries are the failed notices by their ledger mark, kept beside the
// ledger.
type retries map[string]retry

func (r retries) waiting(mark string, now time.Time) bool { return now.Before(r[mark].Next) }

func (r retries) fail(mark string, now time.Time) {
	n := r[mark].Failed
	wait := retryFirst
	for range n {
		wait = min(wait*2, retryMost)
	}
	r[mark] = retry{Failed: n + 1, Next: now.Add(wait)}
}

// open drops the marks no finding of this round holds.
func (r retries) open(findings []Finding) {
	marks := map[string]bool{}
	for _, f := range findings {
		marks[f.Key()+"|operator"] = true
		for _, to := range f.told() {
			marks[f.Key()+f.mark(to)] = true
		}
	}
	for k := range r {
		if !marks[k] {
			delete(r, k)
		}
	}
}

func retriesPath(ledger string) string {
	return filepath.Join(filepath.Dir(ledger), "notify-retry.json")
}

func readRetries(path string) retries {
	r := retries{}
	readState(path, &r)
	if r == nil {
		return retries{} // a null file is an empty one: an early retry, never none
	}
	return r
}

func writeRetries(path string, r retries) error { return writeState(path, r) }
