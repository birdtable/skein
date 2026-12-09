// Package ntfy is the ntfy operator channel: one HTTP
// POST to a topic URL on a server the person runs on the tailnet
// (docs.ntfy.sh/publish), no token, the tailnet the lock. Claude's own
// Remote Control push already covers a prompt the moment it opens, so
// skein never pushes a second time for that. It is never called from
// the hook, whose fast path has no network.
package ntfy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Timeout bounds one post: a notifier that hangs must not hold the round.
const Timeout = 5 * time.Second

// Ntfy posts to an ntfy topic URL: the body is the message, and the Title,
// Priority and Tags headers say the rest.
type Ntfy struct {
	URL    string
	Client *http.Client
}

// Name is ntfy.
func (Ntfy) Name() string { return "ntfy" }

// Routes is the one topic the URL names.
func (t Ntfy) Routes() []spec.Route { return []spec.Route{{Kind: "topic", Addr: t.URL}} }

// Send posts note once to route's topic URL, or the configured one for the
// zero route. ntfy shows no buttons, so buttons are not sent. A failure is
// the caller's to log and retry next round.
func (t Ntfy) Send(ctx context.Context, route spec.Route, note spec.Note, _ []spec.Button) (spec.Delivery, error) {
	url := route.Addr
	if url == "" {
		url = t.URL
	}
	if url == "" {
		return spec.Delivery{}, spec.ErrNoRoute
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(note.Body))
	if err != nil {
		return spec.Delivery{}, errors.New("the ntfy channel's address is not one skein can post to")
	}
	req.Header.Set("Title", oneLine(note.Title))
	if note.Priority > 0 {
		req.Header.Set("Priority", strconv.Itoa(min(note.Priority, 5)))
	}
	if len(note.Tags) > 0 {
		req.Header.Set("Tags", strings.Join(note.Tags, ","))
	}
	c := t.Client
	if c == nil {
		c = &http.Client{Timeout: Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	resp, err := c.Do(req)
	if err != nil {
		return spec.Delivery{}, unreached(err)
	}
	defer resp.Body.Close()                                       //nolint:errcheck // read only
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10)) //nolint:errcheck // drained for reuse
	if resp.StatusCode/100 != 2 {
		return spec.Delivery{}, fmt.Errorf("the ntfy channel answered %s", resp.Status)
	}
	return spec.Delivery{Route: spec.Route{Kind: "topic", Addr: url}}, nil
}

// unreached is a post that got no answer, without the topic's URL: anyone
// who has it can read and post to the topic, and a send's error is said by
// status, doctor and the view, and pasted on from there.
func unreached(err error) error {
	if ue, ok := errors.AsType[*url.Error](err); ok {
		err = ue.Err
	}
	return fmt.Errorf("the ntfy channel could not be reached: %w", err)
}

func oneLine(s string) string { return strings.NewReplacer("\n", " ", "\r", " ").Replace(s) }
