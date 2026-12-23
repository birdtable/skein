package retired

import (
	"crypto/sha256"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
)

// What a rule says under the 0.6 names depends on its text alone, and what a
// list misses on its rules alone, so each is worked out once in a process:
// every agent of a fleet is given the same lists, and the Engine reads them
// again at every tool call it guards.

const (
	// keptRules and keptLists are how many answers a kept holds before it
	// lets the older ones go: far past what the fleets of one machine write.
	keptRules = 4096
	keptLists = 256
)

var (
	keptDenied   = newKept[[]string](keptRules)   //nolint:gochecknoglobals // the process's answers, safe side by side
	keptWords    = newKept[[]string](keptRules)   //nolint:gochecknoglobals // as above
	keptReplaces = newKept[bool](keptRules)       //nolint:gochecknoglobals // as above
	keptMissing  = newKept[[][]string](keptLists) //nolint:gochecknoglobals // as above

	worked atomic.Int64 //nolint:gochecknoglobals // Worked's count
)

// Worked is how many answers this process has worked out and not found kept:
// a rule's, a pattern's or a list's.
func Worked() int64 { return worked.Load() }

// kept is a function's answers by their question. It holds the most it was
// asked last: once now has most of them it becomes old, and what stood in old
// and was not asked again since is let go.
type kept[V any] struct {
	mu       sync.Mutex
	most     int
	now, old map[string]func() V
}

func newKept[V any](most int) *kept[V] {
	return &kept[V]{most: most, now: map[string]func() V{}}
}

// of is work's answer to key. Those who ask for one key at once wait for the
// one that works it out, and another key's work holds nobody. The answer is
// every caller's: none may change it.
func (k *kept[V]) of(key string, work func() V) V {
	k.mu.Lock()
	answer, ok := k.now[key]
	if !ok {
		if answer, ok = k.old[key]; !ok {
			answer = sync.OnceValue(func() V {
				worked.Add(1)
				return work()
			})
		}
		if len(k.now) >= k.most {
			k.now, k.old = map[string]func() V{}, k.now
		}
		k.now[key] = answer
	}
	k.mu.Unlock()
	return answer()
}

// listKey is a list of rules as one key: a digest, since a list runs to many
// thousand characters, of each rule with its length, so no two lists that are
// cut in other places are one.
func listKey(rules ...string) string {
	h := sha256.New()
	for _, r := range rules {
		h.Write(strconv.AppendInt(nil, int64(len(r)), 10))
		h.Write([]byte{':'})
		h.Write([]byte(r))
	}
	return string(h.Sum(nil))
}

// cloned is lists as the caller's own.
func cloned(lists [][]string) [][]string {
	out := make([][]string, len(lists))
	for i, l := range lists {
		out[i] = slices.Clone(l)
	}
	return out
}
