package guard

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// TestRateDigestsPastTheLimitAndStopsAtTheCeiling holds the rule the hook
// relies on: below the limit a message goes; from the limit to the ceiling it
// is a digest, for the inbox, with the "batch it" reason naming the receiver,
// the count, the window and the limit; at the ceiling it is stopped. What it
// costs when this fails: a lead's note to its report is lost to the limit, or
// a sender in a loop is never stopped.
func TestRateDigestsPastTheLimitAndStopsAtTheCeiling(t *testing.T) {
	t.Parallel()
	in := RateInput{To: "shop-lead", Limit: 4, Ceiling: 10, Window: 10 * time.Minute}
	for n := range 4 {
		in.Count = n
		if d := Rate(in); d.Deny || d.Reason != "" {
			t.Fatalf("count %d: %+v", n, d)
		}
	}
	in.Count = 4
	d := Rate(in)
	if !d.Deny || !d.Digest || !strings.HasPrefix(d.Reason, "batch it: one message per checkpoint") ||
		!strings.Contains(d.Reason, "shop-lead 4 messages in the last 10m0s") || !strings.Contains(d.Reason, "the limit is 4") {
		t.Errorf("at the limit: %+v", d)
	}
	in.Count = 9
	if d := Rate(in); !d.Deny || !d.Digest {
		t.Errorf("under the ceiling: %+v", d)
	}
	in.Count = 10
	if d := Rate(in); !d.Deny || d.Digest || !strings.HasPrefix(d.Reason, "stopped: you sent shop-lead 10 messages in the last 10m0s, and 10 is the ceiling") {
		t.Errorf("at the ceiling: %+v", d)
	}
}

// TestRateAllowsAnUnreadCountAndSaysSo holds R9 for this guard: a count that
// could not be read never denies, and the decision carries what was unread.
func TestRateAllowsAnUnreadCountAndSaysSo(t *testing.T) {
	t.Parallel()
	d := Rate(RateInput{To: "shop-lead", Limit: 1, Count: 99, CountErr: errors.New("disk gone"), Window: time.Minute})
	if d.Deny || !d.Held || !strings.Contains(d.Reason, "disk gone") {
		t.Errorf("unread count: %+v", d)
	}
}

func TestRateIgnoresAMessageWithNoReceiver(t *testing.T) {
	t.Parallel()
	if d := Rate(RateInput{Limit: 1, Count: 5}); d != (Decision{}) {
		t.Errorf("no receiver: %+v", d)
	}
}
