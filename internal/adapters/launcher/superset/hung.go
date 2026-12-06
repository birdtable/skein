package superset

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// snapshot is superset snapshot --json. One that fails is asked once by a
// Launcher, which is one command or one watch round, so a hung host service
// costs one timeout and not one per start, and its error names the host's
// state and what to run.
func (s *Launcher) snapshot(ctx context.Context) ([]byte, error) {
	s.snapMu.Lock()
	defer s.snapMu.Unlock()
	if s.snapErr != nil {
		return nil, s.snapErr
	}
	out, err := s.Run(ctx, []string{"superset", "snapshot", "--json"})
	if err == nil || errors.Is(err, spec.ErrNotRun) || ctx.Err() != nil {
		return out, err
	}
	s.snapErr = fmt.Errorf("%w. %s. Restart it with `superset stop`, then `superset start --daemon`. "+
		"Starts wait, as skein's records cannot say which terminals still run", err, s.hostState(ctx))
	return nil, s.snapErr
}

// hostState is what superset status says of the host service, in words.
func (s *Launcher) hostState(ctx context.Context) string {
	out, err := s.Run(ctx, []string{"superset", "status", "--json"})
	var st struct {
		Running *bool `json:"running"`
		Stale   bool  `json:"stale"`
		PID     int   `json:"pid"`
	}
	if err != nil || json.Unmarshal(out, &st) != nil || st.Running == nil {
		return "Superset's host service could not be read either"
	}
	return fmt.Sprintf("Superset's host service says running=%t, stale=%t, pid=%d", *st.Running, st.Stale, st.PID)
}
