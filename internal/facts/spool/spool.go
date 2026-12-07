// Package spool is the event spool: every event of a project's sessions,
// one JSON line each (schema version 1), in one append-only file per
// project per UTC day under skein's state folder. The hook appends; status,
// the watch and the morning report read. Nothing here runs a program or
// touches the network.
package spool

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	fwrite "github.com/birdtable/go-files/write"
	"github.com/oklog/ulid/v2"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Version is the schema version every line carries as v.
const Version = 1

// MaxLine is the bound on one line. A larger event keeps its keys and
// loses its data's long strings, each cut and marked.
const MaxLine = 8 << 10

// The kinds this build writes and reads, among them:
// a message received (the receiver's side of a message, kept so the watch
// needs no transcript), a queue's hold and admission, a resource
// sample and a notification sent.
const (
	SessionStart  = spec.SpoolSessionStart
	SessionEnd    = spec.SpoolSessionEnd
	TurnStart     = spec.SpoolTurnStart
	TurnEnd       = spec.SpoolTurnEnd
	TurnError     = spec.SpoolTurnError
	ToolBefore    = spec.SpoolToolBefore
	ToolAfter     = spec.SpoolToolAfter
	ToolFailed    = spec.SpoolToolFailed
	Attention     = spec.SpoolAttention
	CompactBefore = spec.SpoolCompactBefore
	CompactAfter  = spec.SpoolCompactAfter
	SubagentStart = spec.SpoolSubagentStart
	SubagentEnd   = spec.SpoolSubagentEnd
	MessageSent   = spec.SpoolMessageSent
	ModelSwitch   = spec.SpoolModelSwitch
	GuardDecision = spec.SpoolGuardDecision
	GuardUnread   = spec.SpoolGuardUnread
	// ContractMismatch is an event a hook refused because its binary and the
	// launching skein disagree on the contract version.
	ContractMismatch = spec.SpoolContractMismatch
	QueueHeld        = spec.SpoolQueueHeld
	QueueAdmitted    = spec.SpoolQueueAdmitted
	Sample           = spec.SpoolSample
	Notified         = spec.SpoolNotified
	Native           = spec.SpoolNative
	// ForgeCall is a call an agent made of the forge's program through
	// skein's shim, src SrcForge, its data the API it reached and whether
	// it wrote (#3586).
	ForgeCall = spec.SpoolForgeCall
)

// SrcForge is the src of a line the forge's shim wrote, and the data keys
// it writes.
const (
	SrcForge      = "forge"
	KeyForgeAPI   = "api"
	KeyForgeWrite = "write"
)

// The spool's types are kernel/spec's, so a package reads events by
// spec.EventSource without importing this one; these names stay so the
// spool's callers read as they did.
type (
	// Proc is the session's process: $CLAUDE_PID and its start time.
	Proc = spec.SpoolProc
	// Runtime is the agent CLI and its version, where known.
	Runtime = spec.SpoolRuntime
	// An Event is one line; Str moved with it.
	Event = spec.SpoolEvent
	// A Read is what the spool held over a span; Of moved with it.
	Read = spec.SpoolRead
)

// Machine is the machine scope's folder name: what an adapter call with no project records
// (the process table, the machine's memory, the launcher's list) goes to <state>/_machine/events
// through AppendMachine, with the same locking and one line per event. The name is
// reserved: Dir and Append refuse a project called _machine, and so does the registry.
const Machine = paths.MachineScope

// ErrReserved is a project named for the machine scope.
var ErrReserved = errors.New("_machine is the machine scope's spool, not a project's")

// EdgePrefix is the kinds the machine's edge events take, "skein.edge.<what>": the spool
// accepts them as it accepts every kind, and the machine scope is where they are written.
const EdgePrefix = "skein.edge."

// MachineDir is the machine scope's spool folder under d's state folder:
// <state>/_machine/events.
func MachineDir(d paths.Dirs) (string, error) {
	if d.State == "" {
		return "", errNoState
	}
	return filepath.Join(d.State, Machine, "events"), nil
}

// Dir is project's spool folder under d's state folder: <state>/<project>/events. A
// project named Machine is refused: that folder is the machine scope's (MachineDir).
func Dir(d paths.Dirs, project string) (string, error) {
	if project == Machine {
		return "", ErrReserved
	}
	if d.State == "" {
		return "", errNoState
	}
	b, err := paths.BindingIn(d.State, project, "x")
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(b))), "events"), nil
}

// Day is the file for the UTC day of t.
func Day(dir string, t time.Time) string {
	return filepath.Join(dir, t.UTC().Format("2006-01-02")+".jsonl")
}

// Append writes e as one line of its day's file in the spool under d, by go-files' write.Append:
// held across processes, one write. It fills v, id and ts when unset.
func Append(d paths.Dirs, e Event) error {
	dir, err := Dir(d, e.Project)
	if err != nil {
		return err
	}
	return appendIn(d.State, dir, e)
}

// AppendContext is Append under ctx, as AppendMachineContext is
// AppendMachine (#3539).
func AppendContext(ctx context.Context, d paths.Dirs, e Event) error {
	dir, err := Dir(d, e.Project)
	if err != nil {
		return err
	}
	return appendInContext(ctx, d.State, dir, e)
}

