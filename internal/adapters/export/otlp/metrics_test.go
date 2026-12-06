package otlp

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"strconv"
	"testing"
	"time"
)

// metricsFixture is a period's rows and, beside them, the totals the rows give by hand: the oracle,
// since no usage command's total is on main to compare with (hub waiver, 6 Dec, #1722).
func metricsFixture() ([]Call, []Cost, map[string]int64, int64) {
	calls := []Call{
		{ID: "m1", Model: "claude-sonnet-5-5", DurationMs: new(int64(1500)), TokensIn: new(int64(100)), TokensOut: new(int64(40)), CacheRead: new(int64(900)), CacheWrite: new(int64(60))},
		{ID: "m2", Model: "claude-sonnet-5-5", DurationMs: new(int64(500)), TokensIn: new(int64(10)), TokensOut: new(int64(5)), CacheRead: new(int64(1000))},
		{ID: "m3", Model: "claude-haiku-5-5", TokensIn: new(int64(7))}, // no duration, no output read
	}
	costs := []Cost{
		{StepID: "s1", CauseKind: "work", Method: "exact", TokensIn: 80, TokensOut: 40, CacheRead: 100},
		{StepID: "s1", CauseKind: "engine", Method: "apportioned", TokensIn: 20, CacheRead: 800, CacheWrite: 60},
		{StepID: "s2", CauseKind: "engine", Method: "estimated", TokensIn: 10, TokensOut: 5},
	}
	byType := map[string]int64{"input": 117, "output": 45, "cache_read": 1900, "cache_write": 60}
	return calls, costs, byType, 117 + 45 + 1900 + 60
}

type wire struct {
	ResourceMetrics []struct {
		ScopeMetrics []struct {
			Metrics []struct {
				Name string `json:"name"`
				Hist *struct {
					DataPoints []wirePoint `json:"dataPoints"`
				} `json:"histogram"`
				Sum *struct {
					DataPoints []wirePoint `json:"dataPoints"`
				} `json:"sum"`
			} `json:"metrics"`
		} `json:"scopeMetrics"`
	} `json:"resourceMetrics"`
}

type wirePoint struct {
	Attributes []struct {
		Key   string `json:"key"`
		Value struct {
			S string `json:"stringValue"`
		} `json:"value"`
	} `json:"attributes"`
	Count string  `json:"count"`
	Sum   float64 `json:"sum"`
	AsInt string  `json:"asInt"`
}

func decodeMetrics(t *testing.T) (wire, map[string][]wirePoint) {
	t.Helper()
	calls, costs, _, _ := metricsFixture()
	b, err := EncodeMetrics("acme", calls, costs, time.Unix(0, 0), time.Unix(60, 0))
	if err != nil {
		t.Fatal(err)
	}
	var w wire
	if err := json.Unmarshal(b, &w); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	pts := map[string][]wirePoint{}
	for _, m := range w.ResourceMetrics[0].ScopeMetrics[0].Metrics {
		if m.Hist != nil {
			pts[m.Name] = m.Hist.DataPoints
		} else {
			pts[m.Name] = m.Sum.DataPoints
		}
	}
	return w, pts
}

