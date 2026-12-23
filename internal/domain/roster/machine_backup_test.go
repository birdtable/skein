package roster

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// [backup] is a folder, absolute or from ~/, and 1 or more kept, 7 where unset.
//
// What it costs when this fails: a folder taken as relative to wherever the
// command was run, or a keep of 0 that removes every backup.
func TestBackupNamesAFolderAndKeepsOneOrMore(t *testing.T) {
	t.Parallel()
	read := func(body string) (Machine, error) {
		p := filepath.Join(isolate.TempDir(t), "machine.toml")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return readMachine(p)
	}
	c, err := read("[backup]\nto = \"~/backups\"\n")
	if err != nil || c.Backup.To != "~/backups" || c.BackupKeep() != DefaultBackupKeep {
		t.Fatalf("to alone: %+v keep %d, %v", c.Backup, c.BackupKeep(), err)
	}
	if c, err = read("[backup]\nto = '" + rooted(t, "/mnt/b") + "'\nkeep = 2\n"); err != nil || c.BackupKeep() != 2 {
		t.Fatalf("to and keep: keep %d, %v", c.BackupKeep(), err)
	}
	for body, want := range map[string]string{
		"[backup]\nto = \"backups\"\n": `backup.to "backups" is not a folder's absolute path or one from ~/`,
		"[backup]\nkeep = 0\n":         "backup.keep",
	} {
		if _, err := read(body); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want a refusal naming %s", body, err, want)
		}
	}
}
