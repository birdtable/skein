package engineclient_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A folder an engine never wrote in reads as never up with no log; one it
// did gives its last time and the log's last whole lines, however long the
// log is.
//
// What it costs when this fails: status can't say when the engine was last
// up or why it ended.
func TestTraces(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	tr := engineclient.TracesAt(state)
	at, err := tr.LastUp()
	lines, lerr := tr.LogTail(2)
	if !at.IsZero() || err != nil || len(lines) != 0 || lerr != nil {
		t.Errorf("never up: %v %v, %q %v", at, err, lines, lerr)
	}
	dir := filepath.Join(state, spec.EngineSocketFolder)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		spec.EngineBeatFile: "2026-12-07T01:05:00Z\n",
		spec.EngineLogFile:  strings.Repeat("an old line\n", 10000) + "listening\n\nstopped\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	at, err = tr.LastUp()
	if want := time.Date(2026, 12, 7, 1, 5, 0, 0, time.UTC); !at.Equal(want) || err != nil {
		t.Errorf("last up %v %v, want %v", at, err, want)
	}
	if lines, err = tr.LogTail(2); !slices.Equal(lines, []string{"listening", "stopped"}) || err != nil {
		t.Errorf("tail %q %v", lines, err)
	}
}
