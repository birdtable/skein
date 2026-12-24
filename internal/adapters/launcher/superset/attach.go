package superset

import (
	"context"
	"encoding/json"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var (
	_ spec.Attacher = (*Launcher)(nil)
	_ spec.Shower   = (*Launcher)(nil)
)

// Shown is the workspace skein made for h's agent, by its name in the sidebar,
// and the agent's tab there. "" where the handle does not say whose fleet.
func (l *Launcher) Shown(h spec.Handle) string {
	var st supersetState
	if json.Unmarshal(h.State, &st) != nil || st.Project == "" {
		return ""
	}
	return "workspace " + WorkspaceName(st.Project, h.Agent) + ", tab " + h.Agent
}

// Back is "": Superset shows the session in its own window.
func (*Launcher) Back(context.Context, spec.Handle) string { return "" }

// Attach has Superset open h's workspace in its window, which answers at once.
// The person's terminal stays as it is.
func (l *Launcher) Attach(ctx context.Context, h spec.Handle, _ spec.Terminal) error {
	if err := spec.CheckHandle(l.Name(), h); err != nil {
		return err
	}
	c, ok := l.Open(h)
	if !ok {
		return spec.ErrNotSupported
	}
	_, err := l.Run(ctx, c.Argv)
	return err
}
