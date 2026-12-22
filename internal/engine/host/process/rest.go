package process

import (
	"context"
	"time"
)

type reasonToStay func(ctx context.Context) (why string, err error)

type resting struct{ grace time.Duration }

func (r *resting) rests(time.Time, string) bool { return false }

func heldUp(context.Context, []reasonToStay) string { return "" }
