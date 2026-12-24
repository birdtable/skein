package github

// What GitHub's answer says beside its body: gh prints the status line and
// the headers first (--include), and from them come the shared limit and the
// version (ETag) a read is asked for again with.

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/forgelimit"
)

// headerMost is the room for an answer's headers past its body's own cap.
const headerMost = 64 << 10

// answer is what GitHub sent: status 0 and no header where gh printed none.
type answer struct {
	status int
	header http.Header
	body   []byte
}

// Parted is out, what gh api --include printed, taken apart: status 0 and no
// header where it does not open with a status line.
func Parted(out []byte) (status int, header http.Header, body []byte) {
	a := answered(out)
	return a.status, a.header, a.body
}

// answered is out, what gh api --include printed, taken apart: an out that
// does not open with a status line is all body.
func answered(out []byte) answer {
	line, rest, ok := bytes.Cut(out, []byte("\n"))
	proto, status, _ := strings.Cut(strings.TrimSpace(string(line)), " ")
	code, _, _ := strings.Cut(status, " ")
	n, err := strconv.Atoi(code)
	if !ok || !strings.HasPrefix(proto, "HTTP/") || err != nil {
		return answer{body: out}
	}
	a := answer{status: n, header: http.Header{}}
	for {
		line, after, more := bytes.Cut(rest, []byte("\n"))
		rest = after
		text := strings.TrimSpace(string(line))
		if text == "" || !more {
			a.body = rest
			return a
		}
		if name, value, ok := strings.Cut(text, ":"); ok {
			a.header.Add(textproto.TrimString(name), textproto.TrimString(value))
		}
	}
}

// usedUp is when a's resource can be asked again, where a says that the
// login's calls are used up: none remain, GitHub names a wait, or it refused
// the call for its limit and names none, which is a minute. The reset is
// taken against GitHub's own clock, where it says it.
func (a answer) usedUp(now time.Time, stderr string) (time.Time, bool) {
	refused := a.status == http.StatusForbidden || a.status == http.StatusTooManyRequests
	if secs, err := strconv.Atoi(a.header.Get("Retry-After")); refused && err == nil && secs >= 0 {
		return now.Add(time.Duration(secs) * time.Second), true
	}
	if a.header.Get("X-RateLimit-Remaining") == "0" {
		if reset, err := strconv.ParseInt(a.header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			at := time.Unix(reset, 0)
			if theirs, err := http.ParseTime(a.header.Get("Date")); err == nil {
				at = now.Add(at.Sub(theirs))
			}
			return at, at.After(now)
		}
	}
	if refused && strings.Contains(strings.ToLower(stderr), "rate limit") {
		return now.Add(time.Minute), true
	}
	return time.Time{}, false
}

// mayAsk is why gh is not asked args at now: GitHub's limit is used up, or
// the call's caller has no call left (forgelimit.Asking).
func (r Reader) mayAsk(ctx context.Context, args []string, now time.Time) error {
	if until, held := forgelimit.Until(r.StateDir, resource(args), now); held {
		return &forgelimit.UsedUp{Resource: resource(args), Until: until}
	}
	return forgelimit.Ask(ctx)
}

// hold keeps the limit args met until until, and is "", or the words for one
// that is not kept: the next call is asked, and GitHub refuses it again.
func (r Reader) hold(args []string, now, until time.Time) string {
	if r.StateDir == "" {
		return ""
	}
	if err := forgelimit.Hold(r.StateDir, resource(args), now, until); err != nil {
		return fmt.Sprintf(" (this is not kept, so the next call is asked too: %v)", err)
	}
	return ""
}

// resource is what GitHub counts a call of args under, where its answer
// does not say.
func resource(args []string) string {
	if len(args) > 1 && args[1] == "graphql" {
		return forgelimit.GraphQL
	}
	return forgelimit.Core
}

// memory is what a Reader that lives on keeps between its reads: the last
// body and version of each small read, and what its run logs' commits hold
// (runlogkept.go). A nil memory keeps nothing.
type memory struct {
	mu    sync.Mutex
	reads map[string]versioned
	repos map[string]*repoKept
	texts map[string]string
}

// versioned is a read's body as GitHub last sent it, and its ETag.
type versioned struct {
	etag string
	body []byte
}

const (
	// keptBody is the largest body kept to be asked for again by version.
	keptBody = 64 << 10
	// keptReads is how many are kept: past it all are let go.
	keptReads = 64
)

// version is the body kept for the read args, "" its etag where none is.
func (m *memory) version(args []string) versioned {
	if m == nil {
		return versioned{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.reads[strings.Join(args, "\x00")]
}

// keep is a, the good answer to the read args, kept with its version.
func (m *memory) keep(args []string, a answer) {
	etag := a.header.Get("ETag")
	if m == nil || etag == "" || len(a.body) > keptBody || resource(args) == forgelimit.GraphQL {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.reads == nil || len(m.reads) >= keptReads {
		m.reads = map[string]versioned{}
	}
	m.reads[strings.Join(args, "\x00")] = versioned{etag: etag, body: slices.Clone(a.body)}
}

// within is ctx for r's calls of gh: the state folder their limit is kept
// in, and what r remembers.
func (r Reader) within(ctx context.Context) context.Context {
	return context.WithValue(ctx, readerKey{}, r)
}

type readerKey struct{}

// readerOf is the Reader a call of gh is made for, an empty one for none.
func readerOf(ctx context.Context) Reader {
	r, _ := ctx.Value(readerKey{}).(Reader) //nolint:errcheck // a missing one is the empty Reader, which keeps nothing
	return r
}
