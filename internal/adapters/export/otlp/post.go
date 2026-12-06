package otlp

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Timeout bounds one post: an export that hangs must not hold the round that called it.
const Timeout = 10 * time.Second

// TracesPath is where OTLP/HTTP takes spans, under the endpoint machine.toml names.
const TracesPath = "/v1/traces"

// A Sink is a collector skein posts to. skein only dials out, holds no credential and embeds no
// address (R6): Endpoint and every header come from machine.toml, and a header that carries a
// token is the person's own.
type Sink struct {
	Endpoint string            // the collector's base URL, no path
	Headers  map[string]string // sent as given
	Client   *http.Client      // nil: one with Timeout, that follows no redirect
}

// Post sends body, an OTLP/HTTP JSON request from Spans, gzipped, to the endpoint's TracesPath.
// A non-2xx answer is an error naming the status and nothing of the reply, which may echo a
// header back. The caller decides whether to retry: the body is the same spans every time.
func (s Sink) Post(ctx context.Context, body []byte) error {
	var zipped bytes.Buffer
	zw := gzip.NewWriter(&zipped)
	if _, err := zw.Write(body); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	url := strings.TrimRight(s.Endpoint, "/") + TracesPath
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, &zipped)
	if err != nil {
		return fmt.Errorf("otlp endpoint: %w", err)
	}
	for k, v := range s.Headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")
	c := s.Client
	if c == nil {
		c = &http.Client{Timeout: Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("otlp post: %w", err)
	}
	defer resp.Body.Close()                                       //nolint:errcheck // read only
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10)) //nolint:errcheck // drained for reuse
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("otlp collector answered %s", resp.Status)
	}
	return nil
}
