package superset

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// A host service that does not answer is asked for its snapshot once, and the
// error names its state and the fix (#3474).
func TestAHungHostIsAskedOnceAndNamed(t *testing.T) {
	t.Parallel()
	hung := errors.New("did not answer in 1m0s")
	asked := 0
	s := &Launcher{Run: func(_ context.Context, argv []string) ([]byte, error) {
		if argv[1] == "status" {
			return []byte(`{"running":false,"stale":true,"pid":41}`), nil
		}
		asked++
		return nil, hung
	}}
	for range 3 {
		_, err := s.liveTerminals(context.Background())
		if !errors.Is(err, hung) {
			t.Fatalf("got %v, want it to wrap the timeout", err)
		}
		for _, want := range []string{"running=false, stale=true, pid=41", "superset start --daemon"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%q does not say %q", err, want)
			}
		}
	}
	if asked != 1 {
		t.Errorf("snapshot asked %d times, want 1", asked)
	}
}
