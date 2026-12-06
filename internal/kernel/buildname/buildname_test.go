package buildname

import "testing"

// What Go recorded, with no stamp, is named as skein named it before go-run
// read it (#3448): a release tag as it is, anything else below every release
// with its short commit and -dirty, and no commit at all v0.0.0-dev, never
// go-run's "(devel)".
//
// What it costs when this fails: `skein version` and the line every command
// opens on change, and a watch reads the same build as another one.
func TestAnUnstampedBuildKeepsSkeinsNames(t *testing.T) {
	t.Parallel()
	const rev = "6b0dd94c0ffee"
	cases := []struct {
		recorded Recorded
		want     string
	}{
		{Recorded{Version: "v0.3.0"}, "v0.3.0"},
		{Recorded{Version: "v0.3.0", Commit: rev}, "v0.3.0 (6b0dd94)"},
		{Recorded{Version: "(devel)", Commit: rev}, "v0.0.0-6b0dd94"},
		{Recorded{Version: "v0.3.1-0.20261203120000-6b0dd94c0ffe+dirty", Commit: rev, Modified: true}, "v0.0.0-6b0dd94-dirty"},
		{Recorded{Version: "(devel)"}, "v0.0.0-dev"},
	}
	for _, c := range cases {
		if got := From(c.recorded, "", "").String(); got != c.want {
			t.Errorf("Go recorded %+v, named %q, want %q", c.recorded, got, c.want)
		}
	}
	if got := From(Recorded{Version: "(devel)", Commit: rev}, "v0.1.0", "abc1234").String(); got != "v0.1.0 (abc1234)" {
		t.Errorf("the stamp gave %q, want it over what Go recorded", got)
	}
}
