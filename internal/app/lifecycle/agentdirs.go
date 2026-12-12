package lifecycle

import (
	"os"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// AgentFolders makes project's agent's scratch folder, its own TMPDIR and
// its tools' caches folder beside it, in d's state folder, with the mkdir it is handed, and says
// where they are. A throwaway's folder, dir where instance is true,
// is made with them: skein made it, so it is skein's to make.
func AgentFolders(d paths.Dirs, project, agent string, mkdir func(string, os.FileMode) error, dir string, instance bool) (scratch, tmp, cache string, err error) {
	if scratch, err = d.Scratch(project, agent); err != nil {
		return "", "", "", err
	}
	if tmp, err = d.Tmp(project, agent); err != nil {
		return "", "", "", err
	}
	if cache, err = d.Caches(project, agent); err != nil {
		return "", "", "", err
	}
	made := []string{scratch, tmp, cache}
	if instance {
		made = append(made, dir)
	}
	for _, m := range made {
		if err := mkdir(m, 0o700); err != nil {
			return "", "", "", err
		}
	}
	return scratch, tmp, cache, nil
}
