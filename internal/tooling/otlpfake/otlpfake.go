// Package otlpfake is a fake OTLP/HTTP collector for tests: a receiver on a
// loopback port that decodes the JSON skein exports, traces at /v1/traces and
// metrics at /v1/metrics, with the official OTLP proto types (#2600).
// skein encodes that JSON itself and links no OpenTelemetry SDK (#2597), so the
// collector is what holds the encoding to the schema: it decodes strictly and
// refuses a field the schema does not have, so a misspelt one fails the test
// that sent it.
//
// It is for tests only: no package of cmd/skein's build imports it, which
// internal/tooling/repo's TestTheBinaryLinksNoOpenTelemetryNorGrpcNorProtobuf
// holds, since it carries protobuf.
//
// The export requests are read as trace/v1's TracesData and metrics/v1's
// MetricsData, which have the same field, resource_spans and resource_metrics,
// at the same number as ExportTraceServiceRequest and
// ExportMetricsServiceRequest, so JSON and wire both read the same; the
// collector service packages carry gRPC, which go.mod does not.
package otlpfake

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	metricspb "go.opentelemetry.io/proto/otlp/metrics/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// The paths OTLP/HTTP posts to.
const (
	TracesPath  = "/v1/traces"
	MetricsPath = "/v1/metrics"
)

// A Collector is a fake collector listening on loopback until its test ends.
type Collector struct {
	srv *httptest.Server

	mu       sync.Mutex
	traces   []*tracepb.TracesData
	metrics  []*metricspb.MetricsData
	headers  map[string]bool
	rejected []string
	conns    int
}

// New starts a collector, closed when t ends.
func New(t testing.TB) *Collector {
	t.Helper()
	c := &Collector{headers: map[string]bool{}}
	c.srv = httptest.NewUnstartedServer(http.HandlerFunc(c.serve))
	// A client is a TCP connection: a client that keeps its connection alive
	// and posts three times is one, and a second client is a second.
	c.srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			c.mu.Lock()
			c.conns++
			c.mu.Unlock()
		}
	}
	c.srv.Start()
	t.Cleanup(c.srv.Close)
	return c
}

// URL is the collector's base URL, such as http://127.0.0.1:41234.
func (c *Collector) URL() string { return c.srv.URL }

// Connections is how many TCP connections the collector has accepted: one per
// client, however many requests each sent. A test that expects no sink
// asserts it is 0.
func (c *Collector) Connections() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conns
}

// Traces is every span batch received, in order.
func (c *Collector) Traces() []*tracepb.TracesData {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.traces)
}

// Metrics is every metric batch received, in order.
func (c *Collector) Metrics() []*metricspb.MetricsData {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.metrics)
}

// Headers is the name of every request header received, sorted and
// canonical, never a value: a value may be a token.
func (c *Collector) Headers() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, 0, len(c.headers))
	for h := range c.headers {
		out = append(out, h)
	}
	slices.Sort(out)
	return out
}

// Rejected is why each request the collector refused was refused, in order.
func (c *Collector) Rejected() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.rejected)
}

func (c *Collector) serve(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	for h := range r.Header {
		c.headers[h] = true
	}
	c.mu.Unlock()
	refuse := func(code int, why string) {
		c.mu.Lock()
		c.rejected = append(c.rejected, r.URL.Path+": "+why)
		c.mu.Unlock()
		http.Error(w, why, code)
	}
	if r.Method != http.MethodPost {
		refuse(http.StatusMethodNotAllowed, "method "+r.Method+", want POST")
		return
	}
	if ct, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";"); strings.TrimSpace(ct) != "application/json" {
		refuse(http.StatusUnsupportedMediaType, "content type "+r.Header.Get("Content-Type")+", want application/json")
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		refuse(http.StatusBadRequest, err.Error())
		return
	}
	var msg proto.Message
	switch r.URL.Path {
	case TracesPath:
		msg = &tracepb.TracesData{}
	case MetricsPath:
		msg = &metricspb.MetricsData{}
	default:
		refuse(http.StatusNotFound, "no such path")
		return
	}
	// DiscardUnknown is false: a field the schema does not have is an error.
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(body, msg); err != nil {
		refuse(http.StatusBadRequest, err.Error())
		return
	}
	c.mu.Lock()
	switch m := msg.(type) {
	case *tracepb.TracesData:
		c.traces = append(c.traces, m)
	case *metricspb.MetricsData:
		c.metrics = append(c.metrics, m)
	}
	c.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, "{}") //nolint:errcheck // a client that hung up has what it needs
}
