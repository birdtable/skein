package door

// What a fleet's starts and runs keep of what they launched: POST
// LaunchPutPath and InstancePutPath keep a row, and POST LaunchReadPath and
// InstanceReadPath read one by name, through the fleet's one writer, a row
// the record refuses a 400 and a fleet whose rows keep none a 500. Like the
// inbox, they need no owned fleet: a put makes the fleet's database where
// there is none, and a fleet with no database has no row to read.

import (
	"context"
	"errors"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The launches' paths.
const (
	LaunchPutPath    = spec.EngineLaunchPutPath
	LaunchReadPath   = spec.EngineLaunchReadPath
	InstancePutPath  = spec.EngineInstancePutPath
	InstanceReadPath = spec.EngineInstanceReadPath
	InstanceListPath = spec.EngineInstanceListPath
)

// errNoLaunches is a fleet whose rows keep no launches.
var errNoLaunches = errors.New("this fleet's database keeps no launches")

// launchRoutes adds the launches' and instances' puts and reads to mux.
func launchRoutes(mux *http.ServeMux, k Keeper) {
	into := func(ctx context.Context, fleet string) (Rows, error) { return k.Ledger(ctx, fleet, true) }
	writeInto(mux, into, LaunchPutPath, maxBody, launchHead, putLaunch)
	writeInto(mux, into, InstancePutPath, maxBody, instanceHead, putInstance)
	readRoute(mux, k, LaunchReadPath, launchRead)
	readRoute(mux, k, InstanceReadPath, instanceRead)
	readRoute(mux, k, InstanceListPath, instanceList)
}

// readRoute answers POST path with what get reads of the row an ask names.
func readRoute[A any](mux *http.ServeMux, k Keeper, path string, get func(context.Context, Keeper, spec.EngineLaunchAsk) (A, error)) {
	askRoute(mux, k, path, func(m *spec.EngineLaunchAsk) *int { return &m.Contract }, get)
}

// askRoute answers POST path with what get reads of the rows an ask of
// type Q names, its contract where contract says.
func askRoute[Q, A any](mux *http.ServeMux, k Keeper, path string, contract func(*Q) *int, get func(context.Context, Keeper, Q) (A, error)) {
	mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
		var m Q
		if !read(w, r, &m, contract(&m)) {
			return
		}
		got, err := get(r.Context(), k, m)
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, got)
	})
}

// launches is r's launches, or why it has none.
func launches(r Rows) (spec.LaunchRows, error) {
	l, ok := r.(spec.LaunchRows)
	if !ok {
		return nil, errNoLaunches
	}
	return l, nil
}

// launchesOf is the launches of the fleet m names, nil where it has no
// database.
func launchesOf(ctx context.Context, k Keeper, m spec.EngineLaunchAsk) (spec.LaunchRows, error) {
	rows, err := k.Ledger(ctx, m.Project, false)
	if err != nil || rows == nil {
		return nil, err
	}
	return launches(rows)
}

func launchHead(m *spec.EngineLaunch) (contract *int, fleet string) { return &m.Contract, m.Project }

func instanceHead(m *spec.EngineInstance) (contract *int, fleet string) {
	return &m.Contract, m.Project
}

func putLaunch(ctx context.Context, r Rows, m *spec.EngineLaunch) error {
	l, err := launches(r)
	if err != nil {
		return err
	}
	return l.PutLaunch(ctx, m.Launch())
}

func putInstance(ctx context.Context, r Rows, m *spec.EngineInstance) error {
	l, err := launches(r)
	if err != nil {
		return err
	}
	return l.PutInstance(ctx, m.Instance())
}

// readRow is the row of m's fleet one reads, made by of, or none where
// the fleet keeps no such row.
func readRow[R, A any](ctx context.Context, k Keeper, m spec.EngineLaunchAsk, none A, one func(spec.LaunchRows) (R, bool, error), of func(R) A) (A, error) {
	l, err := launchesOf(ctx, k, m)
	if err != nil || l == nil {
		return none, err
	}
	got, ok, err := one(l)
	if err != nil || !ok {
		return none, err
	}
	return of(got), nil
}

// launchRead is the launch of the agent m names, its session empty where
// it has none.
func launchRead(ctx context.Context, k Keeper, m spec.EngineLaunchAsk) (spec.EngineLaunch, error) { //nolint:dupl // one read a row, each its own type
	none := spec.EngineLaunch{Contract: spec.DoorVersion, Project: m.Project, Agent: m.Name}
	return readRow(ctx, k, m, none, func(l spec.LaunchRows) (spec.Launch, bool, error) { return l.Launch(ctx, m.Project, m.Name) }, spec.LaunchOf)
}

// instanceRead is the instance m names, its kind empty where there is none.
func instanceRead(ctx context.Context, k Keeper, m spec.EngineLaunchAsk) (spec.EngineInstance, error) { //nolint:dupl // one read a row, each its own type
	none := spec.EngineInstance{Contract: spec.DoorVersion, Project: m.Project, Name: m.Name}
	return readRow(ctx, k, m, none, func(l spec.LaunchRows) (spec.Instance, bool, error) { return l.Instance(ctx, m.Project, m.Name) }, spec.InstanceOf)
}

// instanceList is every instance of the fleet m names, none where it has no
// database.
func instanceList(ctx context.Context, k Keeper, m spec.EngineLaunchAsk) (spec.EngineInstances, error) {
	none := spec.EngineInstances{Contract: spec.DoorVersion, Instances: []spec.EngineInstance{}}
	rows, err := k.Ledger(ctx, m.Project, false)
	if err != nil || rows == nil {
		return none, err
	}
	l, ok := rows.(spec.InstanceLister)
	if !ok {
		return none, errNoLaunches
	}
	got, err := l.Instances(ctx, m.Project)
	if err != nil {
		return none, err
	}
	for _, in := range got {
		none.Instances = append(none.Instances, spec.InstanceOf(in))
	}
	return none, nil
}
