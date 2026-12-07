package engineclient

import (
	"context"
	"net/http"
	"net/url"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.GivenCopies = Client{}

// PutGiven sends what project's Host on machine was given to the engine,
// which its fleet's one writer commits: each kind that is not nil replaces
// what the fleet holds of it. A put that is not whole, or names no machine,
// is refused here, before the socket, as the engine would refuse it.
func (c Client) PutGiven(ctx context.Context, project, machine string, g spec.Given) error {
	if err := g.Check(project, machine); err != nil {
		return err
	}
	m := spec.EngineGivenOf(project, g)
	m.Machine = machine
	return c.write(ctx, spec.EngineGivenPath, m)
}

// LastGiven is what the engine holds for project: a kind with no rows is
// nil, unread.
func (c Client) LastGiven(ctx context.Context, project string) (spec.Given, error) {
	var m spec.EngineGiven
	if err := c.call(ctx, http.MethodGet, spec.EngineGivenPath+"?"+url.Values{spec.EngineFleetQuery: {project}}.Encode(), nil, &m); err != nil {
		return spec.Given{}, err
	}
	if err := contract(m.Contract); err != nil {
		return spec.Given{}, err
	}
	return m.Given(), nil
}
