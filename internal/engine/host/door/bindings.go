package door

// Which session each agent of a fleet is: POST BindingPutPath keeps a
// binding, POST BindingMovePath gives one to an agent's new name, and POST
// BindingReadPath reads one by its agent, through the fleet's one writer, a
// row the record refuses a 400 and a fleet whose rows keep none a 500. Like
// the launches, they need no owned fleet: a put makes the fleet's database
// where there is none, and a fleet with no database has no binding to read.
// Each takes in what the fleet's hooks kept unsent first, as a hook's
// question does, so a start's read sees the session start sent before it,
// and a put or a move is made after the starts that came before it.

import (
	"context"
	"errors"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The bindings' paths.
const (
	BindingPutPath  = spec.EngineBindingPutPath
	BindingReadPath = spec.EngineBindingReadPath
	BindingMovePath = spec.EngineBindingMovePath
	BindingListPath = spec.EngineBindingListPath
)

// errNoBindings is a fleet whose rows keep no bindings.
var errNoBindings = errors.New("this fleet's database keeps no bindings")

// bindingRoutes adds the bindings' put, move and read to mux.
func bindingRoutes(mux *http.ServeMux, k Keeper) {
	into := func(ctx context.Context, fleet string) (Rows, error) { return k.Ledger(ctx, fleet, true) }
	writeInto(mux, into, BindingPutPath, maxBody, bindingHead, takenFirst(k, bindingHead, putBinding))
	writeInto(mux, into, BindingMovePath, maxBody, moveHead, takenFirst(k, moveHead, moveBinding))
	readRoute(mux, k, BindingReadPath, bindingRead)
	readRoute(mux, k, BindingListPath, bindingList)
}

// takenFirst is do, called once k has taken in its fleet's unsent events.
func takenFirst[M any](k Keeper, head func(*M) (*int, string), do func(context.Context, Rows, *M) error) func(context.Context, Rows, *M) error {
	return func(ctx context.Context, r Rows, m *M) error {
		_, fleet := head(m)
		k.TakeIn(ctx, fleet)
		return do(ctx, r, m)
	}
}

// bindings is r's bindings, or why it has none.
func bindings(r Rows) (spec.BindingRows, error) {
	b, ok := r.(spec.BindingRows)
	if !ok {
		return nil, errNoBindings
	}
	return b, nil
}

func bindingHead(m *spec.EngineBinding) (contract *int, fleet string) {
	return &m.Contract, m.Binding.Project
}

func moveHead(m *spec.EngineBindingMove) (contract *int, fleet string) { return &m.Contract, m.Project }

func putBinding(ctx context.Context, r Rows, m *spec.EngineBinding) error {
	b, err := bindings(r)
	if err != nil {
		return err
	}
	return b.PutBinding(ctx, m.Binding)
}

func moveBinding(ctx context.Context, r Rows, m *spec.EngineBindingMove) error {
	b, err := bindings(r)
	if err != nil {
		return err
	}
	return b.MoveBinding(ctx, m.Project, m.From, m.To)
}

// bindingRead is the binding of the agent m names, Found false where it
// has none, or its fleet no database.
func bindingRead(ctx context.Context, k Keeper, m spec.EngineLaunchAsk) (spec.EngineBinding, error) {
	none := spec.EngineBinding{Contract: spec.DoorVersion}
	k.TakeIn(ctx, m.Project)
	rows, err := k.Ledger(ctx, m.Project, false)
	if err != nil || rows == nil {
		return none, err
	}
	b, err := bindings(rows)
	if err != nil {
		return none, err
	}
	got, err := b.Binding(ctx, m.Project, m.Name)
	switch {
	case errors.Is(err, spec.ErrNoBinding):
		return none, nil
	case err != nil:
		return none, err
	}
	return spec.BindingOf(got), nil
}

// bindingList is every binding of the fleet m names, none where it has no
// database.
func bindingList(ctx context.Context, k Keeper, m spec.EngineLaunchAsk) (spec.EngineBindings, error) {
	none := spec.EngineBindings{Contract: spec.DoorVersion, Bindings: []spec.Binding{}}
	k.TakeIn(ctx, m.Project)
	rows, err := k.Ledger(ctx, m.Project, false)
	if err != nil || rows == nil {
		return none, err
	}
	l, ok := rows.(spec.BindingLister)
	if !ok {
		return none, errNoBindings
	}
	got, err := l.Bindings(ctx, m.Project)
	if err != nil {
		return none, err
	}
	none.Bindings = append(none.Bindings, got...)
	return none, nil
}
