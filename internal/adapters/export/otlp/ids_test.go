package otlp

import "testing"

// A run's trace id is its ULID's 128 bits and a span's id comes from natural keys alone, so the
// same input gives the same ids and a different key a different one.
//
// What it costs when this fails: a resend of a run lands as new spans beside the old, so a
// backend counts the run's calls twice.
func TestIDsAreTheRunsAndTheKeys(t *testing.T) {
	t.Parallel()
	const run = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	if got, want := TraceID(run), "01563e3ab5d3d6764c61efb99302bd5b"; got != want {
		t.Errorf("TraceID(%s) = %s, want %s", run, got, want)
	}
	tr := TraceID(run)
	if a, b := SpanID(tr, "run"), SpanID(tr, "run"); a != b || len(a) != 16 {
		t.Errorf("a span's id changed between builds: %s, %s", a, b)
	}
	if SpanID(tr, "api:1") == SpanID(tr, "api:2") {
		t.Error("two calls share a span id")
	}
	if got := TraceID("not-a-ulid"); len(got) != 32 || got == TraceID("another") {
		t.Errorf("an id that is no ULID: %q", got)
	}
}