// errNoState is a spool asked for under no state folder: the zero Dirs of a
// run that could not read skein's folders.
var errNoState = errors.New("skein's state folder is not known")

// AppendMachine writes e, an event of no project, to the machine scope's day file, as Append
// writes a project's: one locked line. An event that names a project is refused: it is
// that project's to append.
func AppendMachine(d paths.Dirs, e Event) error {
	dir, err := machineDir(d, e)
	if err != nil {
		return err
	}
	return appendIn(d.State, dir, e)
}

// AppendMachineContext is AppendMachine under ctx: its values reach the
// write and its end does not, so the event of a call ctx ended is still
// written, waiting at most appendWait (#3539).
func AppendMachineContext(ctx context.Context, d paths.Dirs, e Event) error {
	dir, err := machineDir(d, e)
	if err != nil {
		return err
	}
	return appendInContext(ctx, d.State, dir, e)
}

// machineDir is the machine scope's folder for e under d's state folder,
// which an event that names a project is refused.
func machineDir(d paths.Dirs, e Event) (string, error) {
	if e.Project != "" {
		return "", fmt.Errorf("an event of project %s is not the machine's: Append it to the project", e.Project)
	}
	return MachineDir(d)
}

// appendIn is Append to the spool folder dir, under the state folder root.
func appendIn(root, dir string, e Event) error {
	name, line, err := lineIn(root, dir, e)
	if err != nil {
		return err
	}
	return appendLine(dir, name, line)
}

// appendInContext is appendIn under ctx.
func appendInContext(ctx context.Context, root, dir string, e Event) error {
	name, line, err := lineIn(root, dir, e)
	if err != nil {
		return err
	}
	return appendLineContext(ctx, dir, name, line)
}

// lineIn is e as the line Append writes, with no newline, and the day file
// of dir it goes to, made with dir and its parents up to the state folder
// root; v, id and ts are filled when unset.
func lineIn(root, dir string, e Event) (name string, line []byte, err error) {
	e = filled(e)
	if line, err = Encode(e); err != nil {
		return "", nil, err
	}
	if err := mkdirs(root, dir); err != nil {
		return "", nil, err
	}
	return filepath.Base(Day(dir, e.TS)), bytes.TrimSuffix(line, []byte("\n")), nil
}

// filled is e with v, id, ts and machine set where it left them unset, its
// time in UTC.
func filled(e Event) Event {
	if e.V == 0 {
		e.V = Version
	}
	if e.TS.IsZero() {
		e.TS = time.Now()
	}
	e.TS = e.TS.UTC()
	if e.ID == "" {
		e.ID = NewID(e.TS)
	}
	if e.Machine == "" {
		e.Machine = LocalMachine()
	}
	return e
}

// appendWait is how long an append waits for another process's append to
// the same day file before the line is dropped and the error returned: a
// hook's whole budget is a few seconds.
const appendWait = 2 * time.Second

// appendLine adds line, with no newline of its own, to the log name in dir
// through go-files' write.Append: one write, a torn last line ended
// first, a link at the name refused, and the log held across processes. A
// day file is read by offset, so it is never moved aside (Unbounded).
func appendLine(dir, name string, line []byte) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck // a root opened to read the name through
	ctx, cancel := context.WithTimeout(context.Background(), appendWait)
	defer cancel()
	return fwrite.Append(ctx, root, name, line, 0, fwrite.Unbounded())
}

// appendLineContext is appendLine under ctx's values, never its end: the
// wait is appendWait's alone, so the event of a call ctx ended is written.
func appendLineContext(ctx context.Context, dir, name string, line []byte) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck // a root opened to read the name through
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), appendWait)
	defer cancel()
	return fwrite.Append(ctx, root, name, line, 0, fwrite.Unbounded())
}

// mkdirs makes dir and its parents up to the state folder root, each 0700.
func mkdirs(root, dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for d := dir; strings.HasPrefix(d, root) && d != filepath.Dir(d); d = filepath.Dir(d) {
		if err := os.Chmod(d, 0o700); err != nil {
			return err
		}
		if d == root {
			break
		}
	}
	return nil
}

// Encode is e as one line with its newline, held under MaxLine: long
// strings in data are cut until it fits.
func Encode(e Event) ([]byte, error) {
	b, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	for limit := 2048; len(b)+1 > MaxLine && limit >= 16; limit /= 2 {
		e.Data = cutStrings(e.Data, limit)
		if b, err = json.Marshal(e); err != nil {
			return nil, err
		}
	}
	if len(b)+1 > MaxLine {
		return nil, fmt.Errorf("an event of kind %q does not fit a line", e.Kind)
	}
	return append(b, '\n'), nil
}

func cutStrings(d map[string]any, limit int) map[string]any {
	out := make(map[string]any, len(d))
	for k, v := range d {
		if s, ok := v.(string); ok && len(s) > limit {
			v = s[:validCut(s, limit)] + "… [cut]"
		}
		out[k] = v
	}
	return out
}

