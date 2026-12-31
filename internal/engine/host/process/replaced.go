package process

// replaced drops what the engine kept of project's database, the machine's for
// "": a restore put another copy in its place, or, with again, one may have
// been put there while skein-database's stream was not read. No lock of f's is
// held.
func (f *Fleets) replaced(project string, _ bool) {
	if project == "" {
		f.settleAgain()
		f.listMoved()
		return
	}
	if held := f.memory(project); held != nil {
		held.dropAll()
	}
}
