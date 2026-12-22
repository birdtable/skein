package spec

import (
	"context"
	"strings"
	"time"
)

// EngineBackupPath is the socket's call that backs the Engine's databases
// up into a folder.
const EngineBackupPath = "/backup"

// BackupStamp is what follows a database's name and a hyphen in its
// backup's file name: the moment it was taken, in UTC, to the second.
const BackupStamp = "20060102T150405Z.duckdb"

// BackupTaken is when the backup of database called file was taken, and
// false for a file that is named any other way.
func BackupTaken(database, file string) (time.Time, bool) {
	stamp, ours := strings.CutPrefix(file, database+"-")
	at, err := time.Parse(BackupStamp, stamp)
	return at, ours && err == nil
}

// EngineBackup asks the engine to back up the machine's database and each
// owned fleet's into Folder, an absolute path, keeping the newest Keep of
// each, 1 or more.
type EngineBackup struct {
	Contract int    `json:"contract"`
	Folder   string `json:"folder"`
	Keep     int    `json:"keep"`
}

// A DatabaseBackup is one database's backup: the database, "machine" or
// "fleet-<name>", and the file it was written to, or why there is none.
// Where it answers what a folder holds, Path is the newest backup there and
// Taken when it was taken, both zero for none.
type DatabaseBackup struct {
	Database string    `json:"database"`
	Path     string    `json:"path,omitempty"`
	Error    string    `json:"error,omitempty"`
	Taken    time.Time `json:"taken,omitzero"`
}

// EngineBackedUp answers a backup, and the question of what a folder holds: one entry for each database the engine
// holds, the machine's first and then the fleets' by name.
type EngineBackedUp struct {
	Contract int              `json:"contract"`
	Backups  []DatabaseBackup `json:"backups"`
}

// EngineBackups is the backup of the engine's databases, as a client of its
// socket asks for it: Held is the fleets it owns, whose databases a backup
// holds beside the machine's, and Backup makes one of each. A database that
// could not be backed up is its entry's Error, and the others are made all
// the same. Last writes nothing: it is each database's newest backup in
// folder. A socket that does not answer is ErrEngineDown.
type EngineBackups interface { //nolint:iface // port: the engine's client implements it and the command calls it, outside this package
	Held(ctx context.Context) (EngineFleets, error)
	Backup(ctx context.Context, folder string, keep int) ([]DatabaseBackup, error)
	Last(ctx context.Context, folder string) ([]DatabaseBackup, error)
}

// BackupSchedule is the machine's standing backup: into To, each database
// again once its newest is Every old, the newest Keep of each kept. An Every
// of 0 is no schedule.
type BackupSchedule struct {
	To    string
	Every time.Duration
	Keep  int
}
