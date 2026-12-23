package superset

// skein's own superset and paradev, which status.go puts first on an agent's
// PATH, are for what the agent types. skein run by an agent looks past them:
// it finds the program itself, or says that there is none, where the wrapper
// only ends in 127.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/environ"
)

// realHome names Superset's own folder in an agent's environment, which
// agentText sets. Its bin holds the program.
const realHome = "SKEIN_SUPERSET_HOME"

// outsideWrapper is ctx with the environment it carries as it was outside
// skein's wrapper: no agent's wrapper on PATH, and for an agent Superset's own
// folder, whose bin comes last on PATH, for an agent started with a PATH that
// lacks it. An environment with neither is ctx's own, untouched.
func outsideWrapper(ctx context.Context) (context.Context, error) {
	e, err := environ.From(ctx)
	if err != nil {
		return ctx, err
	}
	all := filepath.SplitList(e.Get("PATH"))
	dirs := slices.DeleteFunc(slices.Clone(all), isWrapper)
	home := e.Get(realHome)
	if home == "" && len(dirs) == len(all) {
		return ctx, nil
	}
	vars := map[string]string{}
	if home != "" {
		vars["SUPERSET_HOME_DIR"] = home
		if bin := filepath.Join(home, "bin"); !slices.Contains(dirs, bin) {
			dirs = append(dirs, bin)
		}
	}
	vars["PATH"] = strings.Join(dirs, string(filepath.ListSeparator))
	return environ.Over(ctx, vars)
}

// unwrapped is the environment outsideWrapper leaves.
func unwrapped(ctx context.Context) (environ.Env, error) {
	ctx, err := outsideWrapper(ctx)
	if err != nil {
		return environ.Env{}, err
	}
	return environ.From(ctx)
}

// isWrapper is whether dir is the bin of a folder an agent starts through.
func isWrapper(dir string) bool {
	at := filepath.Dir(filepath.Clean(dir))
	if filepath.Base(dir) != "bin" || !strings.HasSuffix(at, folderSuffix) {
		return false
	}
	_, err := os.Stat(filepath.Join(at, scriptName))
	return err == nil
}

// foundProgram is the superset a start in ctx runs, by its full path, "" where
// it finds none: the start's own call says so.
func foundProgram(ctx context.Context) string {
	e, err := unwrapped(ctx)
	if err != nil {
		return ""
	}
	p, err := supersetPath(e)
	if err != nil {
		return ""
	}
	return p
}
