package door

// The calls the socket answers, each a JSON message of kernel/spec's
// carrying the contract version, and each refusal a spec.EngineRefusal
// with its status. The writes of a fleet's rows are rows.go's.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The calls' paths.
const (
	UpPath     = spec.EngineUpPath
	FleetsPath = spec.EngineFleetsPath
	OwnPath    = spec.EngineOwnPath
	LetGoPath  = spec.EngineLetGoPath
)

// maxBody is the most bytes a request's body may hold, a name and a path,
// but for an event's (events.go).
const maxBody = 64 << 10

// The refusals a Keeper gives, each with its status: a request that is not
// a fleet skein.toml allows (400), a name owned with another roster file
// (409), and a let-go of a fleet not owned, or a row of one (404).
var (
	ErrInvalid  = errors.New("not a fleet skein-engine can own")
	ErrHeld     = errors.New("owned with another roster file")
	ErrNotOwned = errors.New("not owned")
)

// A Keeper holds the fleets the engine owns. Own and LetGo answer every
// fleet owned after the call, by name; Rows is an owned fleet's rows, as
// its one writer commits them; Ledger is the rows a fleet's ledger and events
// are kept in, owned or not (ledger.go, events.go); MachineEvents the write of
// the events no fleet holds, and MachineEventSums their sums; Sends is the
// machine's count of the messages
// its agents send, whichever fleet they are of, Room what its agents and
// jobs hold of the things it shares (room.go), JobHistory skein job's runs
// (jobruns.go), and Sizes each database's size a day (below). Reach gives a
// fleet not owned, whose roster is file, a worker where it has none, started
// in env over the engine's own; one owned with file has its own. What the machine's database holds
// for every fleet at once is its MachineKeeper. A refusal wraps one of the
// errors above.
type Keeper interface {
	Own(f spec.Fleet) ([]spec.EngineFleet, error)
	Reach(name, file string, env map[string]string) error
	LetGo(name string) ([]spec.EngineFleet, error)
	Owned() []spec.EngineFleet
	Rows(ctx context.Context, fleet string) (Rows, error)
	Ledger(ctx context.Context, fleet string, write bool) (Rows, error)
	// ShownOf is what a screen shows of project's agents, from memory where
	// the engine holds it, else from r, the fleet's Rows.
	ShownOf(ctx context.Context, r Rows, project string) ([]spec.AgentShown, error)
	// TakeIn takes in what fleet's hooks kept unsent, its sessions' starts
	// among them, so a call answered after it reads them; what can't be
	// taken in is said by the take-in's own loop.
	TakeIn(ctx context.Context, fleet string)
	MachineKeeper
}

// A refuser is a Keeper that says why it does not own a fleet its list names.
type refuser interface{ Refused() map[string]string }

// A MachineKeeper is what the machine's database keeps, whichever fleet it
// is of: MachineEvents the write of the events no fleet holds, and
// MachineEventSums their sums; Sends the count of the messages its agents
// send; Room what its agents and jobs hold of the things it shares
// (room.go); JobHistory skein job's runs (jobruns.go); and Projects the registry of projects (projects.go).
type MachineKeeper interface {
	Sends() (spec.SendLog, error)
	MachineEvents() (spec.MachineEvents, error)
	MachineEventSums() (spec.MachineEventSums, error)
	OwnRun(ctx context.Context) (spec.EngineOwnRun, error)
	Room() (spec.MachineRoom, error)
	DatabaseKeeper
	JobHistory() (spec.JobHistory, error)
	ProjectRows() (spec.ProjectRows, error)
	// Keeping is each listed fleet's keeping state (keeping.go).
	Keeping() []spec.Keeping
	// Jobs is what the background jobs are doing (jobs.go).
	Jobs() spec.EngineJobs
}

