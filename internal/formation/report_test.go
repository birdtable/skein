package formation

import (
	"strings"
	"testing"
)

// [report] unset flags an agent at 3 restarts and 3 failed turns; each key
// set is read, 0 flagging nothing; and a count below 0 is refused, naming
// the key.
//
// What it costs when this fails: the morning report flags by a count the
// roster did not set, or a typo'd flag goes unnoticed until a night it
// should have caught.
func TestReportFlagsDefaultsAndTheirCheck(t *testing.T) {
	t.Parallel()
	f, err := Parse("skein.toml", []byte(base+builder))
	if err != nil {
		t.Fatal(err)
	}
	if r, ft := f.ReportFlags(); r != DefaultRestartsFlag || ft != DefaultFailedTurnsFlag || DefaultRestartsFlag != 3 || DefaultFailedTurnsFlag != 3 {
		t.Errorf("unset: %d, %d", r, ft)
	}
	f, err = Parse("skein.toml", []byte(base+"[report]\nrestarts_flag = 5\nfailed_turns_flag = 0\n"+builder))
	if err != nil {
		t.Fatal(err)
	}
	if r, ft := f.ReportFlags(); r != 5 || ft != 0 {
		t.Errorf("set: %d, %d", r, ft)
	}
	for _, c := range []struct{ table, want string }{
		{"restarts_flag = -1", "[report] restarts_flag -1 is below 0"},
		{"failed_turns_flag = -2", "[report] failed_turns_flag -2 is below 0"},
	} {
		if _, err := Parse("skein.toml", []byte(base+"[report]\n"+c.table+"\n"+builder)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.table, err)
		}
	}
}