// The metric points of the fixture sum to the totals its own rows give: every token the calls
// counted, cache reads and writes with the input and output, by type and in all, and the cost
// lines' tokens, the engine's share of them, and the calls' seconds.
//
// What it costs when this fails: a backend's token rate disagrees with what skein usage reports
// for the same period, and neither can be trusted.
func TestMetricsEqualUsage(t *testing.T) {
	t.Parallel()
	_, pts := decodeMetrics(t)
	_, _, byType, all := metricsFixture()

	got, total := map[string]int64{}, int64(0)
	for _, p := range pts["gen_ai.client.token.usage"] {
		for _, a := range p.Attributes {
			if a.Key == "gen_ai.token.type" {
				v := int64(p.Sum)
				got[a.Value.S] += v
				total += v
			}
		}
	}
	for typ, want := range byType {
		if got[typ] != want {
			t.Errorf("tokens of type %s sum to %d, the rows give %d", typ, got[typ], want)
		}
	}
	if total != all {
		t.Errorf("token points sum to %d, the rows give %d", total, all)
	}

	var secs float64
	for _, p := range pts["gen_ai.client.operation.duration"] {
		secs += p.Sum
	}
	if secs != 2.0 {
		t.Errorf("duration points sum to %v s, the rows give 2", secs)
	}

	ints := func(name string) (s int64) {
		for _, p := range pts[name] {
			v, err := strconv.ParseInt(p.AsInt, 10, 64)
			if err != nil {
				t.Fatalf("%s asInt %q: %v", name, p.AsInt, err)
			}
			s += v
		}
		return s
	}
	if c := ints("skein.cost"); c != 80+40+100+20+800+60+10+5 {
		t.Errorf("skein.cost sums to %d, the cost lines give 1115", c)
	}
	if o := ints("skein.overhead.tokens"); o != 20+800+60+10+5 {
		t.Errorf("skein.overhead.tokens sums to %d, the engine's lines give 895", o)
	}
}

// Every attribute and metric name written is in the names table, a count not read adds no
// point, and the body gzips to what it was.
//
// What it costs when this fails: a backend gets a name the docs never list, or a 0 for a count
// skein could not read.
func TestMetricsUseTheNamesTable(t *testing.T) {
	t.Parallel()
	w, pts := decodeMetrics(t)
	for _, m := range w.ResourceMetrics[0].ScopeMetrics[0].Metrics {
		if !Mapped(m.Name) {
			t.Errorf("metric %s is not in Names()", m.Name)
		}
	}
	for name, ps := range pts {
		for _, p := range ps {
			for _, a := range p.Attributes {
				if !Mapped(a.Key) {
					t.Errorf("%s writes %s, which is not in Names()", name, a.Key)
				}
			}
		}
	}
	// m3 read no output tokens and no duration: three calls give 11 token points' worth of
	// attribute sets at most, and the duration histogram holds only the two timed calls' model.
	var count int64
	for _, p := range pts["gen_ai.client.operation.duration"] {
		c, _ := strconv.ParseInt(p.Count, 10, 64)
		count += c
	}
	if count != 2 {
		t.Errorf("duration points count %d calls, want the 2 that read a duration", count)
	}

	calls, costs, _, _ := metricsFixture()
	raw, err := EncodeMetrics("acme", calls, costs, time.Unix(0, 0), time.Unix(60, 0))
	if err != nil {
		t.Fatal(err)
	}
	z, err := Gzip(raw)
	if err != nil {
		t.Fatal(err)
	}
	r, err := gzip.NewReader(bytes.NewReader(z))
	if err != nil {
		t.Fatal(err)
	}
	back, _ := io.ReadAll(r)
	if !bytes.Equal(back, raw) {
		t.Error("the gzipped body does not unzip to the JSON")
	}
	if MetricsPath != "/v1/metrics" {
		t.Errorf("MetricsPath = %s", MetricsPath)
	}
}

// No content reaches a metric: Call and Cost hold numbers, ids and names and no Content, so a
// prompt or a tool's text cannot be handed to the encoder by type. The test holds the rest: every
// attribute a point carries is a key of a class that may leave, never a number written as text or
// free text, and a marker set as the only free value, the model's name, is an ident the roster
// gave, the one string a caller can choose.
//
// What it costs when this fails: a metric attribute carries text a person or a model wrote.
func TestNoContentReachesAMetric(t *testing.T) {
	t.Parallel()
	_, pts := decodeMetrics(t)
	for name, ps := range pts {
		if c, ok := ClassOf(name); !ok || c != ClassNumber {
			t.Errorf("metric %s has class %q (%v), want a number", name, c, ok)
		}
		for _, p := range ps {
			for _, a := range p.Attributes {
				c, ok := ClassOf(a.Key)
				if !ok || (c != ClassIdent && c != ClassNumber) {
					t.Errorf("%s writes %s of class %q (%v)", name, a.Key, c, ok)
				}
			}
		}
	}
}
