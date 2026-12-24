// Package github is the Forge over GitHub (spec.Forge), with gh, to read
// (R8): whether an issue or a pull request is open and the milestone it is
// on, a repo's default branch, its CI and its run logs. Its one write is a
// run log's line, a commit made through the git data API on the default branch inside the roster's
// runs folder (runlog.go). Every gh it runs goes through gh, by
// go-proc's proc.Run: run's reads, and putData's one write. It
// is one of the places R8 lets run a program.
package github

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/forgelimit"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/tickets"
)

// ticketRef is the owner/repo#123 a ticket is named by.
var ticketRef = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9-]*)/([A-Za-z0-9._-]+)#([1-9][0-9]{0,9})$`)

// A State is what a held note is judged by: open or closed, and
// the milestone it sits on, which is where a lead moves a deferred ticket.
// Labels are left out, since they change for reasons that withdraw nothing.
type State struct {
	Closed    bool   `json:"closed"`
	Milestone string `json:"milestone,omitempty"`
}

// String is the state as one word to keep with a note and compare later:
// "open|v0.2.1", "closed|".
func (s State) String() string {
	w := "open"
	if s.Closed {
		w = "closed"
	}
	return w + "|" + s.Milestone
}

var (
	mu    sync.Mutex
	cache = map[string]cached{}
)

type cached struct {
	at time.Time
	s  State
}

// Reader is spec.Forge, and tickets.Tickets, over gh. StateDir is skein's
// state folder, where the tickets' shared cache lives; "" keeps no file, as
// a test's Reader{} does, so a test never writes the machine's.
type Reader struct {
	StateDir string
	// kept is what this Reader remembers between reads (New), nil for
	// nothing.
	kept *memory
}

// New is a Reader over the state folder state that lives as long as its
// process and asks nothing twice: what a read answered is used again until
// its age or GitHub says otherwise.
func New(state string) Reader { return Reader{StateDir: state, kept: &memory{}} }

var (
	_ tickets.Tickets = Reader{}
	_ spec.Forge      = Reader{}
)

// State is tickets.Tickets' State: Read's state as one word.
func (r Reader) State(ctx context.Context, ticket string) (string, error) {
	s, err := r.Read(ctx, ticket)
	return s.String(), err
}

// program is the gh to run in the environment e, its full path, and fake
// whether SKEIN_GH named it: under go test nothing else is run, so a test
// never reaches GitHub.
func program(e environ.Env) (gh string, fake bool, err error) {
	if p := e.Get("SKEIN_GH"); p != "" {
		gh, err = exec.LookPath(p)
		return gh, true, err
	}
	if testing.Testing() {
		return "", false, errors.New("under go test, gh runs only the program SKEIN_GH names")
	}
	gh, err = e.LookPath("gh", func() (string, error) { return exec.LookPath("gh") }, exec.LookPath)
	return gh, false, err
}

// Read is the state of ticket, owner/repo#123: ReadMany of one, so it
// shares its caches and its one call.
func (r Reader) Read(ctx context.Context, ticket string) (State, error) {
	got, err := r.ReadMany(ctx, []string{ticket})
	if s, ok := got[ticket]; ok {
		return s, nil
	}
	if err == nil {
		err = fmt.Errorf("gh answered for %s with no state", ticket)
	}
	return State{}, err
}

// writes are gh api's flags that make a call write: first the two that name a
// method, then the fields and the input, which turn a call into a POST.
var writes = []string{"-X", "--method", "-f", "--raw-field", "-F", "--field", "--input"}

// readOnly is what is wrong with args as a gh call, "" for a read: only gh
// api, with no field or input and no method but GET or HEAD (R8).
func readOnly(args []string) string {
	if len(args) == 0 || args[0] != "api" {
		return fmt.Sprintf("gh %s is not a gh api read", strings.Join(args, " "))
	}
	if len(args) > 1 && args[1] == "graphql" {
		return graphqlRead(args)
	}
	for i := 1; i < len(args); i++ {
		flag, value, inline := APIArg(args[i])
		method := slices.Contains(MethodFlags(), flag)
		if method && !inline && i+1 < len(args) {
			value = args[i+1]
		}
		if slices.Contains(FieldFlags(), flag) || method && !ReadMethod(value) {
			return fmt.Sprintf("gh %s writes (%s), and the forge only reads", strings.Join(args, " "), flag)
		}
	}
	return ""
}

// ghTimeout is how long one gh read may take, and ghMaxOutput how much of
// either stream it may write: past either, go-proc ends gh with every child
// it started.
//
// ghTimeout stays a variable: a test shortens it, and only gh may start
// gh (TestTheForgeOnlyReads), so it is not run's argument.
var ghTimeout = 20 * time.Second //nolint:gochecknoglobals // test seam: a test shortens it

const ghMaxOutput = 1 << 20

// ghEnv is all of the fleet's environment gh is given beside proc.Needed's PATH,
// LANG and HOME: its token, its host, where its login lives, and the proxy
// and certificates its way to the host takes, which Go reads in either case.
// APPDATA is where gh keeps its login on Windows (%APPDATA%\GitHub CLI), so
// without it the Engine's worker's gh is logged out and cannot publish.
// A fake that SKEIN_GH names keeps SKEIN_FAKE_GH_STATE, SKEIN_FAKE_GH_CALLS
// and SKEIN_FAKE_GH_ROUTES too, the answers it prints and where it keeps
// what it was asked.
func ghEnv() []string {
	return []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_HOST", "GH_CONFIG_DIR", "XDG_CONFIG_HOME", "APPDATA",
		"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "NO_PROXY", "no_proxy",
		"SSL_CERT_FILE", "SSL_CERT_DIR"}
}

