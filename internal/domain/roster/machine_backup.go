package roster

// [backup]: where this machine's databases are backed up to, how often, and
// how many backups of each are kept.

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// Backup is [backup]. To is the folder, absolute or from ~/, "" for none set; Every
// is how old a database's newest backup gets before the Engine makes
// another, a duration of 1m or more, "" or "never" for no schedule; Keep is
// how many backups of each database are kept.
type Backup struct {
	To    string `toml:"to"`
	Every string `toml:"every"`
	Keep  *int   `toml:"keep"`
}

// DefaultBackupKeep is [backup] keep where it is unset.
const DefaultBackupKeep = 7

// BackupKeep is [backup] keep, or DefaultBackupKeep where it is unset.
func (c Machine) BackupKeep() int {
	if c.Backup.Keep == nil {
		return DefaultBackupKeep
	}
	return *c.Backup.Keep
}

// Interval is [backup] every as a duration, 0 for no schedule.
func (b Backup) Interval() time.Duration {
	d, err := time.ParseDuration(b.Every)
	if err != nil || d < time.Minute {
		return 0
	}
	return d
}

// check is what is wrong with [backup], nil for none.
func (b Backup) check() []error {
	var errs []error
	if p := b.To; p != "" && !strings.HasPrefix(p, "~/") && !filepath.IsAbs(p) {
		errs = append(errs, fmt.Errorf("backup.to %q is not a folder's absolute path or one from ~/", p))
	}
	if e := b.Every; e != "" && e != "never" {
		switch {
		case b.Interval() == 0:
			errs = append(errs, fmt.Errorf("backup.every %q is not never or a duration of 1m or more, such as 24h", e))
		case b.To == "":
			errs = append(errs, fmt.Errorf("backup.every is %s and backup.to names no folder", e))
		}
	}
	if b.Keep != nil && *b.Keep < 1 {
		errs = append(errs, fmt.Errorf("backup.keep is %d, and 1 or more are kept", *b.Keep))
	}
	return errs
}
