package warm

import (
	"github.com/birdtable/skein/internal/facts/warmed"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// Failed reads an agent's setup record for the start's setup check
// (lifecycle.SetupGuard): why the last run of repo's step, run, failed, ""
// where it did not or there is none.
func Failed(d paths.Dirs) func(project, agent, repo string, run []string) (string, error) {
	return func(project, agent, repo string, run []string) (string, error) {
		file, err := Seat{Dirs: d, Project: project, Agent: agent, Repo: repo}.record()
		if err != nil {
			return "", err
		}
		rec, ok, err := warmed.Read(file)
		if err != nil || !ok || rec.Code == 0 {
			return "", err
		}
		return Failure(run, rec), nil
	}
}