// validCut is the largest index at or below n that starts a rune.
func validCut(s string, n int) int {
	for n > 0 && n < len(s) && s[n]&0xC0 == 0x80 {
		n--
	}
	return n
}

// ErrVersion is a line of a schema this build does not read: refused,
// never misread.
var ErrVersion = errors.New("an event of a later schema")

// Parse is one line. A torn or foreign line is an error the reader counts.
func Parse(line []byte) (Event, error) {
	var e Event
	if err := json.Unmarshal(line, &e); err != nil {
		return Event{}, err
	}
	switch {
	case e.V != Version:
		return Event{}, fmt.Errorf("%w: v %d", ErrVersion, e.V)
	case e.Kind == "" || e.TS.IsZero():
		return Event{}, errors.New("an event with no kind or time")
	}
	if err := checkBlob(e); err != nil {
		return Event{}, err
	}
	if e.Machine == "" {
		e.Machine = LocalMachine() // a line from before the field: this machine's, said at read time, never written back
	}
	return e, nil
}

// Between reads project's events from from to to, inclusive, from each
// day's file, plain or compressed. A missing day is an empty one.
func Between(d paths.Dirs, project string, from, to time.Time) (Read, error) {
	return between(d, project, nil, from, to)
}

// BetweenOfKind is Between of the lines of kind alone: a line whose bytes
// do not hold the kind as the spool writes it is passed over before it is
// decoded, so a read of one kind over a busy day does not decode the rest.
// The events are still to be checked by their Kind: the bytes can be in
// another key's value. The lines passed over are not counted as torn or
// later.
func BetweenOfKind(d paths.Dirs, project, kind string, from, to time.Time) (Read, error) {
	mark := []byte(`"kind":` + strconv.Quote(kind))
	return between(d, project, func(line []byte) bool { return bytes.Contains(line, mark) }, from, to)
}

// between is Between of the lines keep takes, every line where keep is nil.
func between(d paths.Dirs, project string, keep func([]byte) bool, from, to time.Time) (Read, error) {
	dir, err := Dir(d, project)
	if err != nil {
		return Read{}, err
	}
	var r Read
	for d := from.UTC().Truncate(24 * time.Hour); !d.After(to.UTC()); d = d.Add(24 * time.Hour) {
		path := Day(dir, d)
		if err := readFile(&r, path, keep, from, to); err != nil {
			r.Unread = append(r.Unread, filepath.Base(path)+": "+err.Error())
		}
	}
	slices.SortStableFunc(r.Events, func(a, b Event) int { return a.TS.Compare(b.TS) })
	return r, nil
}

// readFile adds the events of the day's file at path, plain or compressed,
// those of the lines keep takes, to r; a day with neither is empty.
func readFile(r *Read, path string, keep func([]byte) bool, from, to time.Time) error {
	f, err := os.Open(path) //nolint:gosec // skein's own state folder
	if errors.Is(err, fs.ErrNotExist) {
		f, err = os.Open(path + ".gz") //nolint:gosec // the same day, closed and compressed
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err == nil {
			defer f.Close() //nolint:errcheck // read only
			gz, gerr := gzip.NewReader(f)
			if gerr != nil {
				return gerr
			}
			return scan(r, gz, keep, from, to)
		}
	}
	if err != nil {
		return err
	}
	defer f.Close() //nolint:errcheck // read only
	return scan(r, f, keep, from, to)
}

// scan adds in's events between from and to to r, of the lines keep takes
// (every one where it is nil), counting the torn lines and those of a later
// schema.
func scan(r *Read, in io.Reader, keep func([]byte) bool, from, to time.Time) error {
	s := bufio.NewScanner(in)
	s.Buffer(make([]byte, 0, 64<<10), MaxLine*2)
	for s.Scan() {
		line := bytes.TrimSpace(s.Bytes())
		if len(line) == 0 || (keep != nil && !keep(line)) {
			continue
		}
		e, err := Parse(line)
		switch {
		case errors.Is(err, ErrVersion):
			r.Later++
			continue
		case err != nil:
			r.Torn++
			continue
		}
		if e.TS.Before(from) || e.TS.After(to) {
			continue
		}
		r.Events = append(r.Events, e)
	}
	if errors.Is(s.Err(), bufio.ErrTooLong) {
		r.Torn++
		return nil
	}
	return s.Err()
}

// NewID is a ULID for t, oklog's: 48 bits of milliseconds, then 80
// random, in Crockford's base32, so ids sort by time. A time before 1970
// takes the epoch's milliseconds.
func NewID(t time.Time) string {
	if t.Before(time.UnixMilli(0)) {
		t = time.UnixMilli(0)
	}
	return ulid.MustNew(ulid.Timestamp(t), rand.Reader).String()
}

// LocalMachine is this machine's name on a line that names none: its host name up to
// the first dot, lower case, "local" when it has none. It is not Machine, the "_machine"
// scope's folder. The index spells it the same way (index.MachineName).
func LocalMachine() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "local"
	}
	if i := strings.IndexByte(h, '.'); i > 0 {
		h = h[:i]
	}
	return strings.ToLower(h)
}