// A DatabaseKeeper is what the Engine says of the databases themselves: their
// sizes a day, and the layout of each as it is open.
type DatabaseKeeper interface {
	Sizes() (spec.DatabaseSizes, error)
	spec.DatabaseSchemasReader
}

// Handler answers the socket's calls, the fleets kept by k: GET UpPath and
// FleetsPath, POST OwnPath and LetGoPath, the writes and the read of a
// fleet's rows (rows.go, kept.go), the write of its events (events.go),
// the count of a send (kept.go), the Command call (commands.go) and a hook's
// question (hookask.go). Any other call is refused.
func Handler(k Keeper) http.Handler { return handler(k, nil) }

// handler is Handler with stop, which ends the engine on a person's machine
// Command (machine.go); nil takes none.
func handler(k Keeper, stop func()) http.Handler {
	return serving(newInside(k), newCommands(time.Now), newRouteStats(time.Now), stop)
}

// serving is handler over in, what the door holds in memory, with c, the Commands the door holds, which its Door
// keeps so a worker's end reaches them (Door.Ended).
func serving(in *Inside, c *commands, stats *routeStats, stop func()) http.Handler {
	k := in.k
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+UpPath, func(w http.ResponseWriter, _ *http.Request) {
		answer(w, http.StatusOK, spec.EngineUp{Contract: spec.DoorVersion})
	})
	mux.HandleFunc("GET "+FleetsPath, func(w http.ResponseWriter, _ *http.Request) {
		m := fleets(k.Owned())
		if r, ok := k.(refuser); ok {
			m.Refused = r.Refused()
		}
		answer(w, http.StatusOK, m)
	})
	mux.HandleFunc("POST "+OwnPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineOwn
		if !read(w, r, &m, &m.Contract) {
			return
		}
		fleets, err := k.Own(spec.Fleet{Name: m.Name, File: m.File, Env: m.Env})
		if err == nil {
			c.given(m.Name) // before the answer, which its caller's Command follows
		}
		kept(w)(fleets, err)
	})
	mux.HandleFunc("POST "+LetGoPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineLetGo
		if !read(w, r, &m, &m.Contract) {
			return
		}
		kept(w)(k.LetGo(m.Name))
	})
	rowRoutes(mux, k)
	anchorRoutes(mux, k)
	queueRoutes(mux, k)
	givenRoutes(mux, k)
	factRoutes(mux, k)
	ledgerRoutes(mux, k)
	exportRoute(mux, k)
	backupRoute(mux, k)
	logRoute(mux, k)
	restoreRoute(mux, k)
	messageRoute(mux, k)
	inboxRoutes(mux, k, &in.nudged)
	launchRoutes(mux, k)
	bindingRoutes(mux, k)
	configRoutes(mux, k)
	readingRoutes(mux, in.readings)
	c.tells(in.readings.change)
	holdRoutes(mux, k)
	streamRoute(mux, k)
	c.stop = stop
	roomRoutes(mux, k)
	sizesRoute(mux, k)
	keepingRoute(mux, k)
	jobsRoute(mux, k, stats)
	jobRunsRoutes(mux, k)
	projectRoutes(mux, k)
	commandRoutes(mux, k, c)
	hookRoute(mux, k)
	machineEventSumsRoute(mux, k)
	ownRunRoute(mux, k, stats)
	hostQueueRoutes(mux, k)
	return stats.middleware(mux)
}

// read decodes r's body, one JSON object of no field but m's, into m, and
// holds its contract, read into contract, to the engine's. A body it can't
// take is refused here, and read is false.
func read(w http.ResponseWriter, r *http.Request, m any, contract *int) bool {
	return readUpTo(w, r, maxBody, m, contract)
}

