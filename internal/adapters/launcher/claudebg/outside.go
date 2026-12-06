package claudebg

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Outside is unread: this launcher says what it would run and runs nothing,
// so it holds no session to list, and unread is never an empty list.
func (l *Launcher) Outside(context.Context, string) ([]spec.Outside, error) {
	return nil, fmt.Errorf("%w: it would run nothing", spec.OutsideUnread(l.Name()))
}
