package engineclient

import "testing"

// A call names the command that makes it, by its words alone: never a flag
// or what a person typed after them, where a secret would travel.
//
// What it costs when this fails: the Engine's count of its callers either
// can't tell `skein status` from `skein hook`, or keeps a person's text.
func TestAnAskerIsNamedByItsCommandsWordsAlone(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"/usr/local/bin/skein", "status", "--json"}, "skein status"},
		{[]string{"skein", "send", "hub", "a note"}, "skein send"},
		{[]string{"skein", "hook", "claude", "PreToolUse"}, "skein hook claude pretooluse"},
		{[]string{"skein", "engine", "worker", "--roster", "/x"}, "skein engine worker"},
		{[]string{"skein", "--version"}, "skein"},
		{[]string{"skein", "start", "builder-2", "--apply"}, "skein start"},
		{[]string{"skein", "job", "heavy-test", "--", "go", "test"}, "skein job heavy-test"},
		{[]string{"skein.exe", "plan"}, "skein plan"},
		{nil, ""},
	} {
		if got := askerName(c.args); got != c.want {
			t.Errorf("%q is named %q, want %q", c.args, got, c.want)
		}
	}
}
