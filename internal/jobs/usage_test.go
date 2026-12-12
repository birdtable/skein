package jobs

import (
	"testing"
	"time"
)

// A sampler keeps the largest load and resident set it read, the mean load,
// the CPU at the stop, and leaves a figure nil that it never read.
func TestASamplerKeepsMaxMeanAndPeakAndLeavesUnreadNil(t *testing.T) {
	t.Parallel()
	loads := make(chan float64, 3)
	for _, l := range []float64{10, 30, 20} {
		loads <- l
	}
	drained := make(chan struct{})
	stop := Sample(Reads{
		Load: func() (float64, int, bool) {
			select {
			case l := <-loads:
				return l, 15, true
			default:
				select {
				case <-drained:
				default:
					close(drained)
				}
				return 0, 0, false
			}
		},
		RSS: func() (int64, bool) { return 0, false },
		CPU: func() (time.Duration, bool) { return 90 * time.Second, true },
	}, time.Millisecond)
	<-drained
	u := stop()
	if u.LoadMax == nil || *u.LoadMax != 30 || u.LoadMean == nil || *u.LoadMean != 20 || u.Cores != 15 {
		t.Errorf("load %v mean %v cores %d, want 30, 20, 15", u.LoadMax, u.LoadMean, u.Cores)
	}
	if u.CPUS == nil || *u.CPUS != 90 {
		t.Errorf("cpu %v, want 90", u.CPUS)
	}
	if u.RSSPeak != nil {
		t.Errorf("an unread resident set is %d, want nil", *u.RSSPeak)
	}
}
