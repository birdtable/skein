package process

import "github.com/birdtable/skein/internal/kernel/spec"

// A reopener is a database reached through skein-database, whose reads and
// writes are refused from the first answer of a restored copy until Reopen
// (databaseclient.Queue).
type reopener interface{ Reopen() }

// replaced takes in that the database of project, the machine's for "", may
// be another than the one read before: a restore put a backup in its place,
// or, with again, what moved in it was not told. What is held of it is
// dropped, and only then is it reopened, so nothing read before a restore
// decides anything after it. Then its timers are read again, and for the
// machine's the list of fleets, whose upkeep settings are to be written again
// too. Once it is reopened the Engine's own stream tells its followers, the
// fleet's worker among them: they follow no stream but that one, and a restore
// is no commit of the Engine's. It waits on no database; neither lock is held.
func (f *Fleets) replaced(project string, again bool) {
	f.mu.Lock()
	db, say := any(f.dbs[project]), f.say
	if project == "" {
		db = f.sends
		f.settled = nil
	} else if m := f.memories[project]; m != nil {
		m.moved([]spec.Moved{{Table: spec.MovedBindings}, {Table: spec.MovedAgentStates}, {Table: spec.MovedAgentShown}})
	}
	f.mu.Unlock()
	if r, ok := db.(reopener); ok {
		r.Reopen()
	}
	told := spec.Moved{What: spec.MovedReplaced}
	if again {
		told.What = "" // what moved is not known, so it is read again and no more is said
	}
	f.stream.Moved(project, []spec.Moved{told})
	if project == "" {
		f.listMoved()
	}
	f.timersMoved()
	if say != nil && !again {
		name := "the machine's database"
		if project != "" {
			name = project + "'s database"
		}
		say("%s was restored: what was held of it is dropped and read again", name)
	}
}
