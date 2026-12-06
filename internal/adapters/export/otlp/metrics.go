package otlp

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"
)

// MetricsPath is where the gzipped body is posted, under the collector's base URL.
const MetricsPath = "/v1/metrics"

// A Call is one row of api_calls, as the metrics read it: the same row the call's span reads.
// A count not read is nil and adds nothing, never 0 (R5).
type Call struct {
	ID         string
	Agent      string
	Model      string
	At         time.Time
	DurationMs *int64
	TokensIn   *int64
	TokensOut  *int64
	CacheRead  *int64
	CacheWrite *int64
}

// A Cost is one row of cost_lines: one cause's share of one step's cost.
type Cost struct {
	StepID     string
	CauseKind  string // work, engine or team
	Method     string // exact, measured, apportioned or estimated
	TokensIn   int64
	TokensOut  int64
	CacheRead  int64
	CacheWrite int64
}

// tokens is a cost line's whole share: what it counts of every kind.
func (c Cost) tokens() int64 { return c.TokensIn + c.TokensOut + c.CacheRead + c.CacheWrite }

// The OTLP/HTTP JSON shapes, only as far as these metrics use them. 64-bit integers are strings
// in OTLP's JSON mapping.
type (
	kv struct {
		Key   string `json:"key"`
		Value struct {
			S string `json:"stringValue"`
		} `json:"value"`
	}
	point struct {
		Attributes []kv    `json:"attributes"`
		Start      string  `json:"startTimeUnixNano"`
		Time       string  `json:"timeUnixNano"`
		Count      string  `json:"count,omitempty"`
		Sum        float64 `json:"sum,omitempty"`
		AsInt      string  `json:"asInt,omitempty"`
	}
	histogram struct {
		Points      []point `json:"dataPoints"`
		Temporality int     `json:"aggregationTemporality"`
	}
	sum struct {
		Points      []point `json:"dataPoints"`
		Temporality int     `json:"aggregationTemporality"`
		Monotonic   bool    `json:"isMonotonic"`
	}
	metric struct {
		Name string     `json:"name"`
		Unit string     `json:"unit"`
		Hist *histogram `json:"histogram,omitempty"`
		Sum  *sum       `json:"sum,omitempty"`
	}
)

// The four metrics' names, the rows of names.go.
//
//nolint:gosec // metric names; "token" is the unit counted, not a credential
const (
	metricTokenUsage = "gen_ai.client.token.usage"
	metricDuration   = "gen_ai.client.operation.duration"
	metricCost       = "skein.cost"
	metricOverhead   = "skein.overhead.tokens"
)

const (
	deltaTemporality = 1
	unitToken        = "{token}"
)

func mAttr(k, v string) kv {
	a := kv{Key: k}
	a.Value.S = v
	return a
}

// acc folds values that share their attributes into one point.
type acc struct {
	attrs []kv
	count int64
	sum   float64
	ints  int64
}

type accs struct {
	order []string
	by    map[string]*acc
}

func (a *accs) add(v float64, n int64, attrs ...kv) {
	var kb strings.Builder
	for _, x := range attrs {
		kb.WriteString(x.Key + "=" + x.Value.S + ";")
	}
	key := kb.String()
	if a.by == nil {
		a.by = map[string]*acc{}
	}
	p, ok := a.by[key]
	if !ok {
		p = &acc{attrs: attrs}
		a.by[key] = p
		a.order = append(a.order, key)
	}
	p.count++
	p.sum += v
	p.ints += n
}

func (a *accs) points(start, end time.Time, ints bool) []point {
	sort.Strings(a.order)
	out := make([]point, 0, len(a.order))
	for _, k := range a.order {
		p := a.by[k]
		pt := point{Attributes: p.attrs, Start: mNano(start), Time: mNano(end)}
		if ints {
			pt.AsInt = strconv.FormatInt(p.ints, 10)
		} else {
			pt.Count = strconv.FormatInt(p.count, 10)
			pt.Sum = p.sum
		}
		out = append(out, pt)
	}
	return out
}

func mNano(t time.Time) string { return strconv.FormatInt(t.UnixNano(), 10) }

// EncodeMetrics writes the OTLP/HTTP JSON body of an ExportMetricsServiceRequest for the calls and
// cost lines of one period, from start to end. The token usage and duration histograms read the
// calls; skein.cost and skein.overhead.tokens read the cost lines. A call's four token counts
// are four points of one metric by gen_ai.token.type, cache reads and writes included, so the
// points' sums are the period's total of every token the calls counted.
func EncodeMetrics(project string, calls []Call, costs []Cost, start, end time.Time) ([]byte, error) {
	var usage, dur, cost, over accs
	for _, c := range calls {
		model := c.Model
		base := []kv{mAttr("gen_ai.operation.name", "chat"), mAttr("gen_ai.request.model", model)}
		for _, t := range []struct {
			typ string
			n   *int64
		}{{"input", c.TokensIn}, {"output", c.TokensOut}, {"cache_read", c.CacheRead}, {"cache_write", c.CacheWrite}} {
			if t.n != nil {
				usage.add(float64(*t.n), *t.n, append(append([]kv{}, base...), mAttr("gen_ai.token.type", t.typ))...)
			}
		}
		if c.DurationMs != nil {
			dur.add(float64(*c.DurationMs)/1000, 0, base...)
		}
	}
	for _, c := range costs {
		a := []kv{mAttr("skein.cause_kind", c.CauseKind), mAttr("skein.method", c.Method)}
		cost.add(0, c.tokens(), a...)
		if c.CauseKind == "engine" {
			over.add(0, c.tokens(), a...)
		}
	}
	ms := []metric{
		{Name: metricTokenUsage, Unit: unitToken, Hist: &histogram{usage.points(start, end, false), deltaTemporality}},
		{Name: metricDuration, Unit: "s", Hist: &histogram{dur.points(start, end, false), deltaTemporality}},
		{Name: metricCost, Unit: unitToken, Sum: &sum{cost.points(start, end, true), deltaTemporality, true}},
		{Name: metricOverhead, Unit: unitToken, Sum: &sum{over.points(start, end, true), deltaTemporality, true}},
	}
	body := map[string]any{"resourceMetrics": []any{map[string]any{
		"resource":     map[string]any{"attributes": []kv{mAttr("service.name", "skein"), mAttr("skein.project", project)}},
		"scopeMetrics": []any{map[string]any{"scope": map[string]string{"name": "skein"}, "metrics": ms}},
	}}}
	return json.Marshal(body)
}

// Gzip is the body as the collector takes it, with Content-Encoding: gzip.
func Gzip(b []byte) ([]byte, error) {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(b); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
