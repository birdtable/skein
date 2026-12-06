package otlp

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
)

// The rows come in as values, read by the caller from the index's runs, api_calls and tool_calls
// tables (schema/record: tables_asked.go, tables_calls.go); this package imports no index. A
// column that may be unread is a pointer, and nil is left out of the span, never written as 0
// (R5). Times are Unix milliseconds, as the tables hold them.

// A Run is one runs row.
type Run struct {
	ID        string
	Project   string
	Agent     string
	Machine   string
	WorkItem  *string
	StartedAt int64
	EndedAt   *int64
	Outcome   *string // outcome_kind
}

// An APICall is one api_calls row.
type APICall struct {
	ID             string
	SessionID      string
	At             int64
	Model          *string
	RequestedModel *string
	StopReason     *string
	DurationMS     *int64
	TokensIn       *int64
	TokensOut      *int64
	ReasoningOut   *int64
	CacheRead      *int64
	CacheWrite     *int64
	Prompt         Content // the call's prompt: only its digest and size leave
}

// A ToolCall is one tool_calls row.
type ToolCall struct {
	ID        string
	APICallID *string
	SessionID string
	At        int64
	Tool      string
	MCPServer *string
	OK        *bool
	EndedAt   *int64
	Input     Content // the tool's input: only its digest and size leave
	Output    Content // the tool's output: only its digest and size leave
}

// scopeName is the instrumentation scope the spans carry.
const scopeName = "skein"

// span kinds, from the OTLP trace proto.
const (
	kindInternal = 1
	kindClient   = 3
)

type value struct {
	String *string `json:"stringValue,omitempty"`
	Int    *string `json:"intValue,omitempty"` // OTLP/JSON writes a 64-bit integer as a string
	Bool   *bool   `json:"boolValue,omitempty"`
}

type attr struct {
	Key   string `json:"key"`
	Value value  `json:"value"`
}

type span struct {
	TraceID      string `json:"traceId"`
	SpanID       string `json:"spanId"`
	ParentSpanID string `json:"parentSpanId,omitempty"`
	Name         string `json:"name"`
	Kind         int    `json:"kind"`
	Start        string `json:"startTimeUnixNano"`
	End          string `json:"endTimeUnixNano"`
	Attrs        []attr `json:"attributes"`
}

// attrs builds a span's attributes in the order they are added, leaving out what was not read.
// Each setter takes one class (redact.go): a key of another class, or with none, is an error
// that Spans returns, so a free-text column cannot be added by taking the wrong setter.
type attrs struct {
	list []attr
	err  error
}

func (a *attrs) want(key string, c Class) bool {
	if got, ok := ClassOf(key); !ok || got != c {
		a.err = fmt.Errorf("otlp: attribute %q is not of class %s", key, c)
		return false
	}
	return true
}

func (a *attrs) str(key, v string) {
	if a.want(key, ClassIdent) {
		a.list = append(a.list, attr{key, value{String: &v}})
	}
}

func (a *attrs) strp(key string, v *string) {
	if v != nil && *v != "" {
		a.str(key, *v)
	}
}

func (a *attrs) intp(key string, v *int64) {
	if v != nil && a.want(key, ClassNumber) {
		s := strconv.FormatInt(*v, 10)
		a.list = append(a.list, attr{key, value{Int: &s}})
	}
}

func (a *attrs) boolp(key string, v *bool) {
	if v != nil && a.want(key, ClassBool) {
		a.list = append(a.list, attr{key, value{Bool: v}})
	}
}

// content adds what may leave of c under prefix.digest and prefix.size, and nothing for a
// content that is redacted, a pointer or unknown.
func (a *attrs) content(prefix string, c Content) {
	digest, size, hasDigest, hasSize := c.Exported()
	if hasDigest && a.want(prefix+".digest", ClassDigest) {
		a.list = append(a.list, attr{prefix + ".digest", value{String: &digest}})
	}
	if hasSize {
		a.intp(prefix+".size", &size)
	}
}

func nano(ms int64) string { return strconv.FormatInt(ms*1_000_000, 10) }

