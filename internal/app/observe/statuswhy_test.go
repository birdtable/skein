package observe

import "testing"

// status names the cap a queued agent waits on: skein.toml's cap, and a
// team's share of it, apart from the machine cap, whose words stay.
//
// What it costs when this fails: "cap 20 reached" reads as the machine's,
// whose cap a person raised, and the project's lower cap holds every team
// with nothing pointing at it.
func TestStatusNamesTheCapThatHoldsAQueuedAgent(t *testing.T) {
	t.Parallel()
	for reason, want := range map[string]string{
		"cap 20 reached (20 running)":                       "queued: skein.toml's cap 20 reached (20 running)",
		"team ui's share 0.35 of cap 20 is 7, and 7 run":    "queued: team ui's share 0.35 of skein.toml's cap 20 is 7, and 7 run",
		"machine cap 40 reached (acme 40)":                  "queued: machine cap 40 reached (acme 40)",
		"memory: 1.0 GB short of the 2.0 GB floor (3.0 GB)": "queued: memory: 1.0 GB short of the 2.0 GB floor (3.0 GB)",
		"": "",
	} {
		if got := StatusWhy(reason); got != want {
			t.Errorf("StatusWhy(%q) = %q, want %q", reason, got, want)
		}
	}
}
