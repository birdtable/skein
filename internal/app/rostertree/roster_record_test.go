package rostertree

import (
	"strings"
	"testing"
)

const recordBase = "fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n"

// [record] keep_days is read as written, and a roster without [record]
// sets nothing.
func TestTheRecordKeysAreRead(t *testing.T) {
	t.Parallel()
	f, err := ParseRoster("skein.toml", []byte(recordBase+"[record]\nkeep_days = 90\n"))
	if err != nil {
		t.Fatal(err)
	}
	if n, set := f.KeepDays(); n != 90 || !set {
		t.Errorf("keep_days = %d, %v", n, set)
	}
	f, err = ParseRoster("skein.toml", []byte(recordBase))
	if err != nil || f.Record != nil {
		t.Errorf("a roster without [record] reads %+v, %v", f.Record, err)
	}
}

// [record]'s classes and retention are refused, naming the version that
// removed them, a keep_days skein cannot apply is refused, and a key
// [record] never had is not a key skein knows.
//
// What it costs when this fails: a person writes how long content is kept,
// sees the file read, and content is kept as it always was.
func TestARemovedRecordKeyIsRefused(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ record, want string }{
		{`classes = { prompts = "hash" }`, `skein.toml:6: record.classes was removed in v0.4.0: nothing kept content by its class, so delete it`},
		{`retention = { full = { for = "400d", then = "nothing" } }`, `skein.toml:6: record.retention was removed in v0.4.0: nothing dropped content by its retention, so delete it`},
		{`keep_days = -1`, `[record] keep_days is -1`},
		{`retenton = { full = { for = "1y", then = "nothing" } }`, `record.retenton is not a key skein knows (expected a key of [record])`},
	} {
		_, err := ParseRoster("skein.toml", []byte(recordBase+"[record]\n"+c.record+"\n"))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.record, err, c.want)
		}
	}
	if f, err := ParseRoster("skein.toml", []byte(recordBase)); err != nil || f.Record != nil {
		t.Errorf("a roster without [record] reads %+v, %v", f, err)
	}
}
