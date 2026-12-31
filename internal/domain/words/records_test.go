package words

import "testing"

// One record is said in the singular, on every surface (B-615).
//
// What it costs when this fails: a person reads "1 session records", or two
// sentences for one fact.
func TestRecordsUnread(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]string{
		1: "1 session record here could not be read, and may be this agent's",
		2: "2 session records here could not be read, and may be this agent's",
	} {
		if got := RecordsUnread(n); got != want {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
	}
}
