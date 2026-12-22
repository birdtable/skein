package claudebg

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Outside is every live background session no record of skein's names,
// whatever it is called and whichever folder it runs in: a session is
// skein's by its record, never by a name (R2). Another project's recorded
// session is skein's and not listed. It only reads. A list or a record that
// could not be read, or a launcher with no way to ask or no records to know
// its own by, is unread and no list (R5).
func (l *Launcher) Outside(ctx context.Context, _ string) ([]spec.Outside, error) {
	if l.Run == nil {
		return nil, spec.OutsideUnread(Name) // no way to ask claude
	}
	rs, err := l.records("")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", spec.OutsideUnread(Name), err)
	}
	ss, err := l.sessions(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", spec.OutsideUnread(Name), err)
	}
	return strangers(open(rs), ss), nil
}
