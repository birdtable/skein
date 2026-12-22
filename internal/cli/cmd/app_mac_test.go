package cmd

import "testing"

// An account's use says what each percent is of, one not read is unread and
// never 0 (R5), and only a window nearly used takes the attention colour.
//
// What it costs when this fails: "93%" reads as what is left, and starts are
// queued on a full account nobody saw coming.
func TestAnAccountsUseSaysWhatItIsAShareOf(t *testing.T) {
	t.Parallel()
	pct := func(f float64) *float64 { return &f }
	for _, c := range []struct {
		session, week *float64
		want          string
		nearly        bool
	}{
		{pct(93), pct(71), "93% of its session used, 71% of its week", true},
		{pct(10), pct(90), "10% of its session used, 90% of its week", true},
		{pct(89), nil, "89% of its session used, week unread", false},
		{nil, pct(5), "session unread, 5% of its week", false},
	} {
		if got := usedWords(c.session, c.week); got != c.want {
			t.Errorf("the use says %q, not %q", got, c.want)
		}
		if got := nearlyUsed(c.session) || nearlyUsed(c.week); got != c.nearly {
			t.Errorf("%q is nearly used: %v, not %v", c.want, got, c.nearly)
		}
	}
}
