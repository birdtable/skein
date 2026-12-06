package lifecycle

import (
	"os"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// AgentFolders makes project's agent's scratch folder and its own TMPDIR
// beside it, in d's state folder, with the mkdir it is handed, and says
// where they are. A throwaway's folder (#3584), dir where instance is true,
// is made with them: skein made it, so it is skein's to make.
func AgentFolders(d paths.Dirs, project, agent string, mkdir func(string, os.FileMode) error, dir string, instance bool) (scratch, tmp string, err error) {
	if scratch, err = d.Scratch(project, agent); err != nil {
		return "", "", err
	}
	if tmp, err = d.Tmp(project, agent); err != nil {
		return "", "", err
	}
	made := []string{scratch, tmp}
	if instance {
		made = append(made, dir)
	}
	for _, m := range made {
		if err := mkdir(m, 0o700); err != nil {
			return "", "", err
		}
	}
	return scratch, tmp, nil
}
