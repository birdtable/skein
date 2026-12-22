package engineclient

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Engine that refuses a call since it is stopping reads as one that is
// down, on every path, so the command starts another; any other refusal
// does not.
//
// What it costs when this fails: a command typed as the Engine stops by
// itself ends in an error, where it would have started the Engine.
func TestARefusalAsItStopsIsDown(t *testing.T) {
	t.Parallel()
	for body, down := range map[string]bool{
		`{"error":"` + spec.ErrEngineDown.Error() + `: it is stopping"}`: true,
		`{"error":"the disk is full"}`:                                   false,
	} {
		for _, path := range []string{spec.EngineApplyPath, spec.EngineLedgerPath} {
			resp := &http.Response{StatusCode: http.StatusServiceUnavailable, Status: "503", Body: io.NopCloser(strings.NewReader(body))}
			if err := refusal(resp, http.MethodPost, path); errors.Is(err, spec.ErrEngineDown) != down {
				t.Errorf("%s on %s: %v, want down %v", body, path, err, down)
			}
		}
	}
}