// run is gh asked for a read, refused otherwise.
func run(ctx context.Context, what string, args ...string) ([]byte, error) {
	if why := readOnly(args); why != "" {
		return nil, errors.New(why)
	}
	return gh(ctx, "read", what, nil, args)
}

// gh is the one place gh runs, through go-proc's proc.Run, its tree ended
// whole at ghTimeout or past ghMaxOutput, with what it was asked for named
// in the error. Its callers are run, which reads, and putData, the one
// write; each checks args first.
func gh(ctx context.Context, verb, what string, stdin []byte, args []string) ([]byte, error) {
	e, err := environ.From(ctx)
	if err != nil {
		return nil, fmt.Errorf("gh could not %s %s: %w", verb, what, err)
	}
	path, fake, err := program(e)
	if err != nil {
		return nil, fmt.Errorf("gh could not %s %s: %w", verb, what, err)
	}
	keep := ghEnv()
	if fake {
		keep = append(keep, "SKEIN_FAKE_GH_STATE", "SKEIN_FAKE_GH_CALLS", "SKEIN_FAKE_GH_ROUTES")
	}
	most := ghMaxOutput
	if slices.Contains(args, rawAccept) {
		most = wholeMost // a blob's bytes, its size asked for first
	}
	c := proc.Cmd{Path: path, Args: args, Timeout: ghTimeout, MaxOutput: most + headerMost, Env: e.Only(slices.Concat(proc.Needed(), keep)...)}
	if stdin != nil {
		c.Stdin = bytes.NewReader(stdin)
	}
	reader, now := readerOf(ctx), time.Now()
	if err := reader.mayAsk(ctx, args, now); err != nil {
		return nil, fmt.Errorf("gh was not asked to %s %s: %w", verb, what, err)
	}
	was := versioned{}
	if len(args) > 0 {
		c.Args = slices.Concat(args[:1], []string{"--include"}, args[1:])
		if was = reader.kept.version(args); stdin == nil && was.etag != "" {
			c.Args = append(c.Args, "-H", "If-None-Match: "+was.etag)
		}
	}
	runcost.Started(callName(args))
	defer runcost.Trace("gh " + verb + " " + what)()
	r, err := proc.Run(ctx, c)
	a := answered(r.Stdout)
	until, used := a.usedUp(now, string(r.Stderr))
	var unkept string
	if used {
		unkept = reader.hold(args, now, until)
	}
	var ended proc.Ended
	switch {
	case errors.As(err, &ended) && ended.Why == proc.WhyDeadline:
		return nil, fmt.Errorf("gh could not %s %s: no answer in %s, so it was ended with what it started", verb, what, ghTimeout)
	case errors.As(err, &ended) && ended.Why == proc.WhyCap:
		return nil, fmt.Errorf("gh could not %s %s: it wrote past %d bytes, so it was ended", verb, what, most)
	case err != nil:
		return nil, fmt.Errorf("gh could not %s %s: %w", verb, what, err)
	case a.status == http.StatusNotModified && was.etag != "":
		return was.body, nil
	case r.Code != 0 && used:
		return nil, fmt.Errorf("gh could not %s %s: %w%s: %s", verb, what, &forgelimit.UsedUp{Resource: resource(args), Until: until}, unkept, strings.TrimSpace(string(r.Stderr)))
	case r.Code != 0 && len(r.Stderr) > 0:
		return nil, fmt.Errorf("gh could not %s %s: %s", verb, what, strings.TrimSpace(string(r.Stderr)))
	case r.Code != 0:
		return nil, fmt.Errorf("gh could not %s %s: gh exited %d", verb, what, r.Code)
	}
	if stdin == nil {
		reader.kept.keep(args, a)
	}
	return a.body, nil
}

// callName is a call as runcost counts it: "gh api", and a query apart,
// "gh api graphql", since GitHub counts it apart.
func callName(args []string) string {
	if resource(args) == forgelimit.GraphQL {
		return "gh api graphql"
	}
	return runcost.Name("gh", args...)
}

// graphqlRead is what is wrong with args as a GraphQL read, "" for one:
// exactly gh api graphql -f query=<a query>, which is a POST that reads.
// Any other flag, or a mutation or a subscription anywhere in its text, is
// refused (R8).
func graphqlRead(args []string) string {
	q, ok := strings.CutPrefix(strings.Join(args[2:], " "), "-f query=")
	low := strings.ToLower(q)
	switch {
	case len(args) != 4 || !ok:
		return fmt.Sprintf("gh %s is not one GraphQL query", strings.Join(args, " "))
	case !strings.HasPrefix(strings.TrimSpace(low), "query") && !strings.HasPrefix(strings.TrimSpace(low), "{"):
		return "gh api graphql is asked for something other than a query, and the forge only reads"
	case strings.Contains(low, "mutation") || strings.Contains(low, "subscription"):
		return "gh api graphql is asked for a mutation, and the forge only reads"
	}
	return ""
}
