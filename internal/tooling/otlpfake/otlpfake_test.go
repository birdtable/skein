package otlpfake_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/otlpfake"
)

const twoResources = `{"resourceSpans":[
 {"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"a"}}]},
  "scopeSpans":[{"spans":[{"name":"first","traceId":"5b8efff798038103d269b633813fc60c","spanId":"eee19b7ec3c1b174"}]}]},
 {"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"b"}}]},
  "scopeSpans":[{"spans":[{"name":"second","traceId":"5b8efff798038103d269b633813fc60c","spanId":"eee19b7ec3c1b175"}]}]}]}`

const twoMetricResources = `{"resourceMetrics":[
 {"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"a"}}]},
  "scopeMetrics":[{"metrics":[{"name":"m1","sum":{"dataPoints":[{"asInt":"3"}],"isMonotonic":true,"aggregationTemporality":2}}]}]},
 {"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"b"}}]},
  "scopeMetrics":[{"metrics":[{"name":"m2","gauge":{"dataPoints":[{"asDouble":1.5}]}}]}]}]}`

func post(t *testing.T, c *http.Client, url, body string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer secret-token")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	// A connection goes back to the idle pool, and so can be reused, only once the
	// body is read to its end and closed.
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		t.Fatal(err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode
}

func TestCollectorDecodesEveryResourceOfASpanBatch(t *testing.T) {
	t.Parallel()
	col := otlpfake.New(t)
	if got := post(t, http.DefaultClient, col.URL()+otlpfake.TracesPath, twoResources); got != http.StatusOK {
		t.Fatalf("status %d, rejected %v", got, col.Rejected())
	}
	batches := col.Traces()
	if len(batches) != 1 || len(batches[0].ResourceSpans) != 2 {
		t.Fatalf("got %d batches, want 1 holding 2 resources", len(batches))
	}
	if n := batches[0].ResourceSpans[1].ScopeSpans[0].Spans[0].Name; n != "second" {
		t.Errorf("second resource's span is %q, want second", n)
	}
}

func TestCollectorDecodesEveryResourceOfAMetricBatch(t *testing.T) {
	t.Parallel()
	col := otlpfake.New(t)
	if got := post(t, http.DefaultClient, col.URL()+otlpfake.MetricsPath, twoMetricResources); got != http.StatusOK {
		t.Fatalf("status %d, rejected %v", got, col.Rejected())
	}
	batches := col.Metrics()
	if len(batches) != 1 || len(batches[0].ResourceMetrics) != 2 {
		t.Fatalf("got %d batches, want 1 holding 2 resources", len(batches))
	}
	if n := batches[0].ResourceMetrics[1].ScopeMetrics[0].Metrics[0].Name; n != "m2" {
		t.Errorf("second resource's metric is %q, want m2", n)
	}
}

func TestCollectorRefusesAMisspeltField(t *testing.T) {
	t.Parallel()
	col := otlpfake.New(t)
	bad := strings.Replace(twoResources, `"scopeSpans"`, `"scopeSpanz"`, 1)
	if got := post(t, http.DefaultClient, col.URL()+otlpfake.TracesPath, bad); got != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", got)
	}
	if len(col.Traces()) != 0 || len(col.Rejected()) != 1 || !strings.Contains(col.Rejected()[0], "scopeSpanz") {
		t.Errorf("kept %d batches, rejected %v", len(col.Traces()), col.Rejected())
	}
	badMetric := strings.Replace(twoMetricResources, `"isMonotonic"`, `"isMonotonicc"`, 1)
	if got := post(t, http.DefaultClient, col.URL()+otlpfake.MetricsPath, badMetric); got != http.StatusBadRequest {
		t.Fatalf("metric status %d, want 400", got)
	}
}

// A client is a TCP connection, counted by the server's ConnState: a client that keeps
// its connection alive and posts twice is one, and a second client is a second.
func TestCollectorCountsOneConnectionPerClient(t *testing.T) {
	t.Parallel()
	col := otlpfake.New(t)
	if col.Connections() != 0 {
		t.Fatalf("connections %d before any client", col.Connections())
	}
	for range 2 {
		c := &http.Client{Transport: &http.Transport{MaxConnsPerHost: 1}}
		for range 2 {
			post(t, c, col.URL()+otlpfake.TracesPath, twoResources)
		}
		c.CloseIdleConnections()
	}
	if got := col.Connections(); got != 2 {
		t.Errorf("connections %d, want 2 (two clients, two posts each)", got)
	}
}

func TestCollectorKeepsHeaderNamesNeverValues(t *testing.T) {
	t.Parallel()
	col := otlpfake.New(t)
	post(t, http.DefaultClient, col.URL()+otlpfake.TracesPath, twoResources)
	got := strings.Join(col.Headers(), ",")
	if !strings.Contains(got, "Authorization") || strings.Contains(got, "secret-token") {
		t.Errorf("headers %q: want the name Authorization and no value", got)
	}
}
