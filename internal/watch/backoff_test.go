package watch

import (
	"context"
	"errors"
	"testing"
	"time"

	nfake "github.com/birdtable/skein/internal/adapters/notify/fake"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// A notice that fails is sent again after one minute, then two, not on
// every round of the watch.
//
// What it costs when this fails: a broken channel is tried every half
// minute for as long as one wait lasts, and the record fills with it.
func TestAFailedNoticeBacksOff(t *testing.T) {
	t.Parallel()
	now := t0
	d := Deps{Notices: rows(), Notify: pushAsks(), Dirs: paths.Dirs{State: t.TempDir()}, Now: func() time.Time { return now },
		Notifier: &nfake.Fake{Err: errors.New("down")}}
	f := []Finding{{Agent: "builder-2", Kind: Stalled, Since: t0, Operator: true}}
	var tried []time.Duration
	for at := time.Duration(0); at <= 8*time.Minute; at += 30 * time.Second {
		now = t0.Add(at)
		sent, err := Round(context.Background(), "acme", f, d)
		if err != nil {
			t.Fatal(err)
		}
		if len(sent) > 0 {
			tried = append(tried, at/time.Minute)
		}
	}
	if len(tried) != 4 || tried[0] != 0 || tried[1] != 1 || tried[2] != 3 || tried[3] != 7 {
		t.Errorf("tried at minutes %v, want 0, 1, 3 and 7", tried)
	}
}
