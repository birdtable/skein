package retention

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/governance/contract"
)

// The shorter of a class's and a source's retention
// wins, one set wins alone, and neither set is keep.
//
// What it costs when this fails: a source that asked for 90 days keeps its
// content for the class's 7 years, or a capture nobody gave a retention is
// deleted.
func TestRetention(t *testing.T) {
	cfg := Config{
		Class:  map[contract.Class]time.Duration{contract.Full: 7 * Year, contract.Hash: 30 * Day},
		Source: map[string]time.Duration{"claude": 90 * Day, "git": 10 * Year},
	}
	for _, c := range []struct {
		name   string
		class  contract.Class
		source string
		want   Result
	}{
		{"class 7y, source 90d: the source's", contract.Full, "claude", Result{For: 90 * Day}},
		{"source longer than class: the class's", contract.Full, "git", Result{For: 7 * Year}},
		{"class only", contract.Hash, "other", Result{For: 30 * Day}},
		{"source only", contract.Pointer, "claude", Result{For: 90 * Day}},
		{"neither: keep", contract.Pointer, "other", Result{Keep: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := Retention(c.class, c.source, cfg); got != c.want {
				t.Errorf("Retention(%s, %q) = %+v, want %+v", c.class, c.source, got, c.want)
			}
		})
	}
	if got := Retention(contract.Full, "claude", Config{}); !got.Keep || got.String() != "keep" {
		t.Errorf("an empty config gave %+v, want keep", got)
	}
	if got := (Result{For: 90 * Day}).String(); got != "90d" {
		t.Errorf("String = %q, want 90d", got)
	}
}

func TestParseSpan(t *testing.T) {
	for in, want := range map[string]time.Duration{"90d": 90 * Day, "7y": 7 * Year} {
		if got, err := ParseSpan(in); err != nil || got != want {
			t.Errorf("ParseSpan(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "d", "0d", "-1d", "7", "1h", "1.5y", "keep"} {
		if got, err := ParseSpan(in); err == nil {
			t.Errorf("ParseSpan(%q) = %v, want a refusal", in, got)
		}
	}
}
