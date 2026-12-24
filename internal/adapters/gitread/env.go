package gitread

// A process that reads for another one's session, as skein-engine does for a
// fleet, runs git with that session's home and PATH, handed in with the
// context.

import (
	"context"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/go-gitrun/gitenv"
	"github.com/birdtable/go-gitrun/gitrun"

	"github.com/birdtable/skein/internal/kernel/environ"
)

type envKey struct{}

// WithEnv is ctx under which git takes its home and a fetch its PATH and ssh
// agent from env, and from the environment ctx carries (environ.From) for what
// env does not name.
func WithEnv(ctx context.Context, env map[string]string) context.Context {
	return context.WithValue(ctx, envKey{}, env)
}

// lookup is name as WithEnv's env has it, else as the environment ctx carries
// does; unset where it carries none it may read, which gitFor refuses.
func lookup(ctx context.Context, name string) (string, bool) {
	if env, ok := ctx.Value(envKey{}).(map[string]string); ok {
		if v, ok := env[name]; ok {
			return v, true
		}
	}
	e, err := environ.From(ctx)
	if err != nil {
		return "", false
	}
	return e.Lookup(name)
}

// gitFor is gitOf the home a person's own git takes from WithEnv's env, where
// that names one, else from the environment ctx carries.
func gitFor(ctx context.Context) (*gitrun.Git, error) {
	if env, ok := ctx.Value(envKey{}).(map[string]string); ok && env[appdirs.HomeVar] != "" {
		var list []string
		for k, v := range env {
			list = append(list, k+"="+v)
		}
		return gitOf(homeOf(list))
	}
	e, err := environ.From(ctx)
	if err != nil {
		return nil, err
	}
	return gitOf(homeOf(e.List()))
}

// homeOf is the home git itself takes from environ, "" for one that names none
// a child can be handed: on Windows HOME comes before the account's folder.
func homeOf(environ []string) string {
	home, err := gitenv.HomeOf(environ)
	if err != nil {
		return ""
	}
	return home
}
