// Package otlp encodes a run as OTLP/HTTP JSON trace spans, in the OpenTelemetry GenAI semantic
// conventions with skein's own attributes beside them, and posts them gzipped. It
// links no OpenTelemetry SDK, exporter, gRPC or protobuf: it takes a run's rows as values and
// writes the JSON itself (#2597, #2598).
package otlp

// The attribute names are one table, here, because their home is schema/events/otlp-names.json,
// which waits on #1731 and #2562 (hub waiver, 6 Dec; #2562 stays open and moves it there).

// SemconvVersion is the OpenTelemetry semantic conventions release the gen_ai.* names are from.
const SemconvVersion = "1.45.0"

// The signals and value kinds a Name holds.
const (
	sigTrace  = "trace"
	sigMetric = "metric"
	kString   = "string"
	kInt      = "int"
	kBool     = "bool"
	// A metric row's own kind is the instrument that carries it.
	kHistogram = "histogram"
	kSum       = "sum"
)

// A Name is one attribute key the export may emit: its key, what kind of value it holds and the
// signal that emits it. A metric's rows are appended below the span rows (#2599).
type Name struct {
	Key    string
	Kind   string // kString, kInt or kBool
	Signal string // sigTrace, or a metric signal
	Note   string
}

// Names is every attribute key the export may emit, in a fixed order. A key is added here before
// any encoder writes it, and TestAttributesAreMapped holds each emitted key to this table.
func Names() []Name {
	return []Name{
		// The GenAI semantic conventions (SemconvVersion).
		{"gen_ai.operation.name", kString, sigTrace, "invoke_agent, chat or execute_tool"},
		{"gen_ai.agent.name", kString, sigTrace, "the roster's agent name"},
		{"gen_ai.request.model", kString, sigTrace, "the model the call asked for"},
		{"gen_ai.response.model", kString, sigTrace, "the model that answered"},
		{"gen_ai.usage.input_tokens", kInt, sigTrace, "tokens in, when read"},
		{"gen_ai.usage.output_tokens", kInt, sigTrace, "tokens out, when read"},
		{"gen_ai.tool.name", kString, sigTrace, "the tool, verbatim"},
		{"gen_ai.conversation.id", kString, sigTrace, "the runtime's session id"},
		// skein's own, beside them.
		{"skein.project", kString, sigTrace, "the project the run belongs to"},
		{"skein.machine", kString, sigTrace, "the machine it ran on"},
		{"skein.run.id", kString, sigTrace, "the run's ULID"},
		{"skein.work_item", kString, sigTrace, "the ticket, when the run is attributed"},
		{"skein.outcome", kString, sigTrace, "how the run ended, when it did"},
		{"skein.stop_reason", kString, sigTrace, "why the model stopped"},
		{"skein.usage.reasoning_tokens", kInt, sigTrace, "thinking tokens, when read"},
		{"skein.usage.cache_read_tokens", kInt, sigTrace, "tokens read from the cache, when read"},
		{"skein.usage.cache_write_tokens", kInt, sigTrace, "tokens written to the cache, when read"},
		{"skein.tool.mcp_server", kString, sigTrace, "the MCP server a tool belongs to"},
		{"skein.tool.ok", kBool, sigTrace, "whether the tool succeeded, when its result is read"},
		{"skein.tool.input.digest", kString, sigTrace, "the digest of a tool's input, never the input"},
		{"skein.tool.input.size", kInt, sigTrace, "bytes of a tool's input, when held"},
		{"skein.tool.output.digest", kString, sigTrace, "the digest of a tool's output, never the output"},
		{"skein.tool.output.size", kInt, sigTrace, "bytes of a tool's output, when held"},
		{"skein.prompt.digest", kString, sigTrace, "the digest of a model call's prompt, never the prompt"},
		{"skein.prompt.size", kInt, sigTrace, "bytes of a model call's prompt, when held"},
		{"service.name", kString, sigTrace, "the resource's name, skein"},
		// The metrics (#2599): each reads the rows its call's span reads.
		{metricTokenUsage, kHistogram, sigMetric, "tokens per call, by gen_ai.token.type, from api_calls"},
		{metricDuration, kHistogram, sigMetric, "seconds per call, from api_calls"},
		{metricCost, kSum, sigMetric, "tokens by cause_kind and method, from cost_lines"},
		{metricOverhead, kSum, sigMetric, "the engine's share of skein.cost, from cost_lines"},
		{"gen_ai.token.type", kString, sigMetric, "input, output, cache_read or cache_write"},
		{"skein.cause_kind", kString, sigMetric, "work, engine or team"},
		{"skein.method", kString, sigMetric, "exact, measured, apportioned or estimated"},
	}
}

// Mapped is whether key is in the table.
func Mapped(key string) bool {
	for _, n := range Names() {
		if n.Key == key {
			return true
		}
	}
	return false
}
