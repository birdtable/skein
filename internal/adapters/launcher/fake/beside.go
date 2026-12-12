package fake

import (
	"context"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.Besider = (*Launcher)(nil)

// Beside records the call, "beside builder-2 in /w: skein warm --apply",
// and runs nothing; a session it does not hold is refused.
func (f *Launcher) Beside(_ context.Context, h spec.Handle, dir string, _ map[string]string, argv []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.call("beside", h.Agent+" in "+dir+": "+strings.Join(argv, " ")); err != nil {
		return err
	}
	if _, ok := f.sessions[h.Key]; !ok {
		return fmt.Errorf("%s is not running", h.Key)
	}
	return nil
}
