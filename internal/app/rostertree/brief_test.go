package rostertree

import (
	"strings"
	"testing"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// [brief] chars_per_token is how many bytes skein counts as one token in a
// start's context: 4 unset, the roster's own where it sets one, and a value
// below 1 or over the most refused, naming the key.
//
// What it costs when this fails: skein agent brief --size's tokens are off by the
// roster's ratio, or a 0 that meant "unset" divides by nothing.
func TestCharsPerTokenDefaultsToFour(t *testing.T) {
	t.Parallel()
	f, err := ParseRoster("skein.toml", []byte(base+builder))
	if err != nil || f.CharsPerToken() != domainroster.DefaultCharsPerToken {
		t.Fatalf("unset: %d, %v", f.CharsPerToken(), err)
	}
	if f, err := ParseRoster("skein.toml", []byte(base+"[brief]\nchars_per_token = 3\n"+builder)); err != nil || f.CharsPerToken() != 3 {
		t.Errorf("set to 3: %v", err)
	}
	for _, v := range []string{"-1", "101"} {
		if _, err := ParseRoster("skein.toml", []byte(base+"[brief]\nchars_per_token = "+v+"\n"+builder)); err == nil || !strings.Contains(err.Error(), "[brief] chars_per_token") {
			t.Errorf("%s: %v, want refused naming the key", v, err)
		}
	}
}

// [brief] max_chars is the brief's cap: spec.BriefMax, today's, unset; a
// number from MinBriefChars to spec.BriefMax caps it; any other is refused,
// naming the key and the default.
//
// What it costs when this fails: a roster that sets no cap gets a shorter
// brief than today, or one that sets a cap past Claude's 10,000 characters
// gets a brief Claude hands on as a 2,000-character preview.
func TestBriefMaxCharsDefaultsToTodaysCap(t *testing.T) {
	t.Parallel()
	f, err := ParseRoster("skein.toml", []byte(base+builder))
	if err != nil || f.BriefMaxChars() != spec.BriefMax {
		t.Fatalf("unset: %d, %v", f.BriefMaxChars(), err)
	}
	if f, err := ParseRoster("skein.toml", []byte(base+"[brief]\nmax_chars = 4000\n"+builder)); err != nil || f.BriefMaxChars() != 4000 {
		t.Errorf("set to 4000: %v", err)
	}
	for _, v := range []string{"-1", "1999", "9501"} {
		if _, err := ParseRoster("skein.toml", []byte(base+"[brief]\nmax_chars = "+v+"\n"+builder)); err == nil || !strings.Contains(err.Error(), "[brief] max_chars "+v+" is not between 2000 and 9500: leave it out for the default, 9500") {
			t.Errorf("%s: %v, want refused naming the key", v, err)
		}
	}
}
