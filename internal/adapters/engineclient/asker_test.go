package engineclient

import (
	"testing"

	"github.com/birdtable/go-proc/proc"
)

// A call names the command that makes it, by its words alone: never a flag
// or what a person typed after them, where a secret would travel.
//
// What it costs when this fails: the Engine's count of its callers either
// can't tell `skein agent` from `skein hook`, or keeps a person's text.
func TestAnAskerIsNamedByItsCommandsWordsAlone(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"/box/bin/skein", "agent", "--json"}, "skein agent"},
		{[]string{"skein", "agent", "send", "hub", "a note"}, "skein agent send"},
		{[]string{"skein", "hook", "claude", "PreToolUse"}, "skein hook claude pretooluse"},
		{[]string{"skein", "engine", "start", "--apply"}, "skein engine start"},
		{[]string{"skein", "--version"}, "skein"},
		{[]string{"skein", "agent", "start", "builder-2", "--apply"}, "skein agent start"},
		{[]string{"skein", "job", "heavy-test", "--", "go", "test"}, "skein job heavy-test"},
		{[]string{proc.LocalFileName("skein"), "fleet", "start", "-n"}, "skein fleet start"},
		{[]string{"skein", "agent", "builder-2"}, "skein agent"},
		{[]string{"skein", "park", "builder-2"}, "skein park"},
		{[]string{"/box/Skein", "agent"}, "skein agent"},
		{nil, ""},
	} {
		if got := askerName(c.args); got != c.want {
			t.Errorf("%q is named %q, want %q", c.args, got, c.want)
		}
	}
}
