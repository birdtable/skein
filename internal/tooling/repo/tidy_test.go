package repo

// #1573: go mod tidy on the root never reaches the differential package.
// Tidy loads every build tag but "ignore", so the package's
// //go:build differential files, which import embedded-postgres and pgx,
// were read by a root tidy, and it added them, and lib/pq and xz under them,
// to the root go.mod, which TestRootModuleHasNoPostgres refuses. The root
// go.mod's ignore block names the package's folder, so the root's ./..., all
// and tidy skip it; its test is built by path with its own modfile, which
// ignores nothing (doc.go there says how).

import (
	"path/filepath"
	"testing"
)

// The root module is tidy: go mod tidy -diff over it, offline, prints
// nothing and ends 0. It needs the module cache the build already filled
// and no network: GOPROXY=off, so a module the root does not hold is
// refused by name rather than fetched, and GOFLAGS=-mod=mod, so the run's
// flags cannot make the read only. It writes nothing.
//
// What it costs when this fails: the next person to run go mod tidy finds
// the root go.mod rewritten with modules skein does not use, and strips
// them by hand or skips tidy, as 26m and its next PR did.
func TestRootModuleIsTidy(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	out, err := goCommandEnv(root, []string{"GOPROXY=off", "GOFLAGS=-mod=mod"}, "mod", "tidy", "-diff")
	if err != nil {
		t.Fatalf("go mod tidy -diff over the root is not clean: %v", err)
	}
	if len(out) > 0 {
		t.Fatalf("go mod tidy -diff over the root would change it:\n%s", out)
	}
}
