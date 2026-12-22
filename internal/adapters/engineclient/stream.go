package engineclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

var _ spec.EngineStream = Client{}

// Follow is spec.EngineStream's through the socket: the engine's commits
// after after, one at a time, on a channel closed when ctx ends, the
// engine stops or a line can't be read. Its answer is waited for as long
// as any call's; the stream then stays open for as long as ctx. A socket
// that does not answer is ErrEngineDown, and an engine of another
// contract is refused, as on every call.
func (c Client) Follow(ctx context.Context, after spec.StreamCursor) (<-chan spec.Moved, error) {
	limit := c.timeout
	if limit == 0 {
		limit = Timeout
	}
	client, addr, err := c.client(0)
	if err != nil {
		return nil, err
	}
	path := spec.EngineStreamPath
	if after != (spec.StreamCursor{}) {
		path += "?run=" + url.QueryEscape(after.Run) + "&seq=" + strconv.FormatInt(after.Seq, 10)
	}
	sctx, end := context.WithCancel(ctx)
	answered := time.AfterFunc(limit, end) // the answer's wait; the stream's is ctx's
	req, err := http.NewRequestWithContext(sctx, http.MethodGet, "http://engine"+path, nil)
	if err != nil {
		end()
		return nil, err
	}
	resp, err := client.Do(req)
	if !answered.Stop() || err != nil {
		end()
		if err == nil {
			_ = resp.Body.Close() //nolint:errcheck // the answer came too late to read
			err = fmt.Errorf("skein-engine did not answer %s within %s", spec.EngineStreamPath, limit)
		}
		return nil, dialErr(addr, err)
	}
	if resp.StatusCode != http.StatusOK {
		defer end()
		defer func() { _ = resp.Body.Close() }() //nolint:errcheck // the refusal is read; a close that fails loses nothing
		return nil, refusal(resp, http.MethodGet, spec.EngineStreamPath)
	}
	dec := json.NewDecoder(resp.Body)
	var up spec.EngineUp
	if err := dec.Decode(&up); err != nil {
		end()
		_ = resp.Body.Close() //nolint:errcheck // the stream is given up
		return nil, fmt.Errorf("skein-engine's answer to %s is not its message: %w", spec.EngineStreamPath, err)
	}
	if err := contract(up.Contract); err != nil {
		end()
		_ = resp.Body.Close() //nolint:errcheck // the stream is given up
		return nil, err
	}
	out := make(chan spec.Moved)
	step.Go(ctx, func() {
		defer close(out)
		defer end()
		defer func() { _ = resp.Body.Close() }() //nolint:errcheck // the stream has ended; a close that fails loses nothing
		for {
			var m spec.Moved
			if dec.Decode(&m) != nil {
				return
			}
			select {
			case out <- m:
			case <-sctx.Done():
				return
			}
		}
	})
	return out, nil
}
