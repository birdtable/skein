package databaseclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/go-files/trust"
	"github.com/birdtable/go-socket/dial"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrNoAnswer is spec.ErrDatabaseDown. Any other error is one asking again
// won't mend.
var ErrNoAnswer = spec.ErrDatabaseDown

const (
	healthWait = 3 * time.Second // answered from memory
	openWait   = time.Minute     // a database that replays its log takes longer than one that doesn't
	// writeWait is one try of a write. It is short so that a second try, once
	// the program runs again, fits in the time a guarded call waits. A write
	// cut off is sent again and stored once, and its database opens meanwhile.
	writeWait = 3 * time.Second
	maxRecord = 4 << 10
	maxAnswer = 64 << 20 // a long page of a ledger
)

// A Program asks the skein-database of one state folder about itself, and to
// open a database; what a database holds is asked by a Client. It keeps one
// connection open between its calls, which keeps the program running, until
// Close.
type Program struct {
	// Up, where set before the first call, has a program that gave no answer
	// run again, and one that takes no write of this process give way to the
	// one that does. The call is then made once more, but for Health, which says
	// only what answers, and upkeep, which is never made twice: Up comes before
	// it.
	Up func(context.Context) error

	record string

	mu   sync.Mutex
	addr string // the socket next's connections go to
	next *http.Transport
}

// At is the skein-database whose state folder is state.
func At(state string) *Program {
	return &Program{record: filepath.Join(state, spec.DatabaseSocketFolder, spec.DatabaseSocketRecord)}
}

// Close lets the program go: it may end once its rest has passed.
func (p *Program) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.next != nil {
		p.next.CloseIdleConnections()
	}
}

// Health is what the program says of itself.
func (p *Program) Health(ctx context.Context) (spec.DatabaseHealth, error) {
	var out spec.DatabaseHealth
	err := p.once(ctx, healthWait, http.MethodGet, spec.DatabaseHealthPath, nil, &out)
	return out, err
}

// Open has the program open the database name, "machine" or "fleet-<name>".
func (p *Program) Open(ctx context.Context, name string) error {
	return p.call(ctx, openWait, http.MethodPost, spec.DatabaseOpenPath, spec.DatabaseOpen{Database: name}, &spec.DatabaseOpen{})
}

// Make is Open, with a fleet's database made where there is none: the Engine
// alone may ask it.
func (p *Program) Make(ctx context.Context, name string) error {
	return p.call(ctx, openWait, http.MethodPost, spec.DatabaseOpenPath, spec.DatabaseOpen{Database: name, Make: true}, &spec.DatabaseOpen{})
}

// To sends messages, a write as this process and upkeep as whoever runs it, to the database name, "machine" or "fleet-<name>": what a
// Client asks with.
func (p *Program) To(name string) Send {
	return func(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
		var a spec.DatabaseAnswer
		path, limit, call := spec.DatabaseAskPath, openWait, p.call
		switch {
		case slices.Contains(spec.DatabaseWrites(), m.Name):
			path, limit = spec.DatabaseWritePath, writeWait
		case slices.Contains(spec.DatabaseUpkeep(), m.Name):
			path, limit, call = spec.DatabaseUpkeepPath, 0, p.once
			if err := p.up(ctx, nil); err != nil {
				return a, err
			}
		}
		err := call(ctx, limit, http.MethodPost, path+url.PathEscape(name), m, &a)
		// A message the program can't read is refused, however often it is sent.
		if no := (*spec.DatabaseRefusal)(nil); errors.As(err, &no) {
			return spec.DatabaseAnswer{Refused: no}, nil
		}
		return a, err
	}
}

// Settled says, as the Engine, which databases' upkeep settings are as the
// settings files say now: spec.DatabaseSettled.
func (p *Program) Settled(ctx context.Context, databases []string) error {
	var a spec.DatabaseAnswer
	if err := p.call(ctx, openWait, http.MethodPost, spec.DatabaseSettledPath, spec.DatabaseSettled{Databases: databases}, &a); err != nil {
		return err
	}
	if a.Refused != nil {
		return a.Refused
	}
	return nil
}

// Question asks one shared question. A name nothing has is refused with
// spec.ErrUnknownName, beside the answer's standing.
func (p *Program) Question(ctx context.Context, q spec.Question) (spec.QuestionAnswer, error) {
	var a spec.QuestionAnswer
	if err := p.call(ctx, openWait, http.MethodPost, spec.DatabaseQuestionPath, q, &a); err != nil {
		return a, err
	}
	switch {
	case a.Unknown:
		return a, fmt.Errorf("%w: %s", spec.ErrUnknownName, a.Refused)
	case a.Refused != "":
		return a, fmt.Errorf("skein-database refused: %s", a.Refused)
	}
	return a, nil
}

// Footprints is what each database it has open takes, read now.
func (p *Program) Footprints(ctx context.Context) ([]spec.EngineDatabase, error) {
	var out spec.DatabaseFootprints
	err := p.call(ctx, openWait, http.MethodGet, spec.DatabaseFootprintsPath, nil, &out)
	return out.Databases, err
}

// call is once, and once more where Up had the program run that is to answer
// it: a write's number tells the database the two apart from two writes.
func (p *Program) call(ctx context.Context, limit time.Duration, method, path string, ask, into any) error {
	err := p.once(ctx, limit, method, path, ask, into)
	switch {
	case p.Up == nil:
		return err
	case notWriter(err, into):
		err = p.up(ctx, nil) // no program here takes the write, so it is not refused yet
	case errors.Is(err, ErrNoAnswer):
		err = p.up(ctx, err)
	default:
		return err
	}
	if err != nil {
		return err
	}
	if a, ok := into.(*spec.DatabaseAnswer); ok {
		*a = spec.DatabaseAnswer{}
	}
	return p.once(ctx, limit, method, path, ask, into)
}

