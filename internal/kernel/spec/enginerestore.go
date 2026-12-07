package spec

import "context"

// EngineRestorePath is the socket's call that restores an owned fleet's
// database, or the machine's, from one of its backups.
const EngineRestorePath = "/restore"

// EngineRestore asks the engine to put Backup, an absolute path of one of
// the fleet Name's own backups, in the place of that fleet's database. The
// Name "" is the machine's database.
type EngineRestore struct {
	Contract int    `json:"contract"`
	Name     string `json:"name"`
	Backup   string `json:"backup"`
}

// EngineRestored answers a restore: Kept is where the replaced database is.
type EngineRestored struct {
	Contract int    `json:"contract"`
	Kept     string `json:"kept"`
}

// EngineRestores is the restore of a fleet's database, as a client of the
// engine's socket asks for it. A socket that does not answer is
// ErrEngineDown.
type EngineRestores interface { //nolint:iface // port: the engine's client implements it and the command calls it, outside this package
	Restore(ctx context.Context, name, backup string) (kept string, err error)
}
