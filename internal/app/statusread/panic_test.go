package statusread

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/kernel/step"
)

// A read that panics is answered at once with the panic as its error, not
// waited for to the deadline.
//
// What it costs when this fails: the read is said to be slow when it is
// broken, or its panic ends every fleet's loop.
func TestAReadThatPanicsAnswersWithIt(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		began := time.Now()
		_ = step.Run(t.Context(), step.Limits{Grace: time.Hour}, func(ctx context.Context) error {
			_, err := within(context.WithoutCancel(ctx), time.Minute, func(context.Context) (int, error) { panic("planted") })
			if _, ok := errors.AsType[*step.Panic](err); !ok || time.Since(began) != 0 {
				t.Errorf("the read: %v after %s, want its panic at once", err, time.Since(began))
			}
			return nil
		})
	})
}
