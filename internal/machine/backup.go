package machine

// [backup]: where this machine's databases are backed up to, and how many
// backups of each are kept.

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Backup is [backup]. To is the folder, from / or ~/, "" for none set; Keep
// is how many backups of each database are kept.
type Backup struct {
	To   string `toml:"to"`
	Keep *int   `toml:"keep"`
}

// DefaultBackupKeep is [backup] keep where it is unset.
const DefaultBackupKeep = 7

// BackupKeep is [backup] keep, or DefaultBackupKeep where it is unset.
func (c Config) BackupKeep() int {
	if c.Backup.Keep == nil {
		return DefaultBackupKeep
	}
	return *c.Backup.Keep
}

// check is what is wrong with [backup], nil for none.
func (b Backup) check() []error {
	var errs []error
	if p := b.To; p != "" && !strings.HasPrefix(p, "~/") && !filepath.IsAbs(p) {
		errs = append(errs, fmt.Errorf("backup.to %q is not a folder from / or ~/", p))
	}
	if b.Keep != nil && *b.Keep < 1 {
		errs = append(errs, fmt.Errorf("backup.keep is %d, and 1 or more are kept", *b.Keep))
	}
	return errs
}
