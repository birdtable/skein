package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// Test (#3838, #3845): a proof's line gives each stage the seconds of its slowest member,
// from the start the member noted to its result, and names the stage red when a member was
// red or left no result, whose seconds are then ?. The control is a stage of green members.
//
// What it costs when this fails: proof-go's and proof-mac's lines quote times no member
// took, or call a stage with a red member ok, and e2e's verdict quotes it.
func TestAProofStageIsItsSlowestMemberAndItsRed(t *testing.T) {
	t.Parallel()
	out := t.TempDir()
	now := time.Now()
	member := func(id string, secs int, rc string) {
		t.Helper()
		if err := writeIn(out, id+".start", strconv.FormatInt(now.Unix()-int64(secs), 10)+"\n"); err != nil {
			t.Fatal(err)
		}
		if err := writeIn(out, id+".rc", rc+"\n"); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(filepath.Join(out, id+".rc"), now, now); err != nil {
			t.Fatal(err)
		}
	}
	member("a", 40, "0")
	member("b", 95, "0")
	member("c", 10, "1")
	if err := writeIn(out, "d.start", strconv.FormatInt(now.Unix(), 10)+"\n"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		words []string
		code  int
		want  string
	}{
		{[]string{"slow:a,b", "fast:a"}, 0, "slow=95 fast=40\n"},
		{[]string{"ok:a", "bad:a,c"}, 1, ""},
		{[]string{"lost:a,d"}, 1, ""},
		{[]string{"none:e"}, 1, ""},
	} {
		var o, e bytes.Buffer
		if rc := stages(out, c.words, &lines{w: &o}, &lines{w: &e}); rc != c.code || o.String() != c.want {
			t.Errorf("stages %v: rc %d, %q, want %d and %q (%s)", c.words, rc, o.String(), c.code, c.want, e.String())
		}
	}
	for _, c := range []struct {
		ids  []string
		secs string
		red  bool
	}{
		{[]string{"a", "b"}, "95", false},
		{[]string{"a", "c"}, "40", true},
		{[]string{"a", "d"}, "?", true},
		{[]string{"e"}, "?", true},
	} {
		if secs, red := took(out, c.ids); secs != c.secs || red != c.red {
			t.Errorf("took %v: %s %v, want %s %v", c.ids, secs, red, c.secs, c.red)
		}
	}
}
