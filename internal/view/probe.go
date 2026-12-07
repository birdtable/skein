package view

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
)

// Probe asks whether a skein view already answers on addr: its health, or
// ErrOther when something else answers there, or the dial's error.
func Probe(addr string) (api.Health, error) {
	c := http.Client{Timeout: time.Second}
	resp, err := c.Get("http://" + addr + api.RouteHealth) //nolint:noctx // a one-second probe of our own address
	if err != nil {
		return api.Health{}, err
	}
	defer resp.Body.Close() //nolint:errcheck // read only: a close loses nothing
	var h api.Health
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&h); err != nil || h.Name != "skein" {
		return api.Health{}, ErrOther
	}
	return h, nil
}

// Prober asks whether a skein view answers on addr, as Probe does: a
// command takes one so a test hands it a fake and dials no port.
type Prober func(addr string) (api.Health, error)

// Ask is p's answer for addr, and Probe's when p is nil.
func (p Prober) Ask(addr string) (api.Health, error) {
	if p == nil {
		return Probe(addr)
	}
	return p(addr)
}

// ErrOther is a port held by something that is not skein.
var ErrOther = errors.New("it answers, and not as skein")

// AwaitFree waits until nothing answers on addr, asking again every
// interval, and tells held once, the first time something does. It is false
// when ctx ends first.
func (p Prober) AwaitFree(ctx context.Context, addr string, every time.Duration, held func()) bool {
	for told := false; ; {
		if _, err := p.Ask(addr); Refused(err) {
			return true
		}
		if !told {
			held()
			told = true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(every):
		}
	}
}

// Refused is a probe that found nothing listening.
func Refused(err error) bool {
	var op interface{ Timeout() bool }
	if errors.As(err, &op) && op.Timeout() {
		return false
	}
	return err != nil && !errors.Is(err, ErrOther)
}