// readUpTo is read of a body of at most limit bytes.
func readUpTo(w http.ResponseWriter, r *http.Request, limit int64, m any, contract *int) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(m); err != nil {
		if tooBig := new(http.MaxBytesError); errors.As(err, &tooBig) {
			refuse(w, http.StatusBadRequest, tooLarge(r, limit))
			return false
		}
		refuse(w, http.StatusBadRequest, fmt.Errorf("the request is not the message %s takes: %w", r.URL.Path, err))
		return false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		refuse(w, http.StatusBadRequest, fmt.Errorf("the request holds more than one message for %s", r.URL.Path))
		return false
	}
	if *contract != spec.DoorVersion {
		refuse(w, http.StatusConflict, errors.New(reasons.DoorMismatch(strconv.Itoa(spec.DoorVersion), strconv.Itoa(*contract))))
		return false
	}
	return true
}

// tooLarge is the refusal of r's body past limit bytes: its size where r
// says it, the limit, and for an agent's config what to shorten.
func tooLarge(r *http.Request, limit int64) error {
	size := "its size not said"
	if r.ContentLength >= 0 {
		size = strconv.FormatInt(r.ContentLength, 10) + " bytes"
	}
	shorten := ""
	if r.URL.Path == ConfigPutPath || r.URL.Path == GivenPath {
		shorten = "; shorten the agent's settings in the roster, its deny and allow lists first"
	}
	return fmt.Errorf("the request is not the message %s takes: it is too large, %s, and at most %d bytes are taken%s", r.URL.Path, size, limit, shorten)
}

// kept answers a Keeper's Own or LetGo: the fleets owned, or its refusal.
func kept(w http.ResponseWriter) func([]spec.EngineFleet, error) {
	return func(owned []spec.EngineFleet, err error) {
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, fleets(owned))
	}
}

// refused answers err with the status it names: a request that is not a
// fleet's, or a row the record refuses, 400, a name held with another file
// 409, a fleet not owned or an agent with no row 404, and any other failure
// 500.
func refused(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalid), errors.Is(err, spec.ErrRefusedRow):
		refuse(w, http.StatusBadRequest, err)
	case errors.Is(err, ErrHeld), errors.Is(err, spec.ErrNoticeExists):
		refuse(w, http.StatusConflict, err)
	case errors.Is(err, ErrNotOwned), errors.Is(err, spec.ErrNoAgentState):
		refuse(w, http.StatusNotFound, err)
	default:
		refuse(w, http.StatusInternalServerError, err)
	}
}

// fleets is the answer of owned, an empty list where none is owned.
func fleets(owned []spec.EngineFleet) spec.EngineFleets {
	if owned == nil {
		owned = []spec.EngineFleet{}
	}
	return spec.EngineFleets{Contract: spec.DoorVersion, Fleets: owned}
}

// refuse answers err with status.
func refuse(w http.ResponseWriter, status int, err error) {
	answer(w, status, spec.EngineRefusal{Contract: spec.DoorVersion, Error: err.Error()})
}

// answer writes v as JSON with status.
func answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) //nolint:errcheck // the status is sent; a write that fails has no one left to tell
}

// sizesRoute adds the reads of the databases' sizes and of their layouts to
// mux, reaching k's.
func sizesRoute(mux *http.ServeMux, k Keeper) {
	mux.HandleFunc("GET "+spec.EngineDatabaseSchemasPath, func(w http.ResponseWriter, r *http.Request) {
		got, err := k.DatabaseSchemas(r.Context())
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, spec.EngineSchemas{Contract: spec.DoorVersion, Schemas: append([]spec.HeldSchema{}, got...)})
	})
	mux.HandleFunc("POST "+spec.EngineDatabaseSizesPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineSizesAsk
		if !read(w, r, &m, &m.Contract) {
			return
		}
		sizes, err := k.Sizes()
		out := spec.EngineSizes{Contract: spec.DoorVersion, Sizes: []spec.DatabaseSize{}}
		if err == nil {
			var got []spec.DatabaseSize
			got, err = sizes.DatabaseSizes(r.Context(), m.Machine, m.Since)
			out.Sizes = append(out.Sizes, got...)
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, out)
	})
}
