package enginetest

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// StartedConfig is the config project's agent was last started with, as the
// Engine of env's state folder keeps it: its row, with the hash as its key.
func StartedConfig(t *testing.T, env map[string]string, project, agent string) spec.ConfigRow {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	c, err := client(env).StartedConfig(ctx, project, agent)
	if err != nil {
		t.Fatalf("the config %s started with in %s: %v", agent, project, err)
	}
	return c
}
