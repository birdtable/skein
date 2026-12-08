package cmd

import "testing"

// status names the cap a queued agent waits on: skein.toml's cap, and a
// team's share of it, apart from the machine cap, whose words stay.
//
// What it costs when this fails: "cap 20 reached" reads as the machine's,
// whose cap a person raised, and the project's lower cap holds every team
// with nothing pointing at it.
func TestStatusNamesTheCapThatHoldsAQueuedAgent(t *testing.T) {
	t.Parallel()
	for why, want := range map[string]string{
		"queued: cap 20 reached (20 running)":                       "queued: skein.toml's cap 20 reached (20 running)",
		"queued: team ui's share 0.35 of cap 20 is 7, and 7 run":    "queued: team ui's share 0.35 of skein.toml's cap 20 is 7, and 7 run",
		"queued: machine cap 40 reached (acme 40)":                  "queued: machine cap 40 reached (acme 40)",
		"queued: memory: 1.0 GB short of the 2.0 GB floor (3.0 GB)": "queued: memory: 1.0 GB short of the 2.0 GB floor (3.0 GB)",
	} {
		if got := capWords(why); got != want {
			t.Errorf("capWords(%q) = %q, want %q", why, got, want)
		}
	}
}
