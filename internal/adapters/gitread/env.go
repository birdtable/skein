package gitread

// A process that reads for another one's session, as skein-engine does for a
// fleet, runs git with that session's home and PATH, handed in with the
// context.

import (
	"context"
	"os"

	"github.com/birdtable/go-gitrun/gitrun"
)

type envKey struct{}

// WithEnv is ctx under which git takes its home and a fetch its PATH and ssh
// agent from env, and from this process's environment for what env does not
// name.
func WithEnv(ctx context.Context, env map[string]string) context.Context {
	return context.WithValue(ctx, envKey{}, env)
}

// lookup is name as ctx's environment has it, else as this process's does.
func lookup(ctx context.Context, name string) (string, bool) {
	if env, ok := ctx.Value(envKey{}).(map[string]string); ok {
		if v, ok := env[name]; ok {
			return v, true
		}
	}
	return os.LookupEnv(name) //nolint:forbidigo // a variable named by its caller, since gitrun hands git none of this process's environment
}

// gitFor is Git with the home of ctx's environment, where it names one.
func gitFor(ctx context.Context) (*gitrun.Git, error) {
	if env, ok := ctx.Value(envKey{}).(map[string]string); ok && env["HOME"] != "" {
		return gitOf(env["HOME"])
	}
	return Git()
}
