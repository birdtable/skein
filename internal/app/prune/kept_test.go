package prune

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// What the Engine weighed is what status says, with how long ago, and status
// walks nothing: a folder that grew since is said as it was weighed. A fleet
// the Engine has not weighed yet is not read, never nothing held.
//
// What it costs when this fails: status walks every agent's scratch again,
// seconds on a machine with large ones, or says 0 B for folders it never
// read.
func TestStatusSaysTheAgentsFoldersAsTheEngineLastWeighedThem(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Cache: isolate.TempDir(t)}
	agents := filepath.Join(d.State, "acme", "agents")
	write(t, filepath.Join(agents, "builder-2", "scratch", "big.log"), strings.Repeat("x", 4096), now)
	free := int64(50 << 30)
	r := spec.DiskReading{Free: &free, Path: d.State}
	status := Agents{Dirs: d, Project: "acme", Kept: true, Now: now}
	if lines := Said(r, nil, nil, status); len(lines) != 2 || !strings.Contains(lines[1], "not read: the Engine has not weighed") {
		t.Errorf("before the first weigh status says %q, want the folders not read", lines)
	}
	if err := Weigh(t.Context(), d, "acme", now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d.State, "acme", "agents-disk.json")); err == nil {
		t.Error("the weight is in the state folder, beside the databases, not in skein's cache")
	}
	write(t, filepath.Join(agents, "builder-2", "scratch", "later.log"), strings.Repeat("x", 1<<20), now) // grown since: not walked
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Weigh(ended, d, "acme", now.Add(time.Minute)); err == nil {
		t.Error("a weigh cut by the Engine's end says it was made")
	}
	status.Now = now.Add(7 * time.Minute)
	lines := Said(r, nil, nil, status)
	if len(lines) < 3 || !strings.Contains(lines[1], "scratch and tmp, acme: 4.0 KiB, weighed 7m0s ago") || !strings.HasPrefix(lines[2], "builder-2: 4.0 KiB") {
		t.Errorf("status says %q, want builder-2's 4 KiB weighed 7m0s ago", lines)
	}
	write(t, filepath.Join(d.Cache, "acme", "agents-disk.json"), "{torn", now)
	if lines := Said(r, nil, nil, status); len(lines) != 2 || !strings.HasPrefix(lines[1], "scratch and tmp: not read: ") {
		t.Errorf("over an unreadable weight status says %q, want the folders not read, never 0 B", lines)
	}
}
