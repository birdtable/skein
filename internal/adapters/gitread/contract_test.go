package gitread

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// git keeps the Git slot's promises: a folder that is no repository is an
// error with no count, never clean (#872).
//
// What it costs when this fails: a worktree git could not read stops as
// clean, and its unsaved work is lost (R3).
func TestGitKeepsTheGitContract(t *testing.T) {
	contract.Git(t, func(t *testing.T) contract.GitCase {
		return contract.GitCase{Git: DefaultBranch{}, Unreadable: t.TempDir()}
	})
}
