//go:build !cgo

package acceptance

import (
	"context"
	"testing"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// Without cgo there is no skein-engine, so a case that needs one skips. These
// stand where engine_test.go's helpers do, so the package still compiles for
// the cases that need none.
func installedEngine(t *testing.T, _ func(folder string)) string {
	t.Helper()
	return ""
}

func engineUp(_ context.Context, t *testing.T, engine, _ string, _ map[string]string) (*clitest.Process, engineclient.Client) {
	t.Helper()
	if engine == "" {
		t.Skip("skein-engine needs cgo") //nolint:forbidigo // tests.admission.5: this build has no Engine to start
	}
	return nil, engineclient.Client{}
}
