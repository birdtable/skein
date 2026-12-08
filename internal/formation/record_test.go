package formation

import (
	"strings"
	"testing"
)

const recordBase = "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n"

// [record] is read as written, and a roster without it sets nothing.
func TestTheRecordKeysAreRead(t *testing.T) {
	t.Parallel()
	f, err := Parse("skein.toml", []byte(recordBase+`
[record]
classes = { prompts = "hash", tool_inputs = "redacted", transcripts = "full" }
retention = { full = { for = "400d", then = "redacted" }, pointer = { for = "7y", then = "nothing" } }
keep_days = 90
`))
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Record.Classes["tool_inputs"]; got != "redacted" {
		t.Errorf("classes.tool_inputs = %q", got)
	}
	if got := f.Record.Retention["full"]; got != (Retention{For: "400d", Then: "redacted"}) {
		t.Errorf("retention.full = %+v", got)
	}
	if n, set := f.KeepDays(); n != 90 || !set {
		t.Errorf("keep_days = %d, %v", n, set)
	}
	f, err = Parse("skein.toml", []byte(recordBase))
	if err != nil || f.Record != nil {
		t.Errorf("a roster without [record] reads %+v, %v", f.Record, err)
	}
}

// A [record] skein cannot apply as written is refused, naming what is wrong.
//
// What it costs when this fails: content is kept longer, or dropped sooner,
// than the owner wrote.
func TestARecordKeySkeinCannotApplyIsRefused(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ record, want string }{
		{`classes = { prompt = "hash" }`, `"prompt" is not a kind of content`},
		{`classes = { prompts = "none" }`, `classes.prompts: "none" is not a class`},
		{`retention = { ful = { for = "1d", then = "nothing" } }`, `"ful" is not a class`},
		{`retention = { full = { then = "nothing" } }`, `retention.full: for:`},
		{`retention = { full = { for = "400d" } }`, `retention.full: then "" does not keep less than full`},
		{`retention = { full = { for = "2w", then = "hash" } }`, `retention.full: for: "2w" is not a span`},
		{`retention = { hash = { for = "1y", then = "redacted" } }`, `then "redacted" does not keep less than hash: one of pointer, nothing`},
		{`retention = { full = { for = "1y", then = "full" } }`, `then "full" does not keep less than full`},
		{`retention = { pointer = { for = "1y", then = "pointer" } }`, `does not keep less than pointer: one of nothing`},
		{`retention = { full = { for = "1y", then = "digest" } }`, `then "digest" does not keep less`},
		{`keep_days = 0`, `[record] keep_days is 0`},
		{`retenton = { full = { for = "1y", then = "nothing" } }`, `record.retenton is not a key skein knows`},
	} {
		_, err := Parse("skein.toml", []byte(recordBase+"[record]\n"+c.record+"\n"))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.record, err, c.want)
		}
	}
}
