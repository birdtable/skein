package engineclient

// The Engine's worker asks the same four reads of every agent on every
// round: a held inbox, a binding, a config, a transcript's held facts. Its
// rounds are a timer, not a wake, so a quiet fleet made a few hundred such
// calls a minute and nothing in them had changed. A worker's own answers are
// kept for memoTTL and dropped at once by any write this process makes; any
// other process (a hook, a command) is never answered from memory.

import (
	"os"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// memoTTL is how long a worker's read answers again without asking: the
// most a change another process makes waits to reach a round.
const memoTTL = 3 * time.Second

// workerAsker is askerName's word for the Engine's worker.
const workerAsker = "skein engine worker"

// memoRoutes are the reads a worker's rounds repeat.
var memoRoutes = map[string]bool{ //nolint:gochecknoglobals // a constant set
	spec.EngineInboxHeldPath:   true,
	spec.EngineBindingReadPath: true,
	spec.EngineConfigReadPath:  true,
	spec.EngineFactsHeldPath:   true,
	spec.EngineLaunchReadPath:  true,
}

// memoLedger is the most bytes of a ledger answer a worker keeps: a longer
// chain is read every time, so the memory holds a round's small reads and
// never a whole chain.
const memoLedger = 256 << 10

// ledgerKey is the key of a worker's ledger read, "" where it is not kept: the
// process is not the worker. The query names the fleet, the machine and the
// line it reads after.
func ledgerKey(who, addr, query string) string {
	if who != workerAsker {
		return ""
	}
	return addr + " GET " + spec.EngineLedgerPath + "?" + query
}

type memoed struct {
	at  time.Time
	raw []byte
}

var memo = struct { //nolint:gochecknoglobals // one memory a process, as kept is
	sync.Mutex
	rows map[string]memoed
}{rows: map[string]memoed{}}

// memoKey is the call's key, or "" where it is not kept: the process is not
// the worker, or the route is not one of its repeated reads.
func memoKey(who, addr, method, path string, body []byte) string {
	if who != workerAsker || method != "POST" || !memoRoutes[path] {
		return ""
	}
	return addr + " " + path + " " + string(body)
}

// recall is the answer kept under key, false past memoTTL.
func recall(key string, now time.Time) ([]byte, bool) {
	memo.Lock()
	defer memo.Unlock()
	m, ok := memo.rows[key]
	if !ok || now.Sub(m.at) >= memoTTL {
		delete(memo.rows, key)
		return nil, false
	}
	return m.raw, true
}

// remember keeps raw under key.
func remember(key string, raw []byte, now time.Time) {
	memo.Lock()
	defer memo.Unlock()
	memo.rows[key] = memoed{at: now, raw: raw}
}

// forget drops every kept answer: this process wrote something.
func forget() {
	memo.Lock()
	defer memo.Unlock()
	clear(memo.rows)
}

// who is how this process names itself; a test names another.
var who = func() string { return askerName(os.Args) } //nolint:gochecknoglobals // the test's seam
