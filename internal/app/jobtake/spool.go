package jobtake

import (
	"context"

	"github.com/birdtable/skein/internal/facts/jobspool"
)

// resend sends the runs the Engine missed (jobspool), at most resendMax,
// stopping at the first it does not answer.
func (t *Timer) resend(ctx context.Context) {
	for _, e := range jobspool.Pending(t.d, resendMax) {
		if t.keepOne(ctx, e.Run) != nil {
			return
		}
		jobspool.Forget(e)
	}
}

// resendMax bounds the runs one take or release sends again.
const resendMax = 5
