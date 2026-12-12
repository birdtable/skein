package warm

import (
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/facts/warmed"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// Guard is the start's setup check (R4, last), for the guards' registry:
// an agent whose worktree's last setup run failed is held, naming the run,
// until a person runs skein warm --apply and it ends 0.
func Guard(d paths.Dirs, f *formation.Formation) (string, contract.Guard) {
	return guard.NameSetup, guard.Setup{Failed: func(project, agent string) (string, error) {
		a, ok := f.Agent(agent)
		if !ok || a.Repo == "" {
			return "", nil
		}
		step := f.RepoSetup(a.Repo)
		if step == nil {
			return "", nil
		}
		file, err := Seat{Dirs: d, Project: project, Agent: agent, Repo: a.Repo}.record()
		if err != nil {
			return "", err
		}
		rec, ok, err := warmed.Read(file)
		if err != nil || !ok || rec.Code == 0 {
			return "", err
		}
		return Failure(Step(*step), rec), nil
	}}
}