// Spans is the OTLP/HTTP JSON body of a trace service request for one run: the root span
// "invoke_agent <agent>", a child "chat <model>" per model call and a child "execute_tool <tool>"
// per tool use. Every id comes from the run's ULID and each row's own id, so the same rows give
// the same bytes and a resend is the same spans. A tool use hangs under its model call when it
// names one that is in calls, else under the root.
func Spans(r Run, calls []APICall, tools []ToolCall) ([]byte, error) {
	trace := TraceID(r.ID)
	root := SpanID(trace, "run")
	end := r.StartedAt
	var out []span

	apis := append([]APICall(nil), calls...)
	sort.SliceStable(apis, func(i, j int) bool {
		return apis[i].At < apis[j].At || apis[i].At == apis[j].At && apis[i].ID < apis[j].ID
	})
	known := map[string]string{}
	for _, c := range apis {
		sp, to, err := chatSpan(trace, root, c)
		if err != nil {
			return nil, err
		}
		known[c.ID] = sp.SpanID
		end = max(end, to)
		out = append(out, sp)
	}

	uses := append([]ToolCall(nil), tools...)
	sort.SliceStable(uses, func(i, j int) bool {
		return uses[i].At < uses[j].At || uses[i].At == uses[j].At && uses[i].ID < uses[j].ID
	})
	for _, t := range uses {
		parent := root
		if t.APICallID != nil && known[*t.APICallID] != "" {
			parent = known[*t.APICallID]
		}
		sp, to, err := toolSpan(trace, parent, t)
		if err != nil {
			return nil, err
		}
		end = max(end, to)
		out = append(out, sp)
	}

	if r.EndedAt != nil {
		end = max(end, *r.EndedAt)
	}
	var ra attrs
	ra.str("gen_ai.operation.name", "invoke_agent")
	ra.str("gen_ai.agent.name", r.Agent)
	ra.str("skein.run.id", r.ID)
	ra.str("skein.project", r.Project)
	ra.str("skein.machine", r.Machine)
	ra.strp("skein.work_item", r.WorkItem)
	ra.strp("skein.outcome", r.Outcome)
	if ra.err != nil {
		return nil, ra.err
	}
	spans := append([]span{{trace, root, "", "invoke_agent " + r.Agent, kindInternal, nano(r.StartedAt), nano(end), ra.list}}, out...)

	var res attrs
	res.str("service.name", "skein")
	if res.err != nil {
		return nil, res.err
	}
	body := map[string]any{"resourceSpans": []any{map[string]any{
		"resource":   map[string]any{"attributes": res.list},
		"scopeSpans": []any{map[string]any{"scope": map[string]string{"name": scopeName}, "spans": spans}},
	}}}
	return json.MarshalIndent(body, "", "  ")
}

// chatSpan is a model call's span and its end, in milliseconds.
func chatSpan(trace, root string, c APICall) (span, int64, error) {
	model := ""
	if c.Model != nil {
		model = *c.Model
	}
	var a attrs
	a.str("gen_ai.operation.name", "chat")
	a.strp("gen_ai.request.model", c.RequestedModel)
	a.strp("gen_ai.response.model", c.Model)
	a.str("gen_ai.conversation.id", c.SessionID)
	a.intp("gen_ai.usage.input_tokens", c.TokensIn)
	a.intp("gen_ai.usage.output_tokens", c.TokensOut)
	a.intp("skein.usage.reasoning_tokens", c.ReasoningOut)
	a.intp("skein.usage.cache_read_tokens", c.CacheRead)
	a.intp("skein.usage.cache_write_tokens", c.CacheWrite)
	a.strp("skein.stop_reason", c.StopReason)
	a.content("skein.prompt", c.Prompt)
	to := c.At
	if c.DurationMS != nil {
		to += *c.DurationMS
	}
	return span{trace, SpanID(trace, "api:"+c.ID), root, "chat " + model, kindClient, nano(c.At), nano(to), a.list}, to, a.err
}

// toolSpan is a tool use's span under parent, and its end, in milliseconds.
func toolSpan(trace, parent string, t ToolCall) (span, int64, error) {
	var a attrs
	a.str("gen_ai.operation.name", "execute_tool")
	a.str("gen_ai.tool.name", t.Tool)
	a.str("gen_ai.conversation.id", t.SessionID)
	a.strp("skein.tool.mcp_server", t.MCPServer)
	a.boolp("skein.tool.ok", t.OK)
	a.content("skein.tool.input", t.Input)
	a.content("skein.tool.output", t.Output)
	to := t.At
	if t.EndedAt != nil {
		to = *t.EndedAt
	}
	return span{trace, SpanID(trace, "tool:"+t.ID), parent, "execute_tool " + t.Tool, kindInternal, nano(t.At), nano(to), a.list}, to, a.err
}