// notWriter is whether a call that ended on err, its answer read into into,
// was refused as spec.ErrNotWriter.
func notWriter(err error, into any) bool {
	if a, ok := into.(*spec.DatabaseAnswer); ok && err == nil && a.Refused != nil {
		err = a.Refused
	}
	return errors.Is(err, spec.ErrNotWriter)
}

// up has the program run, where Up is set. A program that can't be had is no
// answer, down being what the call before it gave.
func (p *Program) up(ctx context.Context, down error) error {
	if p.Up == nil {
		return nil
	}
	err := p.Up(ctx)
	switch {
	case err == nil || ctx.Err() != nil || errors.Is(err, ErrNoAnswer):
		return err
	case down != nil:
		return fmt.Errorf("%w; %w", down, err)
	}
	return fmt.Errorf("%w: %w", ErrNoAnswer, err)
}

func (p *Program) once(ctx context.Context, limit time.Duration, method, path string, ask, into any) error {
	next, err := p.transport()
	if err != nil {
		return err
	}
	var body io.Reader
	if ask != nil {
		b, err := json.Marshal(ask)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	limited, cancel := ctx, context.CancelFunc(func() {})
	if limit > 0 { // 0: as long as the caller waits
		limited, cancel = context.WithTimeout(ctx, limit)
	}
	defer cancel()
	req, err := request(limited, method, path, body)
	if err != nil {
		return err
	}
	resp, err := next.RoundTrip(req)
	if err != nil {
		return unanswered(ctx, err)
	}
	defer resp.Body.Close() //nolint:errcheck // read whole below
	switch a := into.(type) {
	case *spec.DatabaseAnswer:
		defer func() { a.Standing = standing(resp.Header) }()
	case *spec.QuestionAnswer:
		defer func() { a.Standing = standing(resp.Header) }()
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return unanswered(ctx, err)
	}
	if resp.StatusCode != http.StatusOK {
		return refusal(resp, b)
	}
	if err := json.Unmarshal(b, into); err != nil {
		return fmt.Errorf("skein-database's answer can't be read: %w", err)
	}
	return nil
}

// request is a request of the program's path, naming this process and the
// agent whose session it runs in.
func request(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://"+spec.DatabaseProgram+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set(spec.DatabaseWriterHeader, strconv.Itoa(os.Getpid()))
	// skein sets SKEIN_AGENT in every session it starts.
	if agent := os.Getenv("SKEIN_AGENT"); agent != "" { //nolint:forbidigo // who sends the message
		req.Header.Set(spec.DatabaseAgentHeader, agent)
	}
	return req, nil
}

// refusal is what the program said, in body, as it refused: a
// spec.DatabaseRefusal where it could not read what it was sent.
func refusal(resp *http.Response, body []byte) error {
	var no spec.DatabaseProgramRefusal
	if json.Unmarshal(body, &no) != nil || no.Error == "" {
		no.Error = resp.Status
	}
	if resp.StatusCode == http.StatusBadRequest {
		return &spec.DatabaseRefusal{Text: "skein-database refused: " + no.Error}
	}
	return refused{text: "skein-database refused: " + no.Error, is: (&spec.DatabaseRefusal{Kind: no.Kind}).Unwrap()}
}

// refused is the program's answer that asking again may change: its words, and
// the error of spec's it is, nil for any other.
type refused struct {
	text string
	is   error
}

func (r refused) Error() string { return r.text }
func (r refused) Unwrap() error { return r.is }

// unanswered is a call's err: the caller's own end and a permission refused
// as they are, and everything else ErrNoAnswer.
func unanswered(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, fs.ErrPermission) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrNoAnswer, err)
}

// standing is what an answer's headers say of how good it is. A count that
// can't be read is unread, never 0.
func standing(h http.Header) spec.DatabaseStanding {
	var s spec.DatabaseStanding
	if away := h.Get(spec.DatabaseEngineAwayHeader); away != "" {
		s.EngineAwaySince, _ = time.Parse(time.RFC3339Nano, away) //nolint:errcheck // the program's own, and a zero time says nothing
	}
	n, err := strconv.Atoi(h.Get(spec.DatabaseEventsHeader))
	s.EventsWaiting, s.EventsUnread = n, err != nil
	return s
}

// transport reaches the socket recorded now: one started again in another
// folder is found.
func (p *Program) transport() (*http.Transport, error) {
	addr, err := recorded(p.record)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.next == nil || p.addr != addr {
		if p.next != nil {
			p.next.CloseIdleConnections()
		}
		p.addr = addr
		p.next = &http.Transport{
			DialContext:         func(ctx context.Context, _, _ string) (net.Conn, error) { return dial.Local(ctx, addr) },
			MaxIdleConnsPerHost: 1,
		}
	}
	return p.next, nil
}

// recorded is the socket's path in the program's record: a file of this
// account's alone, holding one absolute path.
func recorded(record string) (string, error) {
	me, err := trust.Account()
	if err != nil {
		return "", fmt.Errorf("skein-database's socket record %s: the account this runs as can't be read: %w", record, err)
	}
	b, err := trust.ReadOwned(record, me, true, maxRecord)
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%w: no socket is recorded at %s", ErrNoAnswer, record)
	}
	if err != nil {
		return "", fmt.Errorf("skein-database's socket record %s: %w", record, err)
	}
	addr := strings.TrimSpace(string(b))
	if !filepath.IsAbs(addr) {
		return "", fmt.Errorf("skein-database's socket record %s holds %q, which is no socket's path", record, addr)
	}
	return addr, nil
}
